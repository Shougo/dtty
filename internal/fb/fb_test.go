package fb

import (
	"image"
	"testing"

	"go.ymotongpoo.com/pbt"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// diff returns the first pixel where c and the RGBA image differ.
func diff(c *Canvas, img *image.RGBA) (x, y int, ok bool) {
	for y := 0; y < c.H; y++ {
		for x := 0; x < c.W; x++ {
			p := img.RGBAAt(x, y)
			want := screen.Color(p.R)<<16 | screen.Color(p.G)<<8 | screen.Color(p.B)
			if c.At(x, y) != want {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

// canvasDiff returns the first pixel where a and b differ.
func canvasDiff(a, b *Canvas) (x, y int, ok bool) {
	for y := 0; y < a.H; y++ {
		for x := 0; x < a.W; x++ {
			if a.At(x, y) != b.At(x, y) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

func colorGen() pbt.Gen[screen.Color] {
	return pbt.Map(pbt.IntRange(0, 0xffffff), func(v int) screen.Color { return screen.Color(v) })
}

// glyphGen draws a coverage glyph, or a color one (emoji).
func glyphGen(t *pbt.T) *font.Glyph {
	w := pbt.IntRange(0, 12).Draw(t, "glyph w")
	h := pbt.IntRange(0, 12).Draw(t, "glyph h")
	g := &font.Glyph{W: w, H: h, Stride: w, Pix: make([]byte, w*h)}
	for i := range g.Pix {
		g.Pix[i] = byte(pbt.IntRange(0, 255).Draw(t, "alpha"))
	}
	if pbt.IntRange(0, 3).Draw(t, "color glyph") == 0 {
		g.RGBA = make([]byte, w*h*4)
		for i := range g.RGBA {
			g.RGBA[i] = byte(pbt.IntRange(0, 255).Draw(t, "rgba"))
		}
	}
	return g
}

func bitmapGen(t *pbt.T) *screen.Bitmap {
	w := pbt.IntRange(1, 6).Draw(t, "bitmap w")
	h := pbt.IntRange(1, 6).Draw(t, "bitmap h")
	b := &screen.Bitmap{W: w, H: h, Pix: make([]byte, w*h*4)}
	for i := range b.Pix {
		b.Pix[i] = byte(pbt.IntRange(0, 255).Draw(t, "pixel"))
	}
	return b
}

// TestPainterMatchesImagePainter draws the same random rectangles,
// glyphs and images with Painter and paint.ImagePainter, partly outside
// the canvas, and expects the same pixels.
func TestPainterMatchesImagePainter(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		w := pbt.IntRange(1, 24).Draw(pt, "w")
		h := pbt.IntRange(1, 24).Draw(pt, "h")
		c := NewCanvas(w, h)
		p := NewPainter(c)
		ref := paint.NewImagePainter(w, h)
		ops := pbt.IntRange(0, 12).Draw(pt, "ops")
		for range ops {
			x := pbt.IntRange(-10, w+4).Draw(pt, "x")
			y := pbt.IntRange(-10, h+4).Draw(pt, "y")
			switch pbt.IntRange(0, 2).Draw(pt, "op") {
			case 0:
				rw := pbt.IntRange(-2, 30).Draw(pt, "rw")
				rh := pbt.IntRange(-2, 30).Draw(pt, "rh")
				col := colorGen().Draw(pt, "color")
				p.FillRect(x, y, rw, rh, col)
				ref.FillRect(x, y, rw, rh, col)
			case 1:
				g := glyphGen(pt)
				col := colorGen().Draw(pt, "color")
				p.DrawGlyph(g, x, y, col)
				ref.DrawGlyph(g, x, y, col)
			case 2:
				b := bitmapGen(pt)
				dst := image.Rect(x, y, x+pbt.IntRange(0, 20).Draw(pt, "dw"), y+pbt.IntRange(0, 20).Draw(pt, "dh"))
				src := paint.FRect{
					X: float32(pbt.IntRange(0, b.W-1).Draw(pt, "sx")),
					Y: float32(pbt.IntRange(0, b.H-1).Draw(pt, "sy")),
				}
				src.W = float32(b.W) - src.X
				src.H = float32(b.H) - src.Y
				p.DrawImage(b, src, dst)
				ref.DrawImage(b, src, dst)
			}
		}
		if x, y, ok := diff(c, ref.Img); ok {
			pt.Fatalf("pixel (%d, %d): %06x, ImagePainter %v", x, y, uint32(c.At(x, y)), ref.Img.RGBAAt(x, y))
		}
	})
}

func TestPainterClip(t *testing.T) {
	c := NewCanvas(8, 8)
	p := &Painter{C: c, Clip: image.Rect(2, 2, 5, 6)}
	p.FillRect(0, 0, 8, 8, 0xffffff)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			want := screen.Color(0)
			if image.Pt(x, y).In(p.Clip) {
				want = 0xffffff
			}
			if got := c.At(x, y); got != want {
				t.Fatalf("(%d, %d) = %06x, want %06x", x, y, uint32(got), uint32(want))
			}
		}
	}
}

func TestMerge(t *testing.T) {
	rs := []image.Rectangle{
		image.Rect(0, 0, 10, 2),
		image.Rect(0, 2, 10, 4),  // joins the first
		image.Rect(2, 1, 4, 3),   // inside
		image.Rect(0, 8, 10, 10), // apart
		{},                       // empty
		image.Rect(20, 0, 22, 2), // other columns
	}
	got := merge(rs)
	want := []image.Rectangle{image.Rect(0, 0, 10, 4), image.Rect(0, 8, 10, 10), image.Rect(20, 0, 22, 2)}
	if len(got) != len(want) {
		t.Fatalf("merge = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merge = %v, want %v", got, want)
		}
	}
}

// TestComposer puts random frames together: each changes random areas
// of the shadow, reported as damage, and draws random overlays. The
// buffer of every frame must equal the shadow with that frame's
// overlays, although each buffer is used only every len(bufs) frames.
func TestComposer(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		w := pbt.IntRange(1, 16).Draw(pt, "w")
		h := pbt.IntRange(1, 16).Draw(pt, "h")
		n := pbt.IntRange(1, 3).Draw(pt, "buffers")
		shadow := NewCanvas(w, h)
		bufs := make([]*Canvas, n)
		for i := range bufs {
			bufs[i] = NewCanvas(w, h)
			// Garbage, as in a new dumb buffer.
			for j := range bufs[i].Pix {
				bufs[i].Pix[j] = 0xabcdef
			}
		}
		comp := NewComposer(shadow, bufs)
		rect := func() image.Rectangle {
			x := pbt.IntRange(-2, w).Draw(pt, "x")
			y := pbt.IntRange(-2, h).Draw(pt, "y")
			return image.Rect(x, y, x+pbt.IntRange(0, w).Draw(pt, "rw"), y+pbt.IntRange(0, h).Draw(pt, "rh"))
		}
		frames := pbt.IntRange(1, 10).Draw(pt, "frames")
		for f := range frames {
			var damage []image.Rectangle
			sp := NewPainter(shadow)
			for range pbt.IntRange(0, 3).Draw(pt, "changes") {
				r := rect()
				sp.FillRect(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), colorGen().Draw(pt, "color"))
				damage = append(damage, r)
			}
			var overlays []image.Rectangle
			var colors []screen.Color
			for range pbt.IntRange(0, 2).Draw(pt, "overlays") {
				overlays = append(overlays, rect())
				colors = append(colors, colorGen().Draw(pt, "overlay color"))
			}
			draw := func(p paint.Painter) {
				for i, r := range overlays {
					p.FillRect(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), colors[i])
				}
			}
			b, _ := comp.Frame(damage, draw)
			want := NewCanvas(w, h)
			want.CopyFrom(shadow, shadow.Bounds())
			draw(NewPainter(want))
			if x, y, ok := canvasDiff(bufs[b], want); ok {
				pt.Fatalf("frame %d, buffer %d: pixel (%d, %d) %06x, want %06x", f, b, x, y, uint32(bufs[b].At(x, y)), uint32(want.At(x, y)))
			}
		}
	})
}

// TestBlend compares blend with the division it stands for: every
// channel value over every other at every alpha.
func TestBlend(t *testing.T) {
	want := func(s, a, d uint32) uint32 { return (s*a + d*(255-a)) / 255 }
	for a := range uint32(256) {
		for s := range uint32(256) {
			for d := range uint32(256) {
				// Different values in the three channels: none may leak
				// into another.
				got := blend(spread(s<<16|d<<8|(255-s)), a, d<<16|s<<8|(255-d))
				if w := want(s, a, d)<<16 | want(d, a, s)<<8 | want(255-s, a, 255-d); got != w {
					t.Fatalf("s %d, a %d, d %d: %06x, want %06x", s, a, d, got, w)
				}
			}
		}
	}
}
