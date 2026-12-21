package kms

import (
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/xkb"
)

// A head is a terminal on one display: its own program, terminal, grid,
// fonts and buffers (docs/vt-design.md, 7). It is the ui.Platform of
// its UI, whose loop runs in a goroutine of its own; the console thread
// owns the seat and the input devices, and sends each head its events.
type head struct {
	c  *Console
	id int
	// opt are the options of the head's UI.
	opt ui.Options
	// ev carries the console's events; wake the session's.
	ev     chan hevent
	wake   chan struct{}
	exited chan struct{}

	// The console thread's view: the target the head shows frames on,
	// whether it has a display (lit), and the connector it shows or
	// waits for.
	ct   Target
	lit  bool
	name string

	// Set before the goroutine starts; then owned by it.
	initFocus bool
	err       error

	// Owned by the head's goroutine.
	u       *ui.UI
	target  Target
	saved   CRTCState
	out     Output // nil while the display is gone
	dpi     float64
	enabled bool
	quit    bool
	queue   []hevent

	// modeset is set when the next frame must be shown with a mode set
	// (the first one, after getting the VT back, after a move) rather
	// than a page flip. flipping is set while a flip is in flight;
	// flipWanted when a frame waits for it to end.
	modeset    bool
	flipping   bool
	flipWanted bool

	// The pointer, when it is on this head (pointerOn): where, its
	// shape, whether the UI hides it (typing).
	px, py         float64
	pointerOn      bool
	pointer        ui.Pointer
	pointerHidden  bool
	pointerChanged bool
}

// hevType is what an event of a head is.
type hevType int

const (
	hWake  hevType = iota // the session has output
	hKey                  // a key pressed or repeated
	hKeyUp                // a key released
	hMotion
	hDown
	hUp
	hWheel
	hLeave // the pointer left for another display
	hFlip  // the page flip in flight ended
	hSeat  // the VT came back (on) or went away
	hMove  // show frames on target
	hDark  // the display is gone
	hFocus // the keyboard focus came (on) or went
	hQuit
)

// hevent is an event the console sends a head.
type hevent struct {
	typ    hevType
	key    xkb.Key
	repeat bool
	mouse  ui.Mouse
	wheel  ui.Wheel
	on     bool
	target Target
	// ack is closed once the event is handled (hSeat off).
	ack chan struct{}
}

func newHead(c *Console, t Target) *head {
	return &head{
		c: c, opt: c.opt.Options,
		ev:     make(chan hevent, 256),
		wake:   make(chan struct{}, 1),
		exited: make(chan struct{}),
		ct:     t, lit: true, name: t.Connector.Name,
		target: t, dpi: c.opt.dpiFor(t), enabled: c.enabled, modeset: true,
	}
}

// wakeNow is the session's Wake: it ends a Wait.
func (h *head) wakeNow() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// run runs the head's UI until its program exits (or it detaches, or
// dtty-kms quits), then gives the display back and tells the console.
func (h *head) run() {
	defer func() {
		if h.out != nil {
			if h.enabled && h.c.dev != nil {
				h.c.dev.RestoreCRTC(h.saved, h.target.Connector.ID)
			}
			h.out.Close()
			h.out = nil
		}
		close(h.exited)
		h.c.headEnded(h)
	}()
	u, err := ui.New(h.opt, ui.Hooks{Wake: h.wakeNow, Env: os.Environ()})
	if err != nil {
		h.err = err
		return
	}
	defer u.Close()
	h.u = u
	u.Attach(h)
	t := h.target
	u.Mark(fmt.Sprintf("display %s %v (%d mm wide)", t.Connector.Name, t.Mode, t.Connector.MMWidth))
	f, err := font.NewSet(h.opt.Font, h.opt.FontWide, h.dpi, h.opt.Linespace)
	if err != nil {
		h.err = err
		return
	}
	u.SetFonts(f)
	u.Mark(fmt.Sprintf("fonts loaded at %.0f dpi (%s)", h.dpi, f.Describe()))
	u.Resize(t.Mode.W, t.Mode.H)
	h.px, h.py = float64(t.Mode.W/2), float64(t.Mode.H/2)
	if !h.initFocus {
		u.Focus(false)
	}
	u.TerminalChanged()
	u.Present()
	h.err = u.Run()
}

// Wait implements ui.Platform.
func (h *head) Wait(ms int) (ui.Event, bool) {
	if len(h.queue) > 0 {
		return h.Poll()
	}
	var timeout <-chan time.Time
	if ms >= 0 {
		t := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer t.Stop()
		timeout = t.C
	}
	select {
	case e := <-h.ev:
		return e, true
	case <-h.wake:
		return hevent{typ: hWake}, true
	case <-timeout:
		return nil, false
	}
}

