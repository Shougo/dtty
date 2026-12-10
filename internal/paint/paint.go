// Package paint turns screen state into drawing operations. It is shared
// by the SDL renderer and the image renderer used in tests, so what the
// tests see is what the window shows.
//
// Ported from ng (github.com/Shougo/ng, internal/paint), with ng's
// highlight table replaced by the colors that each cell carries.
package paint

import (
	"image"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
)

// Painter receives drawing operations in pixel coordinates.
type Painter interface {
	FillRect(x, y, w, h int, c screen.Color)
	// DrawGlyph blends a coverage bitmap whose top-left corner is (x, y).
	DrawGlyph(g *font.Glyph, x, y int, c screen.Color)
	// DrawImage draws the part src of b, scaled to fill dst. Images
	// keep their own colors and alpha.
	DrawImage(b *screen.Bitmap, src FRect, dst image.Rectangle)
}

func styleOf(c screen.Cell) font.Style {
	var s font.Style
	if c.Bold {
		s |= font.Bold
	}
	if c.Italic {
		s |= font.Italic
	}
	return s
}

// faint halves the distance of c from bg, for SGR 2.
func faint(c, bg screen.Color) screen.Color {
	cr, cg, cb := c.RGB()
	br, bgg, bb := bg.RGB()
	mix := func(a, b uint8) screen.Color { return screen.Color((int(a) + int(b)) / 2) }
	return mix(cr, br)<<16 | mix(cg, bgg)<<8 | mix(cb, bb)
}

// Row paints one whole grid row: backgrounds, text and decorations.
func Row(p Painter, s *screen.Screen, f *font.Set, row int) {
	RowBackground(p, s, f, row, false)
	RowText(p, s, f, row)
}

// RowBackground paints the background colors of a row. With
// skipDefault, cells with the default background color are left alone,
// for drawing over images below the background (see screen.ImageLayer).
func RowBackground(p Painter, s *screen.Screen, f *font.Set, row int, skipDefault bool) {
	y := row * f.CellH
	cells := s.Row(row)

	// Backgrounds, merged into runs of equal color.
	start := 0
	runBG := cells[0].BG
	for col := 1; col <= len(cells); col++ {
		var bg screen.Color
		if col < len(cells) {
			if bg = cells[col].BG; bg == runBG {
				continue
			}
		}
		if !skipDefault || runBG != s.DefaultBG {
			p.FillRect(start*f.CellW, y, (col-start)*f.CellW, f.CellH, runBG)
		}
		start, runBG = col, bg
	}
}

// RowText paints the text and decorations of a row.
func RowText(p Painter, s *screen.Screen, f *font.Set, row int) {
	y := row * f.CellH
	for col, c := range s.Row(row) {
		if c.Width == 0 || c.Invisible {
			continue
		}
		fg := c.FG
		if c.Faint {
			fg = faint(fg, c.BG)
		}
		x := col * f.CellW
		if g := glyph(s, f, row, col); g != nil && !g.Empty() {
			p.DrawGlyph(g, x+g.X, y+g.Y, fg)
		}
		if c.Underline == screen.UnderlineNone && s.InLink(row, col) {
			// The link under the pointer, as Alacritty shows it.
			c.Underline, c.SP = screen.UnderlineSingle, fg
		}
		decorate(p, f, c, x, y, c.Width*f.CellW, fg)
	}
}

// glyph returns the bitmap for the cell at (row, col), or nil for a blank
// cell. A one-cell symbol drawn wider than its cell (a Nerd Font icon)
// keeps its own size and overflows into the next cell when that cell is
// blank, as in other terminals; otherwise it is shrunk into its cell.
func glyph(s *screen.Screen, f *font.Set, row, col int) *font.Glyph {
	g, _ := spillGlyph(s, f, row, col)
	return g
}

// spillGlyph is glyph, also reporting how many cells the bitmap covers.
func spillGlyph(s *screen.Screen, f *font.Set, row, col int) (*font.Glyph, int) {
	c := s.Cell(row, col)
	w := max(1, c.Width)
	if blank(c.Text) {
		return nil, w
	}
	g := f.Glyph(c.Text, styleOf(c), w)
	if g.Wide && col+1 < s.Width {
		if n := s.Cell(row, col+1); n.Width == 1 && blank(n.Text) {
			return f.Spill(c.Text, styleOf(c)), 2
		}
	}
	return g, w
}

func blank(text string) bool { return text == "" || text == " " }

