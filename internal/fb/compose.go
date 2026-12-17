package fb

import (
	"image"

	"github.com/Shougo/dtty/internal/paint"
)

// Composer puts frames together in a ring of buffers that are shown in
// turn (page flipping): each frame copies from the shadow what changed
// since the buffer was last used, then draws the overlays (the cursor,
// the toast, the mouse pointer), which the shadow does not hold.
//
// A buffer is used every len(bufs) frames, so it lacks the changes of
// the frames in between: their damage is kept for it. The overlays drawn
// on it last time are damage too, since they must go before new ones
// are drawn.
type Composer struct {
	shadow *Canvas
	bufs   []*Canvas
	// owed is, per buffer, the area to copy from the shadow before its
	// next frame.
	owed [][]image.Rectangle
	next int
}

// NewComposer returns a composer for buffers of the shadow's size. Each
// buffer is copied whole on its first frame.
func NewComposer(shadow *Canvas, bufs []*Canvas) *Composer {
	c := &Composer{shadow: shadow, bufs: bufs, owed: make([][]image.Rectangle, len(bufs))}
	c.Invalidate()
	return c
}

// Invalidate makes the next frame of every buffer a whole copy (after
// the buffers were lost, or the shadow repainted completely).
func (c *Composer) Invalidate() {
	for i := range c.owed {
		c.owed[i] = append(c.owed[i][:0], c.shadow.Bounds())
	}
}

// Frame puts the next frame together in the next buffer of the ring and
// returns its index and the area of the buffer that changed. damage is
// what changed in the shadow since the last frame; overlay draws the
// overlays.
func (c *Composer) Frame(damage []image.Rectangle, overlay func(p paint.Painter)) (int, []image.Rectangle) {
	for i := range c.owed {
		c.owed[i] = append(c.owed[i], damage...)
	}
	b := c.next
	c.next = (c.next + 1) % len(c.bufs)
	buf := c.bufs[b]
	changed := merge(c.owed[b])
	for _, r := range changed {
		buf.CopyFrom(c.shadow, r)
	}
	c.owed[b] = c.owed[b][:0]
	if overlay != nil {
		rec := &recorder{p: NewPainter(buf)}
		overlay(rec)
		// Gone from the next frame of this buffer: copied over again.
		c.owed[b] = append(c.owed[b], rec.area...)
		changed = append(changed, rec.area...)
	}
	return b, changed
}

// merge reduces rectangles that are mostly rows of the full width to
// fewer, by joining those that touch or overlap vertically and span the
// same columns, and drops rectangles inside others. The result covers
// the same area.
func merge(rs []image.Rectangle) []image.Rectangle {
	out := make([]image.Rectangle, 0, len(rs))
	for _, r := range rs {
		if r.Empty() {
			continue
		}
		joined := false
		for i, o := range out {
			switch {
			case r.In(o):
				joined = true
			case o.In(r):
				out[i], joined = r, true
			case r.Min.X == o.Min.X && r.Max.X == o.Max.X && r.Min.Y <= o.Max.Y && o.Min.Y <= r.Max.Y:
				out[i], joined = o.Union(r), true
			}
			if joined {
				break
			}
		}
		if !joined {
			out = append(out, r)
		}
	}
	return out
}