// Poll implements ui.Platform.
func (h *head) Poll() (ui.Event, bool) {
	if len(h.queue) > 0 {
		e := h.queue[0]
		h.queue = h.queue[1:]
		return e, true
	}
	select {
	case e := <-h.ev:
		return e, true
	case <-h.wake:
		return hevent{typ: hWake}, true
	default:
		return nil, false
	}
}

// Kind implements ui.Platform.
func (h *head) Kind(ev ui.Event) ui.EventKind {
	switch ev.(hevent).typ {
	case hQuit:
		h.quit = true
	case hWake:
		if !h.quit {
			return ui.EventWake
		}
	}
	if h.quit {
		return ui.EventQuit
	}
	return ui.EventOther
}

// Handle implements ui.Platform.
func (h *head) Handle(uev ui.Event) bool {
	e := uev.(hevent)
	h.pointerChanged = false
	var present bool
	switch e.typ {
	case hKey:
		present = h.key(e.key, e.repeat)
	case hKeyUp:
		k := e.key
		if k.Known {
			h.u.KeyUp(vt.KeyEvent{Key: k.Key, Mods: k.Mods, Unshifted: k.Unshifted})
		}
		if ui.ModifierKey(k.Key) {
			present = h.u.RefreshLink()
		}
	case hMotion:
		was := h.pointerShown()
		h.pointerAt(e.mouse.X, e.mouse.Y)
		// The pointer is drawn into the frame: it moves only with one.
		present = h.u.MouseMotion(e.mouse) || h.pointerShown() || was
	case hDown:
		h.pointerAt(e.mouse.X, e.mouse.Y)
		h.u.ShowPointer()
		present = h.u.MouseDown(e.mouse)
	case hUp:
		h.pointerAt(e.mouse.X, e.mouse.Y)
		present = h.u.MouseUp(e.mouse)
	case hWheel:
		h.pointerAt(e.wheel.X, e.wheel.Y)
		h.u.ShowPointer()
		present = h.u.MouseWheel(e.wheel)
	case hLeave:
		present = h.pointerShown()
		h.pointerOn = false
	case hFlip:
		h.flipping = false
		if h.flipWanted {
			h.flipWanted = false
			present = true
		}
	case hSeat:
		h.enabled = e.on
		if e.on {
			// Another session may have set its own mode and buffers.
			h.modeset, h.flipping, h.flipWanted = true, false, false
			if h.out != nil {
				h.out.Invalidate()
				h.PaintDirty()
				present = true
			}
		}
		if e.ack != nil {
			close(e.ack)
		}
	case hMove:
		present = h.moveTo(e.target)
	case hDark:
		h.dark()
	case hFocus:
		h.u.Focus(e.on)
		present = true
	}
	return present || h.pointerChanged
}

// pointerAt puts the pointer on this head, at x, y.
func (h *head) pointerAt(x, y float64) {
	if !h.pointerOn {
		h.pointerOn = true
		h.pointerChanged = true
	}
	h.px, h.py = x, y
}

// pointerShown reports whether the pointer is drawn on this head.
func (h *head) pointerShown() bool { return h.pointerOn && !h.pointerHidden }

// key hands a key press or repeat to the UI.
func (h *head) key(k xkb.Key, repeat bool) bool {
	if k.Composing {
		return false
	}
	present := false
	if k.Known {
		special := ui.KeyOther
		switch k.Sym {
		case xkb.SymInsert:
			special = ui.KeyInsert
		case xkb.SymPageUp:
			special = ui.KeyPageUp
		case xkb.SymPageDown:
			special = ui.KeyPageDown
		case xkb.SymUp:
			special = ui.KeyUp
		case xkb.SymDown:
			special = ui.KeyDown
		}
		// The text comes with the key: nothing follows it, unlike SDL's
		// text events.
		present = h.u.KeyDown(ui.KeyPress{
			Event: vt.KeyEvent{
				Key: k.Key, Mods: k.Mods, Repeat: repeat,
				Text: k.Text, Unshifted: k.Unshifted,
			},
			Known: true, Mods: k.Mods, Unshifted: k.Unshifted, Special: special,
		})
	} else if k.Text != "" {
		// A key dtty has no name for that types text: sent as text.
		present = h.u.Commit(k.Text)
	}
	if !repeat && ui.ModifierKey(k.Key) && h.u.RefreshLink() {
		present = true
	}
	return present
}

