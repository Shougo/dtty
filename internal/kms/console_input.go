package kms

import (
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/xkb"
)

// The console's input: which head gets a key, a button or a motion, the
// keyboard focus, and the pointer moving over the displays.

// focusKey reports whether k moves the keyboard focus to the next
// display (1) or the previous one (-1): Ctrl+Shift+Right and
// Ctrl+Shift+Left with Displays "each" (decision 14).
func (c *Console) focusKey(k xkb.Key) int {
	if !c.opt.each() || k.Mods&(vt.ModCtrl|vt.ModShift|vt.ModAlt|vt.ModSuper) != vt.ModCtrl|vt.ModShift {
		return 0
	}
	switch k.Sym {
	case xkb.SymLeft:
		return -1
	case xkb.SymRight:
		return 1
	}
	return 0
}

// input handles a key, button, motion or scroll.
func (c *Console) input(e input.Event) {
	if e.Kind != input.Key {
		c.mouseSeen = true
	}
	switch e.Kind {
	case input.Key:
		if e.Pressed {
			k := c.kbd.Press(e.Code)
			c.mods.Store(uint32(c.kbd.Mods()))
			if k.Mods&(vt.ModCtrl|vt.ModAlt) == vt.ModCtrl|vt.ModAlt {
				// For -trace: what Ctrl+Alt chords are, as VT switches
				// depend on the keymap (and on laptops, on Fn).
				c.mark(fmt.Sprintf("key %d with Ctrl+Alt: %s", e.Code, xkb.SymName(k.Sym)))
			}
			if n := xkb.SwitchVT(k.Sym); n > 0 {
				if err := c.seat.Switch(n); err != nil {
					fmt.Fprintln(os.Stderr, "dtty-kms:", err)
				} else {
					c.mark(fmt.Sprintf("switch to VT %d requested", n))
				}
				return
			}
			if d := c.focusKey(k); d != 0 {
				c.takenKey[e.Code] = true
				c.moveFocus(d)
				return
			}
			c.repeat.Press(e.Code, k.Repeats, time.Now())
			if c.focus != nil {
				c.send(c.focus, hevent{typ: hKey, key: k})
			}
			return
		}
		c.repeat.Release(e.Code)
		k := c.kbd.Release(e.Code)
		c.mods.Store(uint32(c.kbd.Mods()))
		if c.takenKey[e.Code] {
			delete(c.takenKey, e.Code)
			return
		}
		if c.focus != nil {
			c.send(c.focus, hevent{typ: hKeyUp, key: k})
		}
	case input.Motion:
		c.movePointer(c.gx+e.DX, c.gy+e.DY, e)
	case input.Absolute:
		w, h := c.layoutSize()
		c.movePointer(e.X*float64(w), e.Y*float64(h), e)
	case input.Button:
		c.button(e)
	case input.Wheel, input.Scroll:
		h := c.under
		if h == nil {
			return
		}
		dx, dy := e.DX, e.DY
		if e.Kind == input.Scroll {
			// About the pixels of pointer motion; SDL takes 10 of them
			// as one notch under Wayland, which passes on libinput's
			// values.
			dx, dy = dx/10, dy/10
		}
		x, y := c.local(h)
		// libinput's positive is down; the UI's is up, as SDL's.
		c.send(h, hevent{typ: hWheel, wheel: ui.Wheel{X: x, Y: y, DX: dx, DY: -dy, Mods: c.kbd.Mods()}})
	}
}

// button handles a mouse button. A press on a display without the
// keyboard focus moves the focus there and goes no further, nor does its
// release (decision 13). The head that takes a press gets the pointer
// until every button is released.
func (c *Console) button(e input.Event) {
	b := button(e.Code)
	if b == vt.MouseNone {
		return
	}
	if e.Pressed {
		h := c.under
		if h == nil {
			return
		}
		if c.opt.each() && h != c.focus && len(c.buttons) == 0 {
			c.setFocus(h)
			c.takenButton[b] = true
			return
		}
		c.buttons[b] = true
		if c.grab == nil {
			c.grab = h
		}
		c.send(c.grab, hevent{typ: hDown, mouse: c.mouse(e, b, c.grab)})
		return
	}
	if c.takenButton[b] {
		delete(c.takenButton, b)
		return
	}
	if !c.buttons[b] {
		return
	}
	delete(c.buttons, b)
	g := c.grab
	if len(c.buttons) == 0 {
		c.grab = nil
	}
	if g != nil {
		c.send(g, hevent{typ: hUp, mouse: c.mouse(e, b, g)})
	}
}

func button(code uint32) vt.MouseButton {
	switch code {
	case btnLeft:
		return vt.MouseLeft
	case btnMiddle:
		return vt.MouseMiddle
	case btnRight:
		return vt.MouseRight
	}
	return vt.MouseNone
}

