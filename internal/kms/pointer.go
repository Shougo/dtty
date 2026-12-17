package kms

import (
	"strings"

	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
)

// The mouse pointer is drawn by dtty, over each frame, as an overlay: a
// VT has no cursor theme. 'X' is the outline, '.' the fill.
var (
	arrowShape = shape(`
X
XX
X.X
X..X
X...X
X....X
X.....X
X......X
X.......X
X........X
X.........X
X......XXXXX
X...X..X
X..XX..X
X.X  X..X
XX   X..X
X     X..X
      X..X
       XX`, 0, 0)
	ibeamShape = shape(`
XXX XXX
X..X..X
 XX.XX
  X.X
  X.X
  X.X
  X.X
  X.X
  X.X
  X.X
  X.X
  X.X
  X.X
 XX.XX
X..X..X
XXX XXX`, 3, 8)
)

// pointerShape is a pointer image and its hot spot.
type pointerShape struct {
	rows   []string
	hx, hy int
}

func shape(art string, hx, hy int) pointerShape {
	return pointerShape{rows: strings.Split(strings.TrimPrefix(art, "\n"), "\n"), hx: hx, hy: hy}
}

const (
	pointerOutline = screen.Color(0x000000)
	pointerFill    = screen.Color(0xffffff)
	// A link gets the arrow filled in blue, rather than a hand.
	pointerLinkFill = screen.Color(0x8cc8ff)
)

// pointerScale is the size of a pointer pixel for the display's DPI.
func pointerScale(dpi float64) int { return max(1, int(dpi/96+0.5)) }

// drawPointer draws the pointer of kind k with its hot spot at (x, y),
// each of its pixels s x s.
func drawPointer(p paint.Painter, k ui.Pointer, x, y, s int) {
	sh, fill := arrowShape, pointerFill
	switch k {
	case ui.PointerText:
		sh = ibeamShape
	case ui.PointerLink:
		fill = pointerLinkFill
	}
	x0, y0 := x-sh.hx*s, y-sh.hy*s
	for r, row := range sh.rows {
		// Runs of one color, as fewer rectangles.
		for c := 0; c < len(row); {
			ch := row[c]
			n := 1
			for c+n < len(row) && row[c+n] == ch {
				n++
			}
			switch ch {
			case 'X':
				p.FillRect(x0+c*s, y0+r*s, n*s, s, pointerOutline)
			case '.':
				p.FillRect(x0+c*s, y0+r*s, n*s, s, fill)
			}
			c += n
		}
	}
}
