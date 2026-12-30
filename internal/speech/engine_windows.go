package speech

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	combase       = syscall.NewLazyDLL("combase.dll")
	makeString    = combase.NewProc("WindowsCreateString")
	freeString    = combase.NewProc("WindowsDeleteString")
	rawString     = combase.NewProc("WindowsGetStringRawBuffer")
	installed     = syscall.GUID{Data1: 0x7d526ecc, Data2: 0x7533, Data3: 0x4c3f, Data4: [8]byte{0x85, 0xbe, 0x88, 0x8c, 0x2b, 0xae, 0xeb, 0xdc}}
	asyncInfo     = syscall.GUID{Data1: 0x36, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	randomAccess  = syscall.GUID{Data1: 0x905a0fe1, Data2: 0xbc53, Data3: 0x11df, Data4: [8]byte{0x8c, 0x49, 0, 0x1e, 0x4f, 0xc6, 0x86, 0xda}}
	inputStream   = syscall.GUID{Data1: 0x905a0fe2, Data2: 0xbc53, Data3: 0x11df, Data4: [8]byte{0x8c, 0x49, 0, 0x1e, 0x4f, 0xc6, 0x86, 0xda}}
	bufferFactory = syscall.GUID{Data1: 0x71af914d, Data2: 0xc10f, Data3: 0x484b, Data4: [8]byte{0xbc, 0x50, 0x14, 0xbc, 0x62, 0x3b, 0x3a, 0x27}}
	byteAccess    = syscall.GUID{Data1: 0x905a0fef, Data2: 0xbc53, Data3: 0x11df, Data4: [8]byte{0x8c, 0x49, 0, 0x1e, 0x4f, 0xc6, 0x86, 0xda}}
)

const synthClass = "Windows.Media.SpeechSynthesis.SpeechSynthesizer"

type object struct{ table *[16]uintptr }

func ptr[T any](x *T) uintptr { return uintptr(unsafe.Pointer(x)) }

//go:uintptrescapes
func (o *object) call(slot int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.table[slot], append([]uintptr{ptr(o)}, args...)...)
	runtime.KeepAlive(o)
	if int32(hr) < 0 {
		return fmt.Errorf("Windows speech error 0x%08x", uint32(hr))
	}
	return nil
}
func (o *object) release() { o.call(2) }
func (o *object) query(id *syscall.GUID) (*object, error) {
	var v *object
	err := o.call(0, ptr(id), uintptr(unsafe.Pointer(&v)))
	return v, err
}
func hstring(s string) (uintptr, error) {
	u := utf16.Encode([]rune(s))
	var h uintptr
	hr, _, _ := makeString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return 0, errors.New("could not prepare speech text")
	}
	return h, nil
}
func (o *object) property(slot int) string {
	var h uintptr
	if o.call(slot, uintptr(unsafe.Pointer(&h))) != nil || h == 0 {
		return ""
	}
	defer freeString.Call(h)
	var n uint32
	data, _, _ := rawString.Call(h, uintptr(unsafe.Pointer(&n)))
	p := *(*unsafe.Pointer)(unsafe.Pointer(&data))
	return string(utf16.Decode(unsafe.Slice((*uint16)(p), n)))
}
func factory(name string, id *syscall.GUID) (*object, error) {
	h, err := hstring(name)
	if err != nil {
		return nil, err
	}
	defer freeString.Call(h)
	var obj *object
	hr, _, _ := combase.NewProc("RoGetActivationFactory").Call(h, ptr(id), uintptr(unsafe.Pointer(&obj)))
	if int32(hr) < 0 {
		return nil, errors.New("Windows speech components unavailable")
	}
	return obj, nil
}
func withVoices(fn func([]Voice, *object) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := combase.NewProc("RoInitialize").Call(1)
	if int32(hr) < 0 {
		return errors.New("could not start Windows speech")
	}
	defer combase.NewProc("RoUninitialize").Call()
	f, err := factory(synthClass, &installed)
	if err != nil {
		return err
	}
	defer f.release()
	var list *object
	if err = f.call(6, uintptr(unsafe.Pointer(&list))); err != nil {
		return err
	}
	defer list.release()
	var size uint32
	if err = list.call(7, uintptr(unsafe.Pointer(&size))); err != nil {
		return err
	}
	if size == 0 {
		return errors.New("install a voice in Windows speech settings")
	}
	voices := make([]Voice, size)
	for i := range voices {
		var v *object
		if err = list.call(6, uintptr(i), uintptr(unsafe.Pointer(&v))); err != nil {
			return err
		}
		voices[i] = Voice{v.property(6), v.property(8)}
		v.release()
	}
	return fn(voices, list)
}
func Voices() ([]Voice, error) {
	var result []Voice
	err := withVoices(func(v []Voice, _ *object) error { result = v; return nil })
	if neuralAvailable() {
		return append(neuralVoices(), result...), nil
	}
	return result, err
}

