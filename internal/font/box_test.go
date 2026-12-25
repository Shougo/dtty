package font

import (
	"testing"
)

// cellPix is the coverage of the whole cell of g.
func cellPix(s *Set, g *Glyph, w int) *canvas {
	c := newCanvas(w, s.CellH)
	for y := range g.H {
		copy(c.pix[(g.Y+y)*c.w+g.X:][:g.W], g.Pix[y*g.Stride:])
	}
	return c
}

// edge returns the pixels of the cell along its upper (0), right, lower or
// left (3) edge.
func (c *canvas) edge(side int) string {
	if side == 0 {
		return string(c.pix[:c.w])
	}
	if side == 2 {
		return string(c.pix[(c.h-1)*c.w:])
	}
	x := 0
	if side == 1 {
		x = c.w - 1
	}
	var p []byte
	for y := range c.h {
		p = append(p, c.pix[y*c.w+x])
	}
	return string(p)
}

// boxSizes calls f with sets of all usual cell sizes. They have no fonts:
// drawing with one would crash.
func boxSizes(f func(s *Set)) {
	for w := 5; w <= 40; w++ {
		for h := 10; h <= 80; h += 1 + h/20 {
			f(&Set{CellW: w, CellH: h})
		}
	}
}

// TestBoxJoins checks that the arms of box drawing characters reach the
// edges of the cell exactly where those of the straight lines do, so that
// neighbouring cells join, and that nothing else touches the edges.
func TestBoxJoins(t *testing.T) {
	straight := map[byte][2]rune{light: {'│', '─'}, heavy: {'┃', '━'}, double: {'║', '═'}}
	arcs := map[rune]string{'╭': "0110", '╮': "0011", '╯': "1001", '╰': "1100"}
	boxSizes(func(s *Set) {
		draw := func(r rune) *canvas { return cellPix(s, s.box(r, s.CellW), s.CellW) }
		want := map[byte][2]string{noArm: {string(make([]byte, s.CellW)), string(make([]byte, s.CellH))}}
		for kind, l := range straight {
			v, h := draw(l[0]), draw(l[1])
			want[kind] = [2]string{v.edge(0), h.edge(1)}
			if v.edge(2) != v.edge(0) || h.edge(3) != h.edge(1) {
				t.Fatalf("%dx%d: %c or %c does not join itself", s.CellW, s.CellH, l[0], l[1])
			}
		}
		for r := rune(0x2500); r < 0x2580; r++ {
			arms := boxArms[r-0x2500]
			if arcs[r] != "" {
				arms = arcs[r]
			}
			if arms == "" {
				continue
			}
			c := draw(r)
			for side := range 4 {
				if c.edge(side) != want[arms[side]][side%2] {
					t.Fatalf("%dx%d: %c does not join at side %d", s.CellW, s.CellH, r, side)
				}
			}
		}
	})
}

// TestBoxLines checks that straight lines have no gap within the cell and
// that every row and column of a cross's lines is solid.
func TestBoxLines(t *testing.T) {
	boxSizes(func(s *Set) {
		for _, r := range "─━═│┃║┼╋╬╪╫" {
			c := cellPix(s, s.box(r, s.CellW), s.CellW)
			for _, a := range c.pix {
				if a != 0 && a != 255 {
					t.Fatalf("%dx%d: %c is blurred", s.CellW, s.CellH, r)
				}
			}
			if r == '│' || r == '┃' || r == '║' {
				for y := range c.h {
					if string(c.pix[y*c.w:][:c.w]) != c.edge(0) {
						t.Fatalf("%dx%d: %c is broken at row %d", s.CellW, s.CellH, r, y)
					}
				}
			}
		}
	})
}

// TestBlocks checks that complementary block elements fill the cell
// without a gap or an overlap.
func TestBlocks(t *testing.T) {
	boxSizes(func(s *Set) {
		for _, p := range []string{"▀▄", "▌▐", "▘▟", "▝▙", "▖▜", "▗▛", "▚▞", "▉▕", "▇▔"} {
			var sum []int
			for _, r := range p {
				c := cellPix(s, s.box(r, s.CellW), s.CellW)
				if sum == nil {
					sum = make([]int, len(c.pix))
				}
				for i, a := range c.pix {
					sum[i] += int(a)
				}
			}
			for i, a := range sum {
				if a != 255 {
					t.Fatalf("%dx%d: %s: coverage %d at %d,%d", s.CellW, s.CellH, p, a, i%s.CellW, i/s.CellW)
				}
			}
		}
	})
}

// TestBoxNoFont checks which characters are drawn without a font, in every
// style and over one or two cells ('ambiwidth' "double"), and that they
// never count as wide symbols.
func TestBoxNoFont(t *testing.T) {
	s := newTestSet(t)
	for _, span := range [][2]rune{{0x2500, 0x259F}, {0xE0B0, 0xE0BF}} {
		for r := span[0]; r <= span[1]; r++ {
			for cells := 1; cells <= 2; cells++ {
				want := s.box(r, cells*s.CellW)
				if want == nil || want.Empty() {
					t.Fatalf("%c (%U) is not drawn", r, r)
				}
				for _, style := range []Style{0, Bold, Italic} {
					g := s.Glyph(string(r), style, cells)
					checkFits(t, s, g, cells, string(r))
					if string(g.Pix) != string(want.Pix) || g.Wide {
						t.Errorf("%c (%U), style %d, %d cells: drawn with a font", r, r, style, cells)
					}
				}
			}
		}
	}
	for _, r := range []rune{0x24FF, 0x25A0, 0xE0AF, 0xE0C0} {
		if s.box(r, s.CellW) != nil {
			t.Errorf("%U is drawn without a font", r)
		}
	}
}

// TestBoxCombining checks that a combining character on a box drawing
// character is drawn, which takes a font.
func TestBoxCombining(t *testing.T) {
	s, err := NewSet("DejaVu Sans Mono:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no usable font: %v", err)
	}
	t.Cleanup(s.Close)
	const text = "─\u0301"
	if f, _ := s.faceFor('─', 0, 1, false); f == nil || !s.drawable(f, '\u0301') {
		t.Skip("no font with both characters")
	}
	if string(s.Glyph(text, 0, 1).Pix) == string(s.Glyph("─", 0, 1).Pix) {
		t.Error("the combining character is not drawn")
	}
}
