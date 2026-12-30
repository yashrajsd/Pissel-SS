package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	winmm         = syscall.NewLazyDLL("winmm.dll")
	waveOpen      = winmm.NewProc("waveOutOpen")
	waveClose     = winmm.NewProc("waveOutClose")
	wavePrepare   = winmm.NewProc("waveOutPrepareHeader")
	waveUnprepare = winmm.NewProc("waveOutUnprepareHeader")
	waveWrite     = winmm.NewProc("waveOutWrite")
	waveReset     = winmm.NewProc("waveOutReset")
	createEvent   = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateEventW")
)

type waveHeader struct {
	data             *byte
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}

// A speech stream can carry additional RIFF chunks before the sample data.
func waveParts(wav []byte) (format, samples []byte) {
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, nil
	}
	for rest := wav[12:]; len(rest) >= 8; {
		n := int(binary.LittleEndian.Uint32(rest[4:]))
		if n < 0 || n > len(rest)-8 {
			return nil, nil
		}
		switch string(rest[:4]) {
		case "fmt ":
			format = rest[8 : 8+n]
		case "data":
			samples = rest[8 : 8+n]
		}
		rest = rest[8+n:]
		if n%2 != 0 && len(rest) > 0 {
			rest = rest[1:]
		}
	}
	return
}

// Keep the device open between utterances to avoid repeated driver startup.
type audioDevice struct {
	out, event uintptr
	format     []byte
}

func (d *audioDevice) close() {
	if d.out != 0 {
		waveClose.Call(d.out)
		syscall.CloseHandle(syscall.Handle(d.event))
		*d = audioDevice{}
	}
}
func (d *audioDevice) open(format []byte) error {
	if d.out != 0 && bytes.Equal(format, d.format) {
		return nil
	}
	d.close()
	event, _, _ := createEvent.Call(0, 0, 0, 0)
	if event == 0 {
		return errors.New("cannot start playback")
	}

	var out uintptr
	hr, _, _ := waveOpen.Call(uintptr(unsafe.Pointer(&out)), 0xffffffff, uintptr(unsafe.Pointer(&format[0])), event, 0, 0x50000) // WAVE_MAPPER, CALLBACK_EVENT
	if hr != 0 {
		syscall.CloseHandle(syscall.Handle(event))
		return errors.New("check your Windows audio output")
	}
	d.out = out
	d.event = event
	d.format = bytes.Clone(format)
	return nil
}

func (d *audioDevice) playback(ctx context.Context, wav []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	format, pcm := waveParts(wav)
	if len(format) < 16 || binary.LittleEndian.Uint16(format) != 1 || len(pcm) == 0 {
		return errors.New("unsupported speech audio format")
	}
	if err := d.open(format); err != nil {
		return err
	}
	out, event := d.out, d.event
	if ctx.Err() != nil {
		return ctx.Err()
	}
	header := &waveHeader{data: &pcm[0], length: uint32(len(pcm))}
	// WinMM holds both addresses until waveOutUnprepareHeader returns.
	var pin runtime.Pinner
	pin.Pin(header)
	pin.Pin(header.data)
	defer pin.Unpin()
	size := unsafe.Sizeof(*header)
	if rc, _, _ := wavePrepare.Call(out, ptr(header), size); rc != 0 {
		return errors.New("could not prepare audio")
	}
	defer waveUnprepare.Call(out, ptr(header), size)
	if rc, _, _ := waveWrite.Call(out, ptr(header), size); rc != 0 {
		return errors.New("could not play voice")
	}
	for {
		if ctx.Err() != nil {
			waveReset.Call(out)
			return ctx.Err()
		}
		state, err := syscall.WaitForSingleObject(syscall.Handle(event), 25)
		if err != nil {
			waveReset.Call(out)
			return err
		}
		if state == syscall.WAIT_OBJECT_0 && header.flags&1 != 0 {
			return nil
		}
	}
}
