package speech

import (
	"encoding/binary"
	"math"
)

// Both Kokoro backends produce narrow tones at 1/5 and 2/5 of the
// sample rate. Filter only the neural pack's mono 24 kHz PCM.
func cleanKokoro(wav []byte) {
	fmt, pcm := waveParts(wav)
	if len(fmt) < 16 || binary.LittleEndian.Uint16(fmt) != 1 ||
		binary.LittleEndian.Uint16(fmt[2:]) != 1 || binary.LittleEndian.Uint32(fmt[4:]) != 24000 ||
		binary.LittleEndian.Uint16(fmt[14:]) != 16 || len(pcm)%2 != 0 {
		return
	}
	// Two cascaded notches per tone, each with a 100 Hz bandwidth.
	// Keep filter state local to each independently synthesized passage.
	type notch struct{ b0, b1, a2, z1, z2 float64 }
	var filters [4]notch
	alpha := math.Tan(math.Pi * 100 / 24000)
	for i := range filters {
		w := 2 * math.Pi * float64(i/2+1) / 5
		filters[i] = notch{b0: 1 / (1 + alpha), b1: -2 * math.Cos(w) / (1 + alpha), a2: (1 - alpha) / (1 + alpha)}
	}
	// Remove DC offset and taper the outer 4 ms to avoid boundary clicks.
	pole := math.Exp(-2 * math.Pi * 25 / 24000)
	var prev, hp float64
	for i := 0; i < len(pcm); i += 2 {
		x := float64(int16(binary.LittleEndian.Uint16(pcm[i:])))
		hp, prev = pole*hp+(1+pole)*0.5*(x-prev), x
		x = hp
		for j := range filters {
			f := &filters[j]
			y := f.b0*x + f.z1
			f.z1 = f.b1*(x-y) + f.z2
			f.z2 = f.b0*x - f.a2*y
			x = y
		}
		x *= float64(min(i/2, (len(pcm)-i)/2-1, 96)) / 96
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(math.Round(max(-32768, min(32767, x))))))
	}
}
