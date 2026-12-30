package speech

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unsafe"
)

// Order matches the speaker IDs of kokoro-int8-en-v0_19.
func neuralVoices() []Voice {
	var voices []Voice
	for i, name := range []string{"Blend", "Bella", "Nicole", "Sarah", "Sky", "Adam", "Michael", "Emma", "Isabella", "George", "Lewis"} {
		lang := "en-US"
		if i >= 7 {
			lang = "en-GB"
		}
		voices = append(voices, Voice{"Kokoro " + name, lang})
	}
	return voices
}
func neuralSpeaker(opt Options) (int, bool) {
	lang := strings.ToLower(strings.TrimSpace(opt.Language))
	if lang != "" && lang != "english" && lang != "en" && !strings.HasPrefix(lang, "en-") {
		return 0, false
	}
	if opt.Voice == "" {
		return 1, true
	}
	for i, v := range neuralVoices() {
		if opt.Voice == v.Name {
			return i, true
		}
	}
	return 0, false
}
func englishText(text string) bool {
	for i, r := range text {
		if i > 1200 {
			break
		}
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) && !unicode.Is(unicode.Greek, r) {
			return false
		}
	}
	return true
}
func voiceDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "voices")
}
func neuralAvailable() bool {
	dir := voiceDir()
	if runtime.GOARCH != "amd64" || dir == "" {
		return false
	}
	for _, f := range []string{"model.int8.onnx", "tokens.txt", "voices.bin", "espeak-ng-data", "sherpa-onnx-c-api.dll", "onnxruntime.dll"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

// Win64 layout of SherpaOnnxOfflineTtsConfig, pinned to sherpa-onnx v1.12.23.
// Unused model configurations must be zero initialized.
type ttsConfig struct {
	Vits                        [56]byte
	Threads, Debug              int32
	Provider                    *byte
	Matcha                      [56]byte
	Model, Voices, Tokens, Data *byte
	LengthScale                 float32
	Dict, Lexicon, Lang         *byte
	Kitten                      [40]byte
	Zipvoice                    [64]byte
	Rules                       *byte
	Sentences                   int32
	Archives                    *byte
	Silence                     float32
}
type samples struct {
	Data        *float32
	Count, Rate int32
}
type neuralAPI struct{ create, destroy, generate, free uintptr }

var loadNeural = sync.OnceValues(func() (neuralAPI, error) {
	var api neuralAPI
	dir := voiceDir()
	for file, want := range map[string]string{
		"model.int8.onnx":                  "e0530c5031c03c5dc957edfc6d72582c2246e9b4566643ff67eeb03610c11641",
		"voices.bin":                       "a372c67b056ef0b695c375d39b99630d23fb07ad4c8d87aa32a19a62fca523ad",
		"tokens.txt":                       "4f31c71282d14af4e926cd12462078fe9d20d00c589e63fe2750a8f56d6d7f7b",
		"onnxruntime.dll":                  "a925fbb5fc0f8a7ab642178683b82cd40a6e05bdc9c389e348196357844d968a",
		"sherpa-onnx-c-api.dll":            "d32c9e35491e6b2da50b52e9640b8435e234fb8ce8472ad4220dbb06dd5b0656",
		"onnxruntime_providers_shared.dll": "48ebd58fd064787677eea381a0d11636e618490e9c45848212b2e636bccb9cc5",
	} {
		f, err := os.Open(filepath.Join(dir, file))
		if err != nil {
			return api, errors.New("missing voice files. Reinstall Pissel to restore the voice pack")
		}
		hash := sha256.New()
		_, err = io.Copy(hash, f)
		f.Close()
		got := fmt.Sprintf("%x", hash.Sum(nil))
		adapted := file == "model.int8.onnx" && got == "0d8db35ad8032dabb5cbdf637f24a977d269d3b04266d8328bfca0be6c5c49bd"
		if err != nil || (got != want && !adapted) {
			return api, errors.New("voice runtime is incomplete. Reinstall Pissel to restore the voice pack")
		}
	}
	path, _ := syscall.UTF16PtrFromString(filepath.Join(dir, "sherpa-onnx-c-api.dll"))
	handle, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW").Call(uintptr(unsafe.Pointer(path)), 0, 0x900)
	if handle == 0 {
		return api, fmt.Errorf("cannot load Kokoro: %w", err)
	}
	for name, slot := range map[string]*uintptr{"CreateOfflineTts": &api.create, "DestroyOfflineTts": &api.destroy, "OfflineTtsGenerate": &api.generate, "DestroyOfflineTtsGeneratedAudio": &api.free} {
		addr, err := syscall.GetProcAddress(syscall.Handle(handle), "SherpaOnnx"+name)
		if err != nil {
			return api, err
		}
		*slot = addr
	}
	return api, nil
})

func neuralRead(ctx context.Context, source Source, sid int, output func(context.Context, []byte) error) error {
	return neuralPlayback(ctx, source, sid, output, Options{})
}
func neuralPlayback(ctx context.Context, source Source, sid int, output func(context.Context, []byte) error, opt Options) error {
	api, err := loadNeural()
	if err != nil {
		return err
	}
	path := func(file string) *byte { p, _ := syscall.BytePtrFromString(filepath.Join(voiceDir(), file)); return p }
	cpu, _ := syscall.BytePtrFromString("cpu")
	config := ttsConfig{Threads: int32(max(1, min(4, runtime.NumCPU()/2))), Provider: cpu, Model: path("model.int8.onnx"), Voices: path("voices.bin"), Tokens: path("tokens.txt"), Data: path("espeak-ng-data"), LengthScale: 1, Sentences: 1, Silence: 0.85}
	if unsafe.Sizeof(config) != 328 || unsafe.Offsetof(config.Model) != 128 || unsafe.Offsetof(config.Sentences) != 304 {
		return errors.New("incompatible neural voice runtime")
	}
	var engine uintptr
	defer func() {
		if engine != 0 {
			syscall.SyscallN(api.destroy, engine)
		}
	}()
	generate := func(ctx context.Context, text string) ([]byte, error) {
		if opt.GPU {
			wav, err := gpuAudio(ctx, opt.Adapter, sid, text)
			if err == nil {
				return wav, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			opt.GPU = false
			if opt.Fallback != nil {
				opt.Fallback()
			}
		}
		if engine == 0 {
			engine, _, _ = syscall.SyscallN(api.create, uintptr(unsafe.Pointer(&config)))
			if engine == 0 {
				return nil, errors.New("could not load the Kokoro voice pack")
			}
		}
		input, err := syscall.BytePtrFromString(text)
		if err != nil {
			return nil, err
		}
		addr, _, _ := syscall.SyscallN(api.generate, engine, uintptr(unsafe.Pointer(input)), uintptr(sid), uintptr(math.Float32bits(1.0)))
		if addr == 0 {
			return nil, errors.New("Kokoro could not read this passage")
		}
		audio := *(**samples)(unsafe.Pointer(&addr))
		wav := encodeSamples(audio)
		syscall.SyscallN(api.free, addr)
		if len(wav) == 0 {
			return nil, errors.New("no speech generated for this passage")
		}
		return wav, nil
	}
	// One inference at a time. Overlap only the following passage with playback.
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	playing := false
	defer func() {
		cancel()
		if playing {
			<-done
		}
	}()
	err = passages(ctx, source, func(text string) error {
		if playing {
			select {
			case err := <-done:
				playing = false
				if err != nil {
					return err
				}
			default:
			}
		}
		wav, err := generate(ctx, text)
		if err != nil {
			return err
		}
		cleanKokoro(wav)
		if playing {
			playing = false
			if err := <-done; err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		playing = true
		go func() { done <- output(ctx, wav) }()
		return nil
	}, true)
	if err != nil {
		return err
	}
	if playing {
		playing = false
		return <-done
	}
	return nil
}
func encodeSamples(a *samples) []byte {
	if a.Data == nil || a.Rate != 24000 || a.Count <= 0 || a.Count > 24000*120 {
		return nil
	}
	size := uint32(a.Count) * 2
	wav := make([]byte, 44+size)
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	copy(wav[36:], "data")
	for offset, v := range map[int]uint32{4: size + 36, 16: 16, 20: 65537, 24: 24000, 28: 48000, 32: 16<<16 | 2, 40: size} {
		binary.LittleEndian.PutUint32(wav[offset:], v)
	}
	for i, x := range unsafe.Slice(a.Data, a.Count) {
		binary.LittleEndian.PutUint16(wav[44+2*i:], uint16(int16(max(float32(-1), min(float32(1), x))*32767)))
	}
	return wav
}
