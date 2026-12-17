package ui

import "github.com/Shougo/dtty/internal/screen"

// view is what a client of a session shows of the terminal's grid when
// their sizes differ (docs/vt-design.md, 4.10): the grid is the size of
// the active client. A smaller grid is drawn at the top left, the rest
// in the default background (letterbox). A larger one is cropped: the
// columns on the right, and the rows away from the cursor, keeping it
// on the last row shown as a shell would scroll. Images are scaled from
// the grid's cells to the client's.
type view struct {
	// off is the grid row shown on the first row.
	off int
	// imageGen is the grid's ImageGen last shown.
	imageGen uint64
	// cell and gridCell are the cell sizes the images were last placed
	// for.
	cell, gridCell [2]int
	// gridSize is the grid's size last shown: rows of the view past a
	// grid that shrank must be blanked.
	gridSize [2]int
	shown    bool
}

// size is the client's grid and cell size.
type viewSize struct {
	cols, rows   int
	cellW, cellH int
}

// update copies into s the part of g a client of size vs shows, with
// g's cells of gcw x gch pixels. It marks the rows of s that changed
// and reports whether anything did. It takes g's dirty rows.
func (v *view) update(s, g *screen.Screen, vs viewSize, gcw, gch int) bool {
	cols, rows := vs.cols, vs.rows
	if cols < 1 || rows < 1 {
		cols, rows = g.Width, g.Height
	}
	full := !v.shown
	v.shown = true
	if s.Width != cols || s.Height != rows {
		s.Resize(cols, rows)
		full = true
	}
	off := 0
	if g.Height > rows {
		off = min(max(g.Cursor.Row-rows+1, 0), g.Height-rows)
	}
	if gs := [2]int{g.Width, g.Height}; gs != v.gridSize {
		v.gridSize = gs
		full = true
	}
	if off != v.off {
		v.off = off
		full = true
	}
	if s.DefaultFG != g.DefaultFG || s.DefaultBG != g.DefaultBG {
		s.DefaultFG, s.DefaultBG = g.DefaultFG, g.DefaultBG
		full = true
	}
	changed := full
	dirty := g.TakeDirty()
	if full {
		for r := range rows {
			v.copyRow(s, g, r)
		}
		s.MarkAllDirty()
	} else {
		for _, gr := range dirty {
			if r := gr - off; r >= 0 && r < rows {
				v.copyRow(s, g, r)
				s.MarkDirty(r)
				changed = true
			}
		}
	}

	c := g.Cursor
	c.Row -= off
	if c.Row < 0 || c.Row >= rows || c.Col >= cols {
		c.Visible = false
	}
	if s.Cursor != c {
		s.MarkDirty(s.Cursor.Row)
		s.MarkDirty(c.Row)
		s.Cursor = c
		changed = true
	}
	s.PasswordInput = g.PasswordInput

	cell, gridCell := [2]int{max(vs.cellW, 1), max(vs.cellH, 1)}, [2]int{max(gcw, 1), max(gch, 1)}
	if vs.cellW < 1 || vs.cellH < 1 {
		cell = gridCell
	}
	if full || g.ImageGen != v.imageGen || cell != v.cell || gridCell != v.gridCell {
		v.imageGen, v.cell, v.gridCell = g.ImageGen, cell, gridCell
		s.Images = scaleImages(g.Images, off*gridCell[1], cell, gridCell)
		s.ImageGen++
		changed = true
	}
	return changed
}

// copyRow copies the grid row shown on row r of s, cut or filled to the
// width of s.
func (v *view) copyRow(s, g *screen.Screen, r int) {
	dst := s.Row(r)
	blank := screen.Cell{Width: 1, FG: g.DefaultFG, BG: g.DefaultBG}
	n := 0
	if gr := r + v.off; gr < g.Height {
		n = copy(dst, g.Row(gr))
		// A double-width character cut in half at the right edge.
		if n > 0 && n < g.Width && dst[n-1].Width == 2 {
			dst[n-1] = blank
		}
	}
	for c := n; c < len(dst); c++ {
		dst[c] = blank
	}
}

// scaleImages moves images up by dy grid pixels and scales them from
// grid cells to the client's cells.
func scaleImages(images []screen.Image, dy int, cell, gridCell [2]int) []screen.Image {
	if len(images) == 0 {
		return nil
	}
	out := make([]screen.Image, len(images))
	sx := func(v int) int { return v * cell[0] / gridCell[0] }
	sy := func(v int) int { return v * cell[1] / gridCell[1] }
	for i, im := range images {
		im.X, im.W = sx(im.X), max(sx(im.W), 1)
		im.Y, im.H = sy(im.Y-dy), max(sy(im.H), 1)
		out[i] = im
	}
	return out
}

// gridRow is the grid row shown on row r.
func (v *view) gridRow(r int) int { return r + v.off }
