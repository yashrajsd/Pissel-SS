package memory

import (
	_ "embed"
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed potion.i8
var table string

const dims = 256

type vector [dims]float32

// WordPiece vocabulary points into read-only executable memory. Decode only
// the rows selected by a query or a newly archived OCR passage.
var vocab = sync.OnceValue(func() map[string]int {
	m := make(map[string]int, 29528)
	for i := 0; i < len(table); {
		n := int(table[i]) | int(table[i+1])<<8
		i += 2
		m[table[i:i+n]] = i + n
		i += n + 4 + dims
	}
	return m
})

func embed(text string) (v vector) {
	dict := vocab()
	add := func(offset int) {
		scale := math.Float32frombits(binary.LittleEndian.Uint32([]byte(table[offset : offset+4])))
		for j := range v {
			v[j] += scale * float32(int8(table[offset+4+j]))
		}
	}
	for _, word := range terms(text) {
		if i, ok := dict[word]; ok {
			add(i)
			continue
		}
		if len(word) > 100 {
			continue
		}
		var ids [100]int
		n := 0
		for len(word) > 0 {
			end := len(word)
			for end > 0 {
				part := word[:end]
				if n > 0 {
					part = "##" + part
				}
				if i, ok := dict[part]; ok {
					ids[n] = i
					n++
					break
				}
				_, size := utf8.DecodeLastRuneInString(word[:end])
				end -= size
			}
			if end == 0 {
				n = 0
				break
			}
			word = word[end:]
		}
		for _, i := range ids[:n] {
			add(i)
		}
	}
	if norm := dot(&v, &v); norm > 0 {
		scale := float32(1 / math.Sqrt(float64(norm)))
		for i := range v {
			v[i] *= scale
		}
	}
	return
}
func dot(a, b *vector) (s float32) {
	for i := range a {
		s += a[i] * b[i]
	}
	return
}

type passage struct {
	Start uint32
	Vec   vector
}

// Overlap prevents a command or sentence at a chunk boundary disappearing.
func passages(text string) []passage {
	var out []passage
	for start := 0; start < len(text); {
		end := min(len(text), start+240)
		if end < len(text) {
			for !utf8.RuneStart(text[end]) {
				end--
			}
			if at := strings.LastIndexFunc(text[start:end], unicode.IsSpace); at > 180 {
				end = start + at
			}
		}
		v := embed(text[start:end])
		if v != (vector{}) {
			out = append(out, passage{uint32(start), v})
		}
		if end == len(text) {
			break
		}
		start = end - 60
		for !utf8.RuneStart(text[start]) {
			start++
		}
	}
	return out
}
