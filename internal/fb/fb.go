// Package fb draws dtty's screen with the CPU into XRGB8888 memory: a
// shadow canvas in system memory that keeps the painted grid between
// frames, and the copy of what changed into the buffers that are shown
// (KMS dumb buffers in package kms), with the cursor and the overlays
// drawn on top. It has no dependency on DRM, so all of it can be tested
// without a display.
package fb

import (
	"image"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// Canvas is XRGB8888 pixels: 0x00RRGGBB in one uint32 per pixel, rows
// Stride pixels apart. It may be system memory or a mapped dumb buffer.
type Canvas struct {
	W, H   int
	Stride int
	Pix    []uint32
}

// NewCanvas returns a w x h canvas in system memory.
func NewCanvas(w, h int) *Canvas {
	return &Canvas{W: w, H: h, Stride: w, Pix: make([]uint32, w*h)}
}

// Bounds is the canvas's rectangle.
func (c *Canvas) Bounds() image.Rectangle { return image.Rect(0, 0, c.W, c.H) }

// At returns the color at (x, y), for tests.
func (c *Canvas) At(x, y int) screen.Color {
	return screen.Color(c.Pix[y*c.Stride+x] & 0xffffff)
}

// CopyFrom copies the rectangle r of src, which has the same size, into
// c.
func (c *Canvas) CopyFrom(src *Canvas, r image.Rectangle) {
	r = r.Intersect(c.Bounds()).Intersect(src.Bounds())
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(c.Pix[y*c.Stride+r.Min.X:y*c.Stride+r.Max.X], src.Pix[y*src.Stride+r.Min.X:y*src.Stride+r.Max.X])
	}
}

// Painter implements paint.Painter on a canvas, clipped to Clip. Colors
// are blended as paint.ImagePainter blends them, so both give the same
// pixels.
type Painter struct {
	C    *Canvas
	Clip image.Rectangle
}

// NewPainter returns a painter for the whole canvas.
func NewPainter(c *Canvas) *Painter { return &Painter{C: c, Clip: c.Bounds()} }

func (p *Painter) clip(r image.Rectangle) image.Rectangle {
	return r.Intersect(p.Clip).Intersect(p.C.Bounds())
}

// FillRect implements paint.Painter.
func (p *Painter) FillRect(x, y, w, h int, c screen.Color) {
	r := p.clip(image.Rect(x, y, x+w, y+h))
	if r.Empty() {
		return
	}
	v := uint32(c) & 0xffffff
	for yy := r.Min.Y; yy < r.Max.Y; yy++ {
		row := p.C.Pix[yy*p.C.Stride+r.Min.X : yy*p.C.Stride+r.Max.X]
		for i := range row {
			row[i] = v
		}
	}
}

// blend mixes s over d with alpha a (0..255), per channel, as
// paint.ImagePainter does.
func blend(sr, sg, sb, a, d uint32) uint32 {
	ia := 255 - a
	r := (sr*a + (d>>16&0xff)*ia) / 255
	g := (sg*a + (d>>8&0xff)*ia) / 255
	b := (sb*a + (d&0xff)*ia) / 255
	return r<<16 | g<<8 | b
}

// DrawGlyph implements paint.Painter.
func (p *Painter) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r := p.clip(image.Rect(x, y, x+g.W, y+g.H))
	if r.Empty() {
		return
	}
	fr, fg, fb := uint32(c>>16&0xff), uint32(c>>8&0xff), uint32(c&0xff)
	for py := r.Min.Y; py < r.Max.Y; py++ {
		gy := py - y
		row := p.C.Pix[py*p.C.Stride:]
		for px := r.Min.X; px < r.Max.X; px++ {
			gx := px - x
			a := uint32(g.Pix[gy*g.Stride+gx])
			sr, sg, sb := fr, fg, fb
			if g.RGBA != nil {
				// A color glyph (emoji) keeps its own colors.
				o := (gy*g.W + gx) * 4
				sr, sg, sb, a = uint32(g.RGBA[o]), uint32(g.RGBA[o+1]), uint32(g.RGBA[o+2]), uint32(g.RGBA[o+3])
			}
			if a == 0 {
				continue
			}
			row[px] = blend(sr, sg, sb, a, row[px])
		}
	}
}

// DrawImage implements paint.Painter, with nearest-neighbor scaling.
func (p *Painter) DrawImage(b *screen.Bitmap, src paint.FRect, dst image.Rectangle) {
	if dst.Empty() || b == nil {
		return
	}
	sx, sy := src.W/float32(dst.Dx()), src.H/float32(dst.Dy())
	r := p.clip(dst)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		by := min(b.H-1, max(0, int(src.Y+(float32(y-dst.Min.Y)+0.5)*sy)))
		row := p.C.Pix[y*p.C.Stride:]
		for x := r.Min.X; x < r.Max.X; x++ {
			bx := min(b.W-1, max(0, int(src.X+(float32(x-dst.Min.X)+0.5)*sx)))
			o := (by*b.W + bx) * 4
			a := uint32(b.Pix[o+3])
			if a == 0 {
				continue
			}
			row[x] = blend(uint32(b.Pix[o]), uint32(b.Pix[o+1]), uint32(b.Pix[o+2]), a, row[x])
		}
	}
}

// recorder is a paint.Painter that passes drawing on to p and records
// the area it touched.
type recorder struct {
	p    *Painter
	area []image.Rectangle
}

func (r *recorder) add(rect image.Rectangle) {
	if rect = r.p.clip(rect); !rect.Empty() {
		r.area = append(r.area, rect)
	}
}

func (r *recorder) FillRect(x, y, w, h int, c screen.Color) {
	r.add(image.Rect(x, y, x+w, y+h))
	r.p.FillRect(x, y, w, h, c)
}

func (r *recorder) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r.add(image.Rect(x, y, x+g.W, y+g.H))
	r.p.DrawGlyph(g, x, y, c)
}

func (r *recorder) DrawImage(b *screen.Bitmap, src paint.FRect, dst image.Rectangle) {
	r.add(dst)
	r.p.DrawImage(b, src, dst)
}
