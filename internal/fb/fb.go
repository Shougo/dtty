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

// row returns the pixels x0 to x1 (exclusive) of row y.
func (c *Canvas) row(y, x0, x1 int) []uint32 {
	return c.Pix[y*c.Stride+x0 : y*c.Stride+x1]
}

// CopyFrom copies the rectangle r of src, which has the same size, into
// c.
func (c *Canvas) CopyFrom(src *Canvas, r image.Rectangle) {
	r = r.Intersect(c.Bounds()).Intersect(src.Bounds())
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(c.row(y, r.Min.X, r.Max.X), src.row(y, r.Min.X, r.Max.X))
	}
}

// Painter implements paint.Painter on a canvas, clipped to Clip. Colors
// are blended as paint.ImagePainter blends them, so both give the same
// pixels.
type Painter struct {
	C    *Canvas
	Clip image.Rectangle

	// line is scratch for FillRect. The first row of the rectangle
	// cannot serve: reading a mapped dumb buffer is very slow.
	line []uint32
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
	if r.Dx() < wideFill {
		for yy := r.Min.Y; yy < r.Max.Y; yy++ {
			row := p.C.row(yy, r.Min.X, r.Max.X)
			for i := range row {
				row[i] = v
			}
		}
		return
	}
	if len(p.line) < r.Dx() {
		p.line = make([]uint32, p.C.W)
	}
	line := p.line[:r.Dx()]
	for i := range line {
		line[i] = v
	}
	for yy := r.Min.Y; yy < r.Max.Y; yy++ {
		copy(p.C.row(yy, r.Min.X, r.Max.X), line)
	}
}

// wideFill is how wide a rectangle must be, in pixels, to be filled by
// copying a line of the color, which is faster than writing each pixel.
const wideFill = 64

// spread puts the channels of an XRGB8888 pixel 16 bits apart, so that
// one multiplication scales all three.
func spread(c uint32) uint64 {
	return uint64(c&0xff0000)<<16 | uint64(c&0xff00)<<8 | uint64(c&0xff)
}

// blend mixes the spread color s over the pixel d with alpha a (0..255):
// (s*a + d*(255-a)) / 255 for each channel, rounded down, as
// paint.ImagePainter does.
func blend(s uint64, a, d uint32) uint32 {
	const ones, low = 0x0001_0001_0001, 0x00ff_00ff_00ff
	// Each channel is at most 255*255 and stays in its 16 bits. For such
	// x, x/255 is (x + 1 + x/256) / 256.
	x := s*uint64(a) + spread(d)*uint64(255-a)
	x = (x + ones + x>>8&low) >> 8 & low
	return uint32(x>>16&0xff0000 | x>>8&0xff00 | x&0xff)
}

// DrawGlyph implements paint.Painter.
func (p *Painter) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r := p.clip(image.Rect(x, y, x+g.W, y+g.H))
	if r.Empty() {
		return
	}
	if g.RGBA != nil {
		p.drawColorGlyph(g, x, y, r)
		return
	}
	v := uint32(c) & 0xffffff
	s := spread(v)
	for py := r.Min.Y; py < r.Max.Y; py++ {
		row := p.C.row(py, r.Min.X, r.Max.X)
		o := (py-y)*g.Stride + r.Min.X - x
		cover := g.Pix[o : o+len(row)]
		for i, a := range cover {
			switch a {
			case 0:
			case 255:
				row[i] = v
			default:
				row[i] = blend(s, uint32(a), row[i])
			}
		}
	}
}

// drawColorGlyph draws the part r of a color glyph (emoji) at (x, y),
// which keeps its own colors.
func (p *Painter) drawColorGlyph(g *font.Glyph, x, y int, r image.Rectangle) {
	for py := r.Min.Y; py < r.Max.Y; py++ {
		row := p.C.row(py, r.Min.X, r.Max.X)
		o := ((py-y)*g.W + r.Min.X - x) * 4
		drawRGBA(row, g.RGBA[o:o+4*len(row)])
	}
}

// drawRGBA blends straight-alpha pixels over row.
func drawRGBA(row []uint32, pix []byte) {
	for i := range row {
		if q := pix[4*i : 4*i+4 : 4*i+4]; q[3] != 0 {
			row[i] = blendRGBA(q, row[i])
		}
	}
}

// blendRGBA blends a straight-alpha pixel over d.
func blendRGBA(q []byte, d uint32) uint32 {
	return blend(uint64(q[0])<<32|uint64(q[1])<<16|uint64(q[2]), uint32(q[3]), d)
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
			if q := b.Pix[o : o+4 : o+4]; q[3] != 0 {
				row[x] = blendRGBA(q, row[x])
			}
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
