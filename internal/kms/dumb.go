package kms

import (
	"image"

	"github.com/Shougo/dtty/internal/fb"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// Output turns what dtty draws into framebuffers that KMS can scan out.
// The front end (seat, mode set, page flips, input) does not depend on
// how: dumb buffers drawn by the CPU now, GBM buffers drawn with GL
// later (docs/vt-design.md, 3.3.1).
type Output interface {
	// Paint paints the rows of s that changed.
	Paint(s *screen.Screen, f *font.Set)
	// Present puts the next frame together, with the overlays drawn by
	// overlay on top, and returns its framebuffer. The front end shows
	// it (a mode set or a page flip) before the next Present.
	Present(overlay func(paint.Painter)) (fb uint32, err error)
	// Invalidate makes the next Paint and Present draw everything, as
	// when the font changed or dtty got its VT back.
	Invalidate()
	Close()
}

// dumbOutput draws with the CPU into a shadow canvas in system memory
// and copies what changed into two dumb buffers, shown in turn.
type dumbOutput struct {
	dev    *Device
	bufs   []*Dumb
	shadow *fb.Shadow
	comp   *fb.Composer
	damage []image.Rectangle
}

// NewDumbOutput creates the dumb buffers for a w x h mode.
func NewDumbOutput(dev *Device, w, h int) (Output, error) {
	o := &dumbOutput{dev: dev, shadow: fb.NewShadow(w, h)}
	var canvases []*fb.Canvas
	for range 2 {
		b, err := dev.CreateDumb(w, h)
		if err != nil {
			o.Close()
			return nil, err
		}
		o.bufs = append(o.bufs, b)
		canvases = append(canvases, &fb.Canvas{W: b.W, H: b.H, Stride: b.Stride, Pix: b.Pix})
	}
	o.comp = fb.NewComposer(o.shadow.C, canvases)
	return o, nil
}

func (o *dumbOutput) Paint(s *screen.Screen, f *font.Set) {
	o.damage = append(o.damage, o.shadow.Paint(s, f)...)
}

func (o *dumbOutput) Present(overlay func(paint.Painter)) (uint32, error) {
	i, changed := o.comp.Frame(o.damage, overlay)
	o.damage = o.damage[:0]
	b := o.bufs[i]
	if err := o.dev.DirtyFB(b.FB, changed); err != nil {
		return 0, err
	}
	return b.FB, nil
}

func (o *dumbOutput) Invalidate() {
	o.shadow.Invalidate()
	o.comp.Invalidate()
}

func (o *dumbOutput) Close() {
	for _, b := range o.bufs {
		o.dev.DestroyDumb(b)
	}
	o.bufs = nil
}
