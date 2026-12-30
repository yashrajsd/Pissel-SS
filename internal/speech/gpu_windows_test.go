package speech

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestVoiceGPU(t *testing.T) {
	device := os.Getenv("PIXEL_GPU_TEST")
	if device == "" {
		t.Skip("requires packaged DirectML and hardware")
	}
	adapter, err := strconv.Atoi(device)
	if err != nil {
		t.Fatal(err)
	}
	if !GPUInstalled() {
		t.Fatal("missing runtime")
	}
	defer ReleaseGPU()
	for _, text := range []string{"Hello there. Welcome to Pixel.", "I can read your notes aloud while you study.", "How can we speed up speech synthesis?"} {
		start := time.Now()
		wav, err := gpuAudio(context.Background(), adapter, 1, text)
		if err != nil {
			t.Fatal(err)
		}
		_, pcm := waveParts(wav)
		if len(pcm) < 10000 {
			t.Fatal("no audio")
		}
		t.Log("generation", time.Since(start), "audio", float64(len(pcm))/48000)
	}
}

func TestGPUFallback(t *testing.T) {
	if os.Getenv("PIXEL_GPU_TEST") == "" {
		t.Skip("needs packaged CPU model")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	fallback, spoken := false, false
	err := neuralPlayback(ctx, Text("Read aloud."), 1, func(_ context.Context, wav []byte) error {
		spoken = len(wav) > 44
		return nil
	}, Options{GPU: true, Adapter: 9999, Fallback: func() { fallback = true }})
	if err != nil || !fallback || !spoken {
		t.Fatal(err, fallback, spoken)
	}
}
