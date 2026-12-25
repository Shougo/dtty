package kms

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// The console's displays: opening the DRM device, which displays to
// start on, and following displays that are plugged in or out.

// openDisplay opens the first DRM device with a connected display (or
// the connector named by Options.Output), and returns the targets to
// start heads on.
func (c *Console) openDisplay() ([]Target, error) {
	cards, _ := filepath.Glob("/dev/dri/card*")
	sort.Strings(cards)
	var errs []error
	for _, path := range cards {
		fd, id, err := c.seat.OpenDevice(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ts, err := c.useDevice(fd)
		if err == nil {
			c.devFd, c.devID = fd, id
			return ts, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", path, err))
		c.seat.CloseDevice(fd, id)
	}
	if len(errs) == 0 {
		return nil, errors.New("kms: no DRM device in /dev/dri")
	}
	return nil, errors.Join(errs...)
}

func (c *Console) useDevice(fd int) ([]Target, error) {
	dev, err := NewDevice(fd)
	if err != nil {
		return nil, err
	}
	res, err := dev.Resources()
	if err != nil {
		return nil, err
	}
	ts, err := c.targets(res)
	if err != nil {
		return nil, err
	}
	c.dev, c.disp = dev, dev
	c.newOutput = func(w, h int) (Output, error) { return NewDumbOutput(dev, w, h) }
	return ts, nil
}

// targets picks the displays to start with: Options.Output (or the
// first connected display), or with Displays "each" every connected one,
// Options.Output first.
func (c *Console) targets(res *Resources) ([]Target, error) {
	if !c.opt.each() {
		t, err := Choose(res, c.opt.Output)
		if err != nil {
			return nil, err
		}
		return []Target{t}, nil
	}
	ts := ChooseAll(res)
	if len(ts) == 0 {
		return nil, errors.New("kms: no connected display")
	}
	for i, t := range ts {
		if t.Connector.Name == c.opt.Output {
			ts[0], ts[i] = ts[i], ts[0]
		}
	}
	return ts, nil
}

// displaysChanged looks at the displays after one was plugged in or out.
func (c *Console) displaysChanged() {
	res, err := c.dev.Resources()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		return
	}
	c.reconcile(res)
}

// reconcile follows the displays in res. With one display, the head
// moves when its display goes (decided 2026-12-18). With "each"
// (decision 17): a head whose display is gone goes on unseen and comes
// back on a display of the same connector; a display with no head
// waiting for it gets a new one.
func (c *Console) reconcile(res *Resources) {
	if !c.opt.each() {
		if len(c.heads) == 0 {
			return
		}
		h := c.heads[0]
		t, moved, err := Rechoose(res, h.ct, c.opt.Output)
		if err != nil {
			// Nothing connected: keep everything for when one comes. It
			// needs a mode set, also when it is the same one.
			c.lost = true
			c.mark("displays changed: " + err.Error())
			return
		}
		h.ct = t
		if moved || c.lost {
			c.lost = false
			h.name = t.Connector.Name
			c.send(h, hevent{typ: hMove, target: t})
		}
		c.clampPointer()
		return
	}

	before := c.layout()
	conns := map[uint32]Connector{}
	for _, cn := range Layout(res) {
		conns[cn.ID] = cn
	}
	taken := map[uint32]bool{}
	var remode []*head
	for _, h := range c.heads {
		if !h.lit {
			continue
		}
		cn, ok := conns[h.ct.Connector.ID]
		if !ok {
			h.lit = false
			c.send(h, hevent{typ: hDark})
			continue
		}
		if hasMode(cn, h.ct.Mode) {
			h.ct.Connector = cn
			taken[h.ct.CRTC] = true
			continue
		}
		remode = append(remode, h)
	}
	for _, h := range remode {
		cn := conns[h.ct.Connector.ID]
		t, err := chooseOn(res, &cn, taken)
		if err != nil {
			h.lit = false
			c.send(h, hevent{typ: hDark})
			continue
		}
		taken[t.CRTC] = true
		h.ct = t
		c.send(h, hevent{typ: hMove, target: t})
	}
	for _, cn := range Layout(res) {
		if c.showing(cn.ID) {
			continue
		}
		t, err := chooseOn(res, &cn, taken)
		if err != nil {
			c.mark("display " + cn.Name + ": " + err.Error())
			continue
		}
		taken[t.CRTC] = true
		if h := c.waiting(cn.Name); h != nil {
			h.ct, h.lit = t, true
			c.send(h, hevent{typ: hMove, target: t})
			if c.focus == nil {
				c.setFocus(h)
			}
			continue
		}
		c.addHead(t, false, false)
		if c.focus == nil {
			c.setFocus(c.heads[len(c.heads)-1])
		}
	}
	if c.focus != nil && !c.focus.lit {
		c.focusNext(c.focus, before)
	}
	c.clampPointer()
}

// hasMode reports whether cn still offers mode m.
func hasMode(cn Connector, m Mode) bool {
	for _, cm := range cn.Modes {
		if cm.W == m.W && cm.H == m.H && cm.Refresh == m.Refresh {
			return true
		}
	}
	return false
}

// showing reports whether a head shows frames on connector id.
func (c *Console) showing(id uint32) bool {
	for _, h := range c.heads {
		if h.lit && h.ct.Connector.ID == id {
			return true
		}
	}
	return false
}

// waiting returns the head waiting for the display on connector name.
func (c *Console) waiting(name string) *head {
	for _, h := range c.heads {
		if !h.lit && h.name == name {
			return h
		}
	}
	return nil
}
