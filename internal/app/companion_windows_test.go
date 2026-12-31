package app

import "testing"

func TestCompanionMotion(t *testing.T) {
	p := companion{size: 100}
	seen := map[winPoint]bool{}
	for _, mood := range []string{"happy", "concerned", "focused", "curious", "thinking"} {
		p.mood = mood
		p.reduced = false
		offset, blink := p.motion(.12, .12)
		if seen[offset] || blink || offset == (winPoint{}) {
			t.Fatal(mood, offset)
		}
		seen[offset] = true
		if _, blink = p.motion(3, 2); !blink {
			t.Fatal("no blink")
		}
		p.reduced = true
		if pt, closed := p.motion(3, .12); pt != (winPoint{}) || closed {
			t.Fatal("reduced motion", mood)
		}
	}
}
