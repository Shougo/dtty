package font

import (
	"fmt"
	"testing"
)

// TestBrailleGrid checks that the dots of braille patterns form one even
// grid over neighbouring cells, whatever the cell size.
func TestBrailleGrid(t *testing.T) {
	for w := 4; w <= 40; w++ {
		for h := 8; h <= 80; h++ {
			s := &Set{CellW: w, CellH: h}
			var x, y [8]int
			size := 0
			for bit := range 8 {
				g := s.braille(0x2800 + 1<<bit)
				if g.Empty() || g.W != g.H || (size != 0 && g.W != size) {
					t.Fatalf("%dx%d: dot %d is %dx%d, others %d", w, h, bit+1, g.W, g.H, size)
				}
				checkFits(t, s, g, 1, fmt.Sprintf("dot %d", bit+1))
				x[bit], y[bit], size = g.X, g.Y, g.W
			}
			for bit, at := range brailleDots {
				first := [2]int{0, 3}[at[0]]
				if x[bit] != x[first] || y[bit] != y[[4]int{0, 1, 2, 6}[at[1]]] {
					t.Fatalf("%dx%d: dot %d at %d,%d is out of line", w, h, bit+1, x[bit], y[bit])
				}
			}
			// The gaps, the last one to the next cell. Whole pixels cannot
			// divide every size evenly, so they may differ by one.
			even(t, w, h, "columns", x[3]-x[0], x[0]+w-x[3])
			even(t, w, h, "rows", y[1]-y[0], y[2]-y[1], y[6]-y[2], y[0]+h-y[6])
		}
	}
}

func even(t *testing.T, w, h int, what string, steps ...int) {
	t.Helper()
	lo, hi := steps[0], steps[0]
	for _, n := range steps {
		lo, hi = min(lo, n), max(hi, n)
	}
	if hi-lo > 1 {
		t.Errorf("%dx%d: steps between %s are %v", w, h, what, steps)
	}
}

// TestBraillePatterns checks that every pattern is the sum of its dots,
// and that no font replaces them.
func TestBraillePatterns(t *testing.T) {
	s := newTestSet(t)
	paint := func(c *canvas, g *Glyph) {
		for y := range g.H {
			copy(c.pix[(g.Y+y)*c.w+g.X:][:g.W], g.Pix[y*g.W:])
		}
	}
	for r := rune(0x2800); r <= 0x28FF; r++ {
		want := newCanvas(s.CellW, s.CellH)
		for bit := range 8 {
			if r&(1<<bit) != 0 {
				paint(want, s.Glyph(string(0x2800+rune(1)<<bit), 0, 1))
			}
		}
		for _, style := range []Style{0, Bold, Italic} {
			got := newCanvas(s.CellW, s.CellH)
			paint(got, s.Glyph(string(r), style, 1))
			if string(got.pix) != string(want.pix) {
				t.Errorf("%c (%U), style %d: not the dots it is made of", r, r, style)
			}
		}
	}
}
