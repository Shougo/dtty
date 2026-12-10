package paint

import (
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/width"
)

// Toast paints a short message ("Copied to clipboard") in a box near the
// bottom of the window, centered, in the reverse of the default colors.
// It is drawn over the grid when the window is presented and is not part
// of the screen texture, so it goes away with the next present that
// leaves it out. It returns the area it covers.
func Toast(p Painter, s *screen.Screen, f *font.Set, text string, winW, winH int) Rect {
	if text == "" || winW <= 0 || winH <= 0 {
		return Rect{}
	}
	cells := width.Layout(text, false)
	padX, padY := f.CellW, f.CellH/3
	w := width.Cells(cells)*f.CellW + 2*padX
	h := f.CellH + 2*padY
	if w > winW {
		// Clip the text to the window rather than drawing past it.
		w = winW
	}
	x := (winW - w) / 2
	y := max(0, winH-h-f.CellH)
	fg, bg := s.DefaultBG, s.DefaultFG
	p.FillRect(x, y, w, h, bg)
	tx, ty := x+padX, y+padY
	for _, c := range cells {
		cw := c.Width * f.CellW
		if tx+cw > x+w {
			break
		}
		if g := f.Glyph(c.Text, 0, c.Width); !g.Empty() {
			p.DrawGlyph(g, tx+g.X, ty+g.Y, fg)
		}
		tx += cw
	}
	return Rect{X: x, Y: y, W: w, H: h}
}
