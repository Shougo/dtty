package paint

import (
	"image"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
)

// FRect is a rectangle in bitmap pixels. It can have fractions when an
// image is clipped while it is scaled.
type FRect struct{ X, Y, W, H float32 }

// clipImage clips im to the grid, which is gridW x gridH pixels from
// (0, 0). It returns the part of the bitmap that stays visible and where
// it goes, or false when nothing of the image is visible.
func clipImage(im *screen.Image, gridW, gridH int) (FRect, image.Rectangle, bool) {
	if im.Bitmap == nil || im.W <= 0 || im.H <= 0 || im.SrcW <= 0 || im.SrcH <= 0 {
		return FRect{}, image.Rectangle{}, false
	}
	full := image.Rect(im.X, im.Y, im.X+im.W, im.Y+im.H)
	dst := full.Intersect(image.Rect(0, 0, gridW, gridH))
	if dst.Empty() {
		return FRect{}, image.Rectangle{}, false
	}
	sx := float32(im.SrcW) / float32(im.W)
	sy := float32(im.SrcH) / float32(im.H)
	src := FRect{
		X: float32(im.SrcX) + float32(dst.Min.X-full.Min.X)*sx,
		Y: float32(im.SrcY) + float32(dst.Min.Y-full.Min.Y)*sy,
		W: float32(dst.Dx()) * sx,
		H: float32(dst.Dy()) * sy,
	}
	return src, dst, true
}

// Images draws the images of one layer, in order, clipped to the grid.
func Images(p Painter, s *screen.Screen, f *font.Set, layer screen.ImageLayer) {
	gw, gh := s.Width*f.CellW, s.Height*f.CellH
	for i := range s.Images {
		im := &s.Images[i]
		if im.Layer != layer {
			continue
		}
		if src, dst, ok := clipImage(im, gw, gh); ok {
			p.DrawImage(im.Bitmap, src, dst)
		}
	}
}

// Frame paints the whole grid, images included, in the order of
// screen.ImageLayer, on one canvas. The window draws the same layers
// with textures that it keeps between frames; Frame is for tests and
// screenshots.
func Frame(p Painter, s *screen.Screen, f *font.Set, winW, winH int) {
	p.FillRect(0, 0, winW, winH, s.DefaultBG)
	Images(p, s, f, screen.ImageBelowBackground)
	for r := 0; r < s.Height; r++ {
		RowBackground(p, s, f, r, true)
	}
	Padding(p, s, f, winW, winH)
	Images(p, s, f, screen.ImageBelowText)
	for r := 0; r < s.Height; r++ {
		RowText(p, s, f, r)
	}
	Images(p, s, f, screen.ImageAboveText)
}
