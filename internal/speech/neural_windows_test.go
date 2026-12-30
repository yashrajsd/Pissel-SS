package speech

import (
	"context"
	"encoding/binary"
	"math"
	"os"

	"testing"
	"time"
)

func TestCleanKokoro(t *testing.T) {
	for _, hz := range []int{180, 1000, 3000, 4800, 9600} {
		data := make([]float32, 24000)
		for i := range data {
			data[i] = float32(0.4*math.Sin(2*math.Pi*float64(i*hz)/24000) + 0.03)
		}
		wav := encodeSamples(&samples{Data: &data[0], Count: 24000, Rate: 24000})
		cleanKokoro(wav)
		_, pcm := waveParts(wav)
		if len(pcm) != 48000 || binary.LittleEndian.Uint16(pcm) != 0 || binary.LittleEndian.Uint16(pcm[47998:]) != 0 {
			t.Fatal("unexpected duration or nonzero endpoint")
		}
		var energy float64
		for i := 2400; i < 21600; i++ {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32767
			energy += x * x
		}
		gain := math.Sqrt(2*energy/19200) / 0.4
		if (hz >= 4800 && gain > 0.001) || (hz < 4800 && math.Abs(gain-1) > 0.02) {
			t.Errorf("%d Hz gain %f", hz, gain)
		}
	}
}

func TestNeuralRouting(t *testing.T) {
	for _, tc := range []struct {
		o  Options
		ok bool
	}{{Options{}, true}, {Options{Voice: "Kokoro Sarah"}, true}, {Options{Language: "Spanish"}, false}, {Options{Voice: "Microsoft Zira"}, false}} {
		if _, ok := neuralSpeaker(tc.o); ok != tc.ok {
			t.Fatal(tc)
		}
	}
	if englishText("日本語") {
		t.Fatal("incorrect script")
	}
}
func TestKokoroPack(t *testing.T) {
	if os.Getenv("PIXEL_NEURAL_TEST") == "" {
		t.Skip("requires local Kokoro pack")
	}
	if !neuralAvailable() {
		t.Fatal("missing voice pack")
	}
	for _, sid := range []int{1, 6} {
		start := time.Now()
		count := 0
		err := neuralRead(context.Background(), Text("Let's look at how attention works in a language model. Each word can draw on the words around it to understand the meaning of a sentence."), sid, func(ctx context.Context, wav []byte) error {
			_, pcm := waveParts(wav)
			peak := int16(0)
			for i := 0; i < len(pcm); i += 2 {
				peak = max(peak, int16(binary.LittleEndian.Uint16(pcm[i:])))
			}
			if peak < 1000 {
				t.Error("silent audio")
			}
			t.Log(sid, time.Since(start), float64(len(pcm))/48000, peak)
			if count == 0 {
				if err := os.WriteFile(neuralVoices()[sid].Name+".wav", wav, 0600); err != nil {
					return err
				}
			}
			count++
			return nil
		})
		if err != nil || count < 2 {
			t.Fatal(count, err)
		}
	}
}
