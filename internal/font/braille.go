package font

import (
	"math"
	"unicode/utf8"
)

// brailleDots are the column and row of the dot that each bit of a braille
// pattern (U+2800 + bits) raises.
var brailleDots = [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}

// isBraille reports whether text is one braille pattern.
func isBraille(text string) bool {
	r, n := utf8.DecodeRuneInString(text)
	return r >= 0x2800 && r <= 0x28FF && n == len(text)
}

// braille draws a braille pattern without a font. Programs use the
// patterns as pixels, two by four in a cell, to draw graphs and sprites,
// so every dot must keep its place in the cell and the dots of
// neighbouring cells must line up. A font does neither: its dots are
// spaced for its own cell, and fit centers the ink of a fallback font's
// glyph, which moves ⠁ and ⠈ to the same place. The cell is divided into
// 2×4 equal parts with a dot in the middle of each. Ghostty and kitty
// draw braille themselves too.
func (s *Set) braille(r rune) *Glyph {
	d := max(1, int(math.Round(min(float64(s.CellW)/4, float64(s.CellH)/8))))
	c := newCanvas(s.CellW, s.CellH)
	for bit, at := range brailleDots {
		if r&(1<<bit) != 0 {
			c.dot((2*at[0]+1)*s.CellW/4-d/2, (2*at[1]+1)*s.CellH/8-d/2, d)
		}
	}
	return c.trim()
}

// dot draws a disc d pixels wide with its top left at x0, y0. Below three
// pixels it is a square: a disc would only be a fainter one.
func (c *canvas) dot(x0, y0, d int) {
	mid := float64(d-1) / 2
	for y := range d {
		for x := range d {
			a := 1.0
			if d >= 3 {
				// The coverage of a pixel on the edge, by its distance.
				a = float64(d)/2 + 0.5 - math.Hypot(float64(x)-mid, float64(y)-mid)
			}
			px, py := x0+x, y0+y
			if a > 0 && px >= 0 && py >= 0 && px < c.w && py < c.h {
				c.pix[py*c.w+px] = byte(math.Round(255 * min(a, 1)))
			}
		}
	}
}