// moveTo shows the frames on another display, or in another mode: new
// buffers, a mode set, the grid fitted to the new size, and the fonts
// loaded again if the pixel density changed.
func (h *head) moveTo(t Target) bool {
	out, err := h.c.newOutput(t.Mode.W, t.Mode.H)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		return false
	}
	if h.out != nil {
		h.out.Close()
	}
	h.out, h.target = out, t
	if h.c.dev != nil {
		h.saved, _ = h.c.dev.GetCRTC(t.CRTC)
	}
	h.modeset, h.flipping, h.flipWanted = true, false, false
	h.u.Mark(fmt.Sprintf("display %s %v (%d mm wide)", t.Connector.Name, t.Mode, t.Connector.MMWidth))
	if dpi := h.c.opt.dpiFor(t); dpi != h.dpi {
		f, err := font.NewSet(h.opt.Font, h.opt.FontWide, dpi, h.opt.Linespace)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		} else {
			h.dpi = dpi
			h.u.SetFonts(f)
		}
	}
	h.px = min(h.px, float64(t.Mode.W-1))
	h.py = min(h.py, float64(t.Mode.H-1))
	h.u.Resize(t.Mode.W, t.Mode.H)
	h.u.TerminalChanged()
	h.PaintDirty()
	return true
}

// dark drops the buffers of a display that is gone. The program goes
// on unseen until the display comes back (decision 17).
func (h *head) dark() {
	if h.out != nil {
		h.out.Close()
		h.out = nil
	}
	h.u.Mark("display " + h.target.Connector.Name + " gone; waiting for it")
	h.flipping, h.flipWanted, h.modeset = false, false, true
	h.pointerOn = false
}

// PaintDirty implements ui.Platform.
func (h *head) PaintDirty() {
	if h.out == nil {
		return
	}
	if st := h.u.Stats(); st != nil {
		defer st.Paint.Since(time.Now())
	}
	h.out.Paint(h.u.Screen(), h.u.Fonts())
}

// Present implements ui.Platform: the frame goes out with a mode set or
// a page flip. While a flip is in flight, the frame waits for it to end
// (Handle of the flip event asks for it again).
func (h *head) Present() {
	if !h.enabled || h.out == nil {
		return
	}
	if h.flipping {
		h.flipWanted = true
		return
	}
	if st := h.u.Stats(); st != nil {
		defer st.Present.Since(time.Now())
	}
	fb, err := h.out.Present(h.overlay)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
	}
	t := h.target
	if h.modeset {
		if err := h.c.disp.SetCRTC(t.CRTC, fb, t.Connector.ID, t.Mode); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
			return
		}
		h.modeset = false
		return
	}
	if err := h.c.disp.PageFlip(t.CRTC, fb); err != nil {
		// Show it with a mode set instead, next time.
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		h.modeset = true
		return
	}
	h.flipping = true
}

// overlay draws what the shadow canvas does not hold: the cursor (hollow
// on a head without the keyboard focus), the toast and the pointer.
func (h *head) overlay(p paint.Painter) {
	s, f := h.u.Screen(), h.u.Fonts()
	w, ht := h.u.PixelSize()
	if h.u.CursorShown() {
		paint.Cursor(p, s, f, h.u.Focused())
	}
	if t := h.u.Toast(); t != "" {
		paint.Toast(p, s, f, t, w, ht)
	}
	if h.pointerShown() {
		drawPointer(p, h.pointer, int(h.px), int(h.py), pointerScale(h.dpi))
	}
}

// SetTitle implements ui.Platform: a VT shows no title.
func (h *head) SetTitle(string) {}

// Attention implements ui.Platform: a VT has nothing to flash.
func (h *head) Attention() {}

// Notify implements ui.Platform: a VT has no notification server.
func (h *head) Notify(title, body string) {}

// ClipboardText implements ui.Platform, from dtty's own register, which
// every head shares.
func (h *head) ClipboardText(bool) (string, bool) { return h.c.clipboardText() }

// SetClipboard implements ui.Platform: the clipboard and the primary
// selection are one register, lost when dtty exits.
func (h *head) SetClipboard(text string, _ bool) bool {
	h.c.setClipboard(text)
	return true
}

// SetPointer implements ui.Platform.
func (h *head) SetPointer(p ui.Pointer) {
	if p != h.pointer {
		h.pointer = p
		h.pointerChanged = h.pointerShown()
	}
}

// ShowPointer implements ui.Platform.
func (h *head) ShowPointer(show bool) {
	if show == h.pointerHidden {
		h.pointerHidden = !show
		h.pointerChanged = h.pointerOn
	}
}

// Mods implements ui.Platform: the modifiers held on the keyboard, which
// the console thread keeps.
func (h *head) Mods() vt.Mods { return vt.Mods(h.c.mods.Load()) }
