// Package jelly draws the same transparent companion for WebView and Win32.
package jelly

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
)

type Style struct {
	Color   string `json:"color"`
	Eyes    string `json:"eyes"`
	Feature string `json:"feature"`
	Hidden  bool   `json:"hidden"`
}

func (s *Style) Normalize() {
	if n, err := strconv.ParseUint(s.Color, 16, 24); err != nil || len(s.Color) != 6 || n > 0xffffff {
		s.Color = "ff6386"
	}
	if !slices.Contains([]string{"mono", "pair", "sparkle"}, s.Eyes) {
		s.Eyes = "mono"
	}
	if !slices.Contains([]string{"nub", "sprout", "ears", "smooth"}, s.Feature) {
		s.Feature = "nub"
	}
}

type rgb struct{ r, g, b float64 }

func hex(n uint32) rgb        { return rgb{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)} }
func clamp(v float64) float64 { return min(1, max(0, v)) }
func (a rgb) mix(b rgb, t float64) rgb {
	t = clamp(t)
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

var white = hex(0xffffff)
var ink = hex(0x21172a)

func sq(x float64) float64               { return x * x }
func ellipse(x, y, w, h float64) float64 { return sq(x/w) + sq(y/h) }
func blend(a, b, k float64) float64      { return min(a, b) - sq(max(0, k-math.Abs(a-b)))/(4*k) }

type sprite struct {
	Style
	base        rgb
	topic, mood string
	blink       bool
}

func (s sprite) pixel(x, y float64) (rgb, float64) {
	// A tapering, tilted superellipse with a soft union at the crown.
	u, v := x-50+.28*(y-49), y-50
	if s.Feature == "sprout" {
		if ellipse(x-44, y-11-.44*(x-44), 8, 4) < 1 || ellipse(x-56, y-9+.55*(x-56), 8, 5) < 1 {
			return hex(0x30b97c).mix(hex(0xc0ff86), .95-y/18), 1
		}
		if math.Abs(x-50) < 1.5 && y > 10 && y < 24 {
			return hex(0x389973), 1
		}
	}
	w := 37 + .25*v
	z := math.Abs(u / w)
	d := (z*z*math.Sqrt(z) + sq(v/35) - 1) * 17
	if s.Feature == "nub" {
		d = blend(d, (math.Sqrt(ellipse(x-27, y-26-.55*(x-27), 8, 9))-1)*8, 4)
	}
	if s.Feature == "ears" {
		d = blend(d, (math.Sqrt(ellipse(math.Abs(x-51)-21, y-24, 9, 13))-1)*9, 5)
	}
	var c rgb
	if d > 0 {
		if pc, ok := prop(s.topic, x, y); ok {
			return pc, 1
		}
		return s.base, .22 * sq(clamp(1-ellipse(x-49, y-89, 35, 6)))
	}
	c = s.base.mix(ink, .16*clamp((y-50)/34)).mix(white, .41*sq(clamp((65-y)/52))+.33*sq(clamp(1+d/5))+.11*clamp((45-x)/40))
	c = c.mix(white, .85*clamp((1-ellipse(x-53, y-21+.23*(x-53), 7.5, 1.65))*4))
	if s.Feature == "nub" {
		c = c.mix(white, .7*clamp(1-ellipse(x-25, y-20-.44*(x-25), 3, 1.3)))
	}
	if ellipse(x-65, y-21, 1.5, 1.35) < 1 {
		c = white
	}
	if s.mood == "happy" || s.mood == "curious" {
		c = c.mix(hex(0xff4877), .59*clamp(1-ellipse(math.Abs(x-51)-22, y-61, 7, 3.6)))
	}
	if pc, ok := prop(s.topic, x, y); ok {
		return pc, 1
	}
	dx, dy, r := x-52, y-47, 18.
	if s.Eyes == "pair" {
		dx = math.Abs(x-51) - 12
		r = 10.6
		dy *= .87
	}
	if s.blink || s.mood == "happy" {
		if math.Abs(dx) < r*.68 && math.Abs(dy+3-6*sq(dx/r)) < 1.75 {
			return ink, 1
		}
	} else {
		q := ellipse(dx, dy, r, r)
		if q < 1 {
			px, py := dx-r*.24, dy
			if s.Eyes == "pair" && x < 51 {
				px = dx + r*.14
			}
			switch s.mood {
			case "thinking":
				py += r * .26
			case "concerned":
				py -= r * .17
			case "focused":
				py -= r * .22
			}
			if ellipse(px, py, r*.58, r*.63) < 1 {
				if s.Eyes == "sparkle" && math.Abs(px/r)*1.3+math.Abs(py/r) < .37 {
					return white, 1
				}
				if ellipse(px-r*.23, py-r*.19, r*.16, r*.16) < 1 || ellipse(px+r*.21, py+r*.31, r*.08, r*.08) < 1 {
					return white, 1
				}
				return hex(0x17101b).mix(hex(0x5d414f), clamp(.36-py/r)), 1
			}
			return white.mix(hex(0xe0bccd), q*q*.38+dy/r*.13), 1
		}
		c = c.mix(ink, .21*clamp(1-ellipse(dx, dy-1, r+2, r+2)))
	}
	if s.topic != "code" && s.topic != "study" {
		my := 70.
		if s.Eyes == "pair" || s.mood == "happy" {
			my = 60
		}
		if s.mood == "curious" || s.mood == "thinking" {
			if ellipse(x-52, y-my, 2, 2.4) < 1 {
				return ink, 1
			}
		} else {
			bend := 1.8
			if s.mood == "concerned" {
				bend = -bend
			}
			if math.Abs(x-52) < 4.2 && math.Abs(y-my+bend*sq((x-52)/4.2)) < 1.1 {
				return ink, 1
			}
		}
	}
	return c, 1
}

func prop(topic string, x, y float64) (rgb, bool) {
	u := math.Abs(x - 52)
	switch topic {
	case "code":
		if y >= 88 && y < 92 && u < 28-(y-88)*.7 {
			return hex(0xd5deef).mix(hex(0x8795bd), (y-88)/4), true
		}
		if y > 66 && y < 88 && u < 23-(y-66)*.1 {
			if math.Abs(u-5+math.Abs(y-77)*.8) < 1.25 && math.Abs(y-77) < 4.6 {
				return hex(0xd1f4ff), true
			}
			return hex(0x59668c).mix(hex(0x22243f), (y-66)/21), true
		}
	case "study":
		v := y + u*.21
		if u < 25 && v > 72 && v < 94 {
			if u > 22 || v > 91 || v < 74 || u < 1 {
				return hex(0x247d72), true
			}
			if u > 5 && u < 19 && (math.Abs(v-79) < .85 || math.Abs(v-84) < .85) {
				return hex(0xbc9c73), true
			}
			return hex(0xfff6d4).mix(hex(0xdbad8e), sq(clamp(1-u/10))), true
		}
	case "language":
		if ellipse(x-75, y-73, 15, 15) < 1 {
			if math.Abs(ellipse(x-75, y-73, 7, 14)-1) < .26 || math.Abs(y-73) < 1 || math.Abs(math.Abs(y-73)-7) < .8 {
				return white, true
			}
			return hex(0x47cde4).mix(hex(0x4555da), (y-58)/28), true
		}
	case "creative":
		if ellipse(x-76, y-73, 15, 15) < 1 {
			for i, p := range [][2]float64{{68, 70}, {74, 65}, {82, 69}, {83, 78}} {
				if ellipse(x-p[0], y-p[1], 3, 3) < 1 {
					return hex([4]uint32{0xff6587, 0xffad23, 0x47c39a, 0x7554dc}[i]), true
				}
			}
			if ellipse(x-71, y-79, 3, 3) < 1 {
				return ink, true
			}
			return hex(0xffebb8), true
		}
	}
	return rgb{}, false
}

// Render supersamples in premultiplied alpha so edges stay clean on dark panels.
func Render(style Style, topic, mood string, blink bool, size int) *image.RGBA {
	style.Normalize()
	n, _ := strconv.ParseUint(style.Color, 16, 24)
	s := sprite{style, hex(uint32(n)), topic, mood, blink}
	im := image.NewRGBA(image.Rect(0, 0, size, size))
	for j := 0; j < size; j++ {
		for i := 0; i < size; i++ {
			var r, g, b, a float64
			for _, dy := range []float64{.25, .75} {
				for _, dx := range []float64{.25, .75} {
					c, t := s.pixel((float64(i)+dx)*100/float64(size), (float64(j)+dy)*100/float64(size))
					r += t * c.r
					g += t * c.g
					b += t * c.b
					a += t
				}
			}
			im.SetRGBA(i, j, color.RGBA{uint8(r/4 + .5), uint8(g/4 + .5), uint8(b/4 + .5), uint8(255*a/4 + .5)})
		}
	}
	return im
}