// decorate draws underlines, strikethrough and overline inside the cell
// box.
func decorate(p Painter, f *font.Set, c screen.Cell, x, y, w int, fg screen.Color) {
	if c.Underline == screen.UnderlineNone && !c.Strike && !c.Overline {
		return
	}
	sp := c.SP
	t := max(1, f.CellH/16)
	if c.Overline {
		p.FillRect(x, y, w, t, fg)
	}
	uy := min(f.Baseline+max(1, f.CellH/14), f.CellH-t)
	switch c.Underline {
	case screen.UnderlineSingle:
		p.FillRect(x, y+uy, w, t, sp)
	case screen.UnderlineDouble:
		p.FillRect(x, y+max(0, uy-t-1), w, t, sp)
		p.FillRect(x, y+uy, w, t, sp)
	case screen.UnderlineCurly:
		// A zigzag two thicknesses tall, ending at the underline position.
		amp := 2 * t
		top := min(uy, f.CellH-amp)
		step := max(2, f.CellW/4)
		for i := 0; i < w; i += step {
			dy := 0
			if (i/step)%2 == 1 {
				dy = amp - t
			}
			p.FillRect(x+i, y+top+dy, min(step, w-i), t, sp)
		}
	case screen.UnderlineDotted:
		for i := 0; i < w; i += 2 * t {
			p.FillRect(x+i, y+uy, t, t, sp)
		}
	case screen.UnderlineDashed:
		dash := max(2, f.CellW/2)
		for i := 0; i < w; i += 2 * dash {
			p.FillRect(x+i, y+uy, min(dash, w-i), t, sp)
		}
	}
	if c.Strike {
		p.FillRect(x, y+f.Baseline*2/3, w, t, fg)
	}
}

// Padding fills the area right of and below the grid with the default
// background, for windows that are not an exact multiple of the cell size.
func Padding(p Painter, s *screen.Screen, f *font.Set, winW, winH int) {
	gw, gh := s.Width*f.CellW, s.Height*f.CellH
	if winW > gw {
		p.FillRect(gw, 0, winW-gw, winH, s.DefaultBG)
	}
	if winH > gh {
		p.FillRect(0, gh, gw, winH-gh, s.DefaultBG)
	}
}

// cursorCell returns the cell the cursor is drawn on: the start of a
// double-width character when the cursor is on its right half.
func cursorCell(s *screen.Screen) (row, col int) {
	row, col = s.Cursor.Row, s.Cursor.Col
	row, col = min(max(row, 0), s.Height-1), min(max(col, 0), s.Width-1)
	if s.Cell(row, col).Width == 0 && col > 0 {
		col--
	}
	return row, col
}

// Cursor paints the cursor over the grid. An unfocused window shows a
// hollow block, as other terminals do. During password input the cursor
// is a padlock, focused or not, as in Ghostty.
func Cursor(p Painter, s *screen.Screen, f *font.Set, focused bool) {
	if !s.Cursor.Visible || s.Width == 0 || s.Height == 0 {
		return
	}
	row, col := cursorCell(s)
	c := s.Cell(row, col)
	w := max(1, c.Width)
	x, y := col*f.CellW, row*f.CellH
	cw := w * f.CellW
	color := c.FG // the text color, as Ghostty does by default
	if s.Cursor.HasColor {
		color = s.Cursor.Color
	}
	if s.PasswordInput {
		padlock(p, x, y, f.CellW, f.CellH, color, c.BG)
		return
	}
	t := max(1, f.CellH/16)

	shape := s.Cursor.Shape
	if !focused {
		shape = screen.CursorBlockHollow
	}
	switch shape {
	case screen.CursorBar:
		p.FillRect(x, y, max(1, f.CellW/8), f.CellH, color)
	case screen.CursorUnderline:
		p.FillRect(x, y+f.CellH-2*t, cw, 2*t, color)
	case screen.CursorBlockHollow:
		p.FillRect(x, y, cw, t, color)
		p.FillRect(x, y+f.CellH-t, cw, t, color)
		p.FillRect(x, y, t, f.CellH, color)
		p.FillRect(x+cw-t, y, t, f.CellH, color)
	default:
		// The cell in reverse colors. A symbol overflowing into the next
		// cell gets a cursor as wide as its drawing, so that none of it
		// is hidden or half recolored.
		g, covered := spillGlyph(s, f, row, col)
		p.FillRect(x, y, covered*f.CellW, f.CellH, color)
		if g != nil && !g.Empty() && !c.Invisible {
			text := c.BG
			if s.HasCursorText {
				text = s.CursorText
			}
			p.DrawGlyph(g, x+g.X, y+g.Y, text)
		}
	}
}

// padlock draws a padlock in the cell at (x, y) of size w×h: a body with
// a keyhole in bg, and a shackle over it. It is made of rectangles so
// that it needs no font and scales with the cell.
func padlock(p Painter, x, y, w, h int, fg, bg screen.Color) {
	// Three quarters of the cell high and centered in it, as Ghostty draws
	// its lock icon (Nerd Font U+F023): the body below, the shackle above.
	lh := max(5, h*3/4)
	top := y + (h-lh)/2
	t := max(1, w/6) // stroke of the shackle
	bw := max(3, w-2*max(1, w/12))
	bh := max(2, lh*11/20)
	bx := x + (w-bw)/2
	by := top + lh - bh
	p.FillRect(bx, by, bw, bh, fg)

	sw := max(3, bw*2/3)
	sh := lh - bh
	sx := x + (w-sw)/2
	p.FillRect(sx, top, sw, t, fg)
	p.FillRect(sx, top, t, sh, fg)
	p.FillRect(sx+sw-t, top, t, sh, fg)

	kw, kh := max(1, bw/5), max(1, bh*2/5)
	p.FillRect(x+(w-kw)/2, by+(bh-kh)/2, kw, kh, bg)
}
