package speech

import (
	"context"
	"encoding/binary"
	"os"
	"strings"
	"testing"
	"time"
)

func TestInstalledVoice(t *testing.T) {
	if os.Getenv("PIXEL_TEST_VOICE") == "" {
		t.Skip("requires Windows voice")
	}
	voices, err := Voices()
	if err != nil || len(voices) == 0 {
		t.Fatal(err)
	}
	t.Log(voices)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	count := 0
	err = synthesize(ctx, Text(strings.Repeat("Hello. ", 42)), Options{Voice: voices[0].Name}, func(_ context.Context, wav []byte) error {
		if len(wav) <= 44 || string(wav[:4]) != "RIFF" {
			t.Fatal("invalid audio")
		}
		if f, data := waveParts(wav); len(f) < 16 || len(data) == 0 || binary.LittleEndian.Uint16(f) != 1 {
			t.Fatal("unexpected WAV structure", len(f), len(data))
		}
		count++
		return nil
	})
	if err != nil || count < 2 {
		t.Fatal(count, err)
	}
}

func TestSilentPlaybackStop(t *testing.T) {
	if os.Getenv("PIXEL_TEST_AUDIO") == "" {
		t.Skip("requires audio output")
	}
	// Two seconds of silent mono PCM to check interruption without playing speech.
	wav := make([]byte, 44+32000)
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	copy(wav[36:], "data")
	for i, v := range map[int]uint32{4: 32036, 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 16<<16 | 2, 40: 32000} {
		binary.LittleEndian.PutUint32(wav[i:], v)
	}
	var device audioDevice
	defer device.close()
	format, _ := waveParts(wav)
	if err := device.open(format); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := device.playback(ctx, wav)
	t.Log("Stop after 150ms deadline", time.Since(started))
	if err != context.DeadlineExceeded || time.Since(started) > time.Second {
		t.Fatal(err, time.Since(started))
	}
	// Verify the same device can play the next buffer to completion.
	binary.LittleEndian.PutUint32(wav[40:], 1600)
	binary.LittleEndian.PutUint32(wav[4:], 1636)
	complete, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	if err = device.playback(complete, wav[:1644]); err != nil {
		t.Fatal(err)
	}
}