// IAsyncOperation and IAsyncOperationWithProgress have different GetResults slots.
func (op *object) await(ctx context.Context, slot int) (*object, error) {
	defer op.release()
	info, err := op.query(&asyncInfo)
	if err != nil {
		return nil, err
	}
	defer info.release()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var status uint32
		if err = info.call(7, uintptr(unsafe.Pointer(&status))); err != nil {
			return nil, err
		}
		if status != 0 {
			var result *object
			err = op.call(slot, uintptr(unsafe.Pointer(&result)))
			if err == nil && result == nil {
				err = errors.New("no audio returned")
			}
			return result, err
		}
		select {
		case <-ctx.Done():
			info.call(9)
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

func (s *object) audio(ctx context.Context, text string, output func(context.Context, []byte) error) error {
	h, err := hstring(text)
	if err != nil {
		return err
	}
	defer freeString.Call(h)
	var op *object
	if err = s.call(6, h, uintptr(unsafe.Pointer(&op))); err != nil {
		return err
	}
	stream, err := op.await(ctx, 8)
	if err != nil {
		return err
	}
	defer stream.release()
	random, err := stream.query(&randomAccess)
	if err != nil {
		return err
	}
	defer random.release()
	var size uint64
	if err = random.call(6, uintptr(unsafe.Pointer(&size))); err != nil {
		return err
	}
	if size < 44 || size > 12<<20 {
		return errors.New("unexpected speech audio size")
	}
	input, err := stream.query(&inputStream)
	if err != nil {
		return err
	}
	defer input.release()
	f, err := factory("Windows.Storage.Streams.Buffer", &bufferFactory)
	if err != nil {
		return err
	}
	defer f.release()
	var buf *object
	if err = f.call(6, uintptr(size), uintptr(unsafe.Pointer(&buf))); err != nil {
		return err
	}
	defer buf.release()
	var read *object
	if err = input.call(6, ptr(buf), uintptr(size), 0, uintptr(unsafe.Pointer(&read))); err != nil {
		return err
	}
	data, err := read.await(ctx, 10)
	if err != nil {
		return err
	}
	defer data.release()
	var n uint32
	if err = data.call(7, uintptr(unsafe.Pointer(&n))); err != nil || uint64(n) != size {
		return errors.New("incomplete voice audio")
	}
	access, err := data.query(&byteAccess)
	if err != nil {
		return err
	}
	defer access.release()
	var raw *byte
	if err = access.call(3, uintptr(unsafe.Pointer(&raw))); err != nil {
		return err
	}
	return output(ctx, unsafe.Slice(raw, n))
}

func speak(ctx context.Context, source Source, opt Options) error {
	var device audioDevice
	defer device.close()
	if sid, ok := neuralSpeaker(opt); ok && neuralAvailable() {
		first, err := source()
		if err != nil {
			return errors.New("no text to read")
		}
		remaining := source
		source = func() (string, error) {
			if first != "" {
				v := first
				first = ""
				return v, nil
			}
			return remaining()
		}
		if englishText(first) {
			return neuralPlayback(ctx, source, sid, device.playback, opt)
		}
	}
	return synthesize(ctx, source, opt, device.playback)
}
func synthesize(ctx context.Context, source Source, opt Options, output func(context.Context, []byte) error) error {
	return withVoices(func(voices []Voice, list *object) error {
		h, err := hstring(synthClass)
		if err != nil {
			return err
		}
		defer freeString.Call(h)
		var synth *object
		hr, _, _ := combase.NewProc("RoActivateInstance").Call(h, uintptr(unsafe.Pointer(&synth)))
		if int32(hr) < 0 {
			return errors.New("Windows speech synthesizer unavailable")
		}
		defer synth.release()
		selected := false
		return stream(ctx, source, func(text string) error {
			if !selected {
				if i := preferred(voices, opt, text); i >= 0 {
					var v *object
					if err := list.call(6, uintptr(i), uintptr(unsafe.Pointer(&v))); err != nil {
						return err
					}
					defer v.release()
					if err := synth.call(8, ptr(v)); err != nil {
						return err
					}
				}
				selected = true
			}
			return synth.audio(ctx, text, output)
		})
	})
}