// mouse builds the UI's mouse event at the pointer, in h's pixels.
func (c *Console) mouse(e input.Event, b vt.MouseButton, h *head) ui.Mouse {
	x, y := c.local(h)
	m := ui.Mouse{
		X: x, Y: y, Button: b, Mods: c.kbd.Mods(),
		LeftHeld: c.buttons[vt.MouseLeft],
		AnyHeld:  len(c.buttons) > 0,
		Time:     time.Duration(e.Time) * time.Microsecond,
	}
	for _, held := range []vt.MouseButton{vt.MouseLeft, vt.MouseMiddle, vt.MouseRight} {
		if c.buttons[held] {
			m.Held = held
			break
		}
	}
	return m
}

// Linux button codes (linux/input-event-codes.h).
const (
	btnLeft   = 0x110
	btnRight  = 0x111
	btnMiddle = 0x112
)

// layout returns the heads that have a display, from left to right as
// Layout orders displays: the built-in panel first, then by connector.
// The pointer moves across them; their tops are aligned.
func (c *Console) layout() []*head {
	var in, out []*head
	for _, h := range c.heads {
		if !h.lit {
			continue
		}
		if BuiltIn(h.ct.Connector.Name) {
			in = append(in, h)
		} else {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ct.Connector.ID < out[j].ct.Connector.ID })
	return append(in, out...)
}

// origin returns where h's left edge is in the layout, and whether h
// is in it.
func (c *Console) origin(h *head) (int, bool) {
	x := 0
	for _, l := range c.layout() {
		if l == h {
			return x, true
		}
		x += l.ct.Mode.W
	}
	return 0, false
}

// layoutSize is the width of the displays side by side, and the height
// of the tallest.
func (c *Console) layoutSize() (w, h int) {
	for _, l := range c.layout() {
		w += l.ct.Mode.W
		h = max(h, l.ct.Mode.H)
	}
	return w, h
}

// local returns the pointer's position in h's pixels.
func (c *Console) local(h *head) (float64, float64) {
	x0, _ := c.origin(h)
	return c.gx - float64(x0), c.gy
}

// movePointer moves the pointer to x, y in the layout: within the head
// that holds it while a button is held, else onto whichever display is
// there, and tells the head it is on (and the one it left).
func (c *Console) movePointer(x, y float64, e input.Event) {
	var to *head
	if g := c.grab; g != nil && g.lit {
		x0, _ := c.origin(g)
		x = min(max(x, float64(x0)), float64(x0+g.ct.Mode.W-1))
		to = g
	} else {
		w, _ := c.layoutSize()
		if w == 0 {
			return
		}
		x = min(max(x, 0), float64(w-1))
		x0 := 0
		for _, l := range c.layout() {
			if x < float64(x0+l.ct.Mode.W) {
				to = l
				break
			}
			x0 += l.ct.Mode.W
		}
	}
	y = min(max(y, 0), float64(to.ct.Mode.H-1))
	c.gx, c.gy = x, y
	if c.under != nil && c.under != to {
		c.send(c.under, hevent{typ: hLeave})
	}
	c.under = to
	c.send(to, hevent{typ: hMotion, mouse: c.mouse(e, vt.MouseNone, to)})
}

// clampPointer keeps the pointer on a display after displays changed.
func (c *Console) clampPointer() {
	if c.under != nil && !c.under.lit {
		c.send(c.under, hevent{typ: hLeave})
		c.under = nil
	}
	if c.grab != nil && !c.grab.lit {
		c.grab = nil
		clear(c.buttons)
	}
	l := c.layout()
	if len(l) == 0 {
		return
	}
	w, _ := c.layoutSize()
	c.gx = min(max(c.gx, 0), float64(w-1))
	x0 := 0
	for _, h := range l {
		if c.gx < float64(x0+h.ct.Mode.W) {
			c.under = h
			c.gy = min(max(c.gy, 0), float64(h.ct.Mode.H-1))
			break
		}
		x0 += h.ct.Mode.W
	}
}

// setFocus gives h the keyboard focus. The head that had it draws a
// hollow cursor from then on (decision 16).
func (c *Console) setFocus(h *head) {
	if h == c.focus {
		return
	}
	c.repeat.Stop()
	if c.focus != nil {
		c.send(c.focus, hevent{typ: hFocus, on: false})
	}
	c.focus = h
	if h != nil {
		c.mark("focus on " + h.name)
		c.send(h, hevent{typ: hFocus, on: true})
	}
}

// moveFocus gives the focus to the next display (d 1) or the previous
// one (d -1) in the layout.
func (c *Console) moveFocus(d int) {
	l := c.layout()
	if len(l) == 0 {
		return
	}
	i := -1
	for j, h := range l {
		if h == c.focus {
			i = j
		}
	}
	if i < 0 {
		c.setFocus(l[0])
		return
	}
	c.setFocus(l[(i+d+len(l))%len(l)])
}

// focusNext gives the focus to the display after gone's place in
// layout l (taken before gone left it), or to none if none is left.
func (c *Console) focusNext(gone *head, l []*head) {
	for i, h := range l {
		if h != gone {
			continue
		}
		for j := 1; j < len(l); j++ {
			if n := l[(i+j)%len(l)]; n != gone && n.lit {
				c.setFocus(n)
				return
			}
		}
	}
	c.focus = nil
	for _, h := range c.layout() {
		c.setFocus(h)
		return
	}
}
