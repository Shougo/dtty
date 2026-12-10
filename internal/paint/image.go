package paint

import (
	"image"
	"image/color"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
)

// ImagePainter paints into an RGBA image. It is used by tests and can
// produce screenshots without a display.
type ImagePainter struct {
	Img *image.RGBA
}

// NewImagePainter returns a painter for a w x h image.
func NewImagePainter(w, h int) *ImagePainter {
	return &ImagePainter{Img: image.NewRGBA(image.Rect(0, 0, w, h))}
}

func rgba(c screen.Color) color.RGBA {
	r, g, b := c.RGB()
	return color.RGBA{r, g, b, 0xff}
}

// FillRect implements Painter.
func (p *ImagePainter) FillRect(x, y, w, h int, c screen.Color) {
	col := rgba(c)
	r := image.Rect(x, y, x+w, y+h).Intersect(p.Img.Bounds())
	for yy := r.Min.Y; yy < r.Max.Y; yy++ {
		for xx := r.Min.X; xx < r.Max.X; xx++ {
			p.Img.SetRGBA(xx, yy, col)
		}
	}
}

// DrawGlyph implements Painter.
func (p *ImagePainter) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	fr, fg, fb := c.RGB()
	b := p.Img.Bounds()
	for gy := 0; gy < g.H; gy++ {
		for gx := 0; gx < g.W; gx++ {
			px, py := x+gx, y+gy
			if px < b.Min.X || py < b.Min.Y || px >= b.Max.X || py >= b.Max.Y {
				continue
			}
			a := uint32(g.Pix[gy*g.Stride+gx])
			sr, sg, sb := fr, fg, fb
			if g.RGBA != nil {
				// A color glyph (emoji) keeps its own colors.
				o := (gy*g.W + gx) * 4
				sr, sg, sb, a = g.RGBA[o], g.RGBA[o+1], g.RGBA[o+2], uint32(g.RGBA[o+3])
			}
			if a == 0 {
				continue
			}
			d := p.Img.RGBAAt(px, py)
			mix := func(s, d uint8) uint8 { return uint8((uint32(s)*a + uint32(d)*(255-a)) / 255) }
			p.Img.SetRGBA(px, py, color.RGBA{mix(sr, d.R), mix(sg, d.G), mix(sb, d.B), 0xff})
		}
	}
}

// DrawImage implements Painter, with nearest-neighbor scaling.
func (p *ImagePainter) DrawImage(b *screen.Bitmap, src FRect, dst image.Rectangle) {
	if dst.Empty() || b == nil {
		return
	}
	sx, sy := src.W/float32(dst.Dx()), src.H/float32(dst.Dy())
	r := dst.Intersect(p.Img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		by := min(b.H-1, max(0, int(src.Y+(float32(y-dst.Min.Y)+0.5)*sy)))
		for x := r.Min.X; x < r.Max.X; x++ {
			bx := min(b.W-1, max(0, int(src.X+(float32(x-dst.Min.X)+0.5)*sx)))
			o := (by*b.W + bx) * 4
			a := uint32(b.Pix[o+3])
			if a == 0 {
				continue
			}
			d := p.Img.RGBAAt(x, y)
			mix := func(s, d uint8) uint8 { return uint8((uint32(s)*a + uint32(d)*(255-a)) / 255) }
			p.Img.SetRGBA(x, y, color.RGBA{mix(b.Pix[o], d.R), mix(b.Pix[o+1], d.G), mix(b.Pix[o+2], d.B), 0xff})
		}
	}
}
