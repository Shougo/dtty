package fb

import (
	"image"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// Shadow is the painted grid, kept between frames in system memory, as
// the GL front end keeps it in a texture: only the rows that changed are
// painted again. Each row is painted on its own, clipped to its band of
// pixels, in the order of screen.ImageLayer (default background, images
// below the backgrounds, cell backgrounds, images below the text, text,
// images above the text), so that painting some rows gives the same
// pixels as painting all of them.
type Shadow struct {
	C *Canvas
	p *Painter

	// imageGen is the screen.ImageGen last painted, and imageRows the
	// rows its images covered, so that the rows of images that went
	// away or moved are painted again.
	imageGen  uint64
	imageRows []int
	painted   bool
}

// NewShadow returns a shadow canvas of w x h pixels.
func NewShadow(w, h int) *Shadow {
	c := NewCanvas(w, h)
	return &Shadow{C: c, p: NewPainter(c)}
}

// Invalidate makes the next Paint paint everything.
func (sh *Shadow) Invalidate() { sh.painted = false }

// imageRows returns the rows that the images of s cover, for cells
// cellH pixels high.
func imageRows(s *screen.Screen, cellH int) []int {
	var rows []int
	seen := map[int]bool{}
	for _, im := range s.Images {
		if im.H <= 0 || cellH <= 0 {
			continue
		}
		top := max(0, im.Y/cellH)
		bottom := min(s.Height-1, (im.Y+im.H-1)/cellH)
		for r := top; r <= bottom; r++ {
			if !seen[r] {
				seen[r] = true
				rows = append(rows, r)
			}
		}
	}
	return rows
}

// Paint paints the rows of s that changed (s.TakeDirty), and everything
// after Invalidate or on the first call, and returns the area that
// changed. When every row changed, the padding right of and below the
// grid is painted too, as the GL front end does.
func (sh *Shadow) Paint(s *screen.Screen, f *font.Set) []image.Rectangle {
	if s.ImageGen != sh.imageGen || !sh.painted {
		// The rows of the old images and of the new ones.
		for _, r := range sh.imageRows {
			s.MarkDirty(r)
		}
		sh.imageRows = imageRows(s, f.CellH)
		for _, r := range sh.imageRows {
			s.MarkDirty(r)
		}
		sh.imageGen = s.ImageGen
	}
	var damage []image.Rectangle
	if !sh.painted {
		sh.painted = true
		s.MarkAllDirty()
	}
	rows := s.TakeDirty()
	if len(rows) == s.Height {
		// Everything, as after a change of the default background: the
		// area right of and below the grid too.
		sh.p.Clip = sh.C.Bounds()
		paint.Padding(sh.p, s, f, sh.C.W, sh.C.H)
		damage = append(damage, sh.C.Bounds())
	}
	gridW := s.Width * f.CellW
	for _, r := range rows {
		band := image.Rect(0, r*f.CellH, gridW, (r+1)*f.CellH).Intersect(sh.C.Bounds())
		if band.Empty() {
			continue
		}
		sh.paintRow(s, f, r, band)
		damage = append(damage, band)
	}
	sh.p.Clip = sh.C.Bounds()
	return damage
}

// paintRow paints row r into its band.
func (sh *Shadow) paintRow(s *screen.Screen, f *font.Set, r int, band image.Rectangle) {
	p := sh.p
	p.Clip = band
	if len(s.Images) == 0 {
		// Nothing goes between the layers: each pixel is filled once.
		paint.Row(p, s, f, r)
		return
	}
	p.FillRect(band.Min.X, band.Min.Y, band.Dx(), band.Dy(), s.DefaultBG)
	paint.Images(p, s, f, screen.ImageBelowBackground)
	paint.RowBackground(p, s, f, r, true)
	paint.Images(p, s, f, screen.ImageBelowText)
	paint.RowText(p, s, f, r)
	paint.Images(p, s, f, screen.ImageAboveText)
}
