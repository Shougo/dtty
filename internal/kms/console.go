package kms

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/seat"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/xkb"
)

// Options configure Run.
type Options struct {
	ui.Options
	// Output is the connector to use, as HDMI-A-1; "" for the first
	// connected one.
	Output string
	// DPI overrides the display's pixel density; 0 computes it from the
	// display's physical size.
	DPI float64
	// DisplayDPI overrides the pixel density of displays by connector
	// name, before DPI.
	DisplayDPI map[string]float64
	// Keymap names the keyboard layout.
	Keymap xkb.Names
	// RepeatDelay and RepeatInterval time key repeats; an interval of 0
	// turns them off.
	RepeatDelay, RepeatInterval time.Duration
	// Touchpad configures touchpads.
	Touchpad input.Touchpad
	// Mouse configures the other pointer devices.
	Mouse input.Mouse
}

// Console is the VT front end: the ui.Platform of a UI shown with KMS
// and driven by libinput, on a seat from libseat. Everything runs on one
// thread, as libseat and libinput expect.
type Console struct {
	opt Options
	u   *ui.UI

	seat   *seat.Seat
	dev    *Device
	disp   display // dev, but a fake in tests
	devFd  int
	devID  int
	target Target
	saved  CRTCState
	out    Output
	in     *input.Input
	hp     *hotplug // nil if udev could not be watched
	// newOutput makes the output for a mode (NewDumbOutput on dev; a
	// fake in tests).
	newOutput func(w, h int) (Output, error)
	// recheck is set when displays changed while another VT was in
	// front: they are looked at when the VT comes back.
	recheck bool
	kbd     *xkb.Keyboard
	repeat  xkb.Repeater
	wakeP   *wakePipe
	quit    atomic.Bool
	dpi     float64
	enabled bool

	// modeset is set when the next frame must be shown with a mode set
	// (the first one, and after getting the VT back) rather than a page
	// flip. flipping is set while a flip is in flight; flipWanted when
	// a frame waits for it to end.
	modeset    bool
	flipping   bool
	flipWanted bool

	// The pointer: where it is, its shape, whether a pointing device
	// was used yet (it is not drawn before), whether the UI hides it
	// (typing), and the buttons held.
	px, py         float64
	pointer        ui.Pointer
	mouseSeen      bool
	pointerHidden  bool
	pointerChanged bool
	buttons        map[vt.MouseButton]bool

	// clipboard is dtty's own register on a VT, for the clipboard and
	// the primary selection alike.
	clipboard string
	hasClip   bool

	queue []event
}

// display shows frames: a mode set for the first frame and after the VT
// comes back, page flips for the others.
type display interface {
	SetCRTC(crtc, fb, conn uint32, m Mode) error
	PageFlip(crtc, fb uint32) error
}

// evType is what an event of the console is.
type evType int

const (
	evWake evType = iota
	evSeat
	evInput
	evFlip
	evRepeat
	evHotplug
)

// event is an event of the console: from the seat, the input devices,
// the DRM device, the key repeat timer, or a wake from the session.
type event struct {
	typ  evType
	seat seat.Event
	in   input.Event
	code uint32 // evRepeat: the key
}

// Run starts the program on a pty and shows it on the VT dtty runs on,
// until the program exits or dtty is told to stop (SIGTERM, SIGINT,
// SIGHUP).
func Run(opt Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := &Console{opt: opt, devFd: -1, buttons: map[vt.MouseButton]bool{}}
	c.repeat = xkb.Repeater{Delay: opt.RepeatDelay, Interval: opt.RepeatInterval}
	var err error
	if c.wakeP, err = newWakePipe(); err != nil {
		return err
	}
	defer c.wakeP.close()

	u, err := ui.New(opt.Options, ui.Hooks{Wake: c.wakeP.wake, Env: os.Environ()})
	if err != nil {
		return err
	}
	defer u.Close()
	c.u = u
	u.Attach(c)
	go font.Warmup()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sig)
	go func() {
		for range sig {
			c.quit.Store(true)
			c.wakeP.wake()
		}
	}()

	if c.seat, err = seat.Open(); err != nil {
		return err
	}
	defer c.seat.Close()
	u.Mark("seat opened (" + c.seat.Name() + ")")
	for !c.seat.Enabled() {
		if _, err := c.seat.Dispatch(-1); err != nil {
			return err
		}
	}
	c.enabled = true

	if err := c.openDisplay(); err != nil {
		return err
	}
	defer c.closeDisplay()
	if c.hp, err = newHotplug(); err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms: displays plugged in or out will not be noticed:", err)
	} else {
		defer c.hp.close()
	}
	m := c.target.Mode
	u.Mark(fmt.Sprintf("display %s %v (%d mm wide)", c.target.Connector.Name, m, c.target.Connector.MMWidth))

	c.dpi = opt.dpiFor(c.target)
	f, err := font.NewSet(opt.Font, opt.FontWide, c.dpi, opt.Linespace)
	if err != nil {
		return err
	}
	u.SetFonts(f)
	u.Mark(fmt.Sprintf("fonts loaded at %.0f dpi (%s)", c.dpi, f.Describe()))

	if c.kbd, err = xkb.New(opt.Keymap, locale()); err != nil {
		return err
	}
	defer c.kbd.Close()
	if c.in, err = input.New(c.seat.Name(), c.seat, input.Settings{Touchpad: opt.Touchpad, Mouse: opt.Mouse}); err != nil {
		return err
	}
	defer c.in.Close()
	u.Mark("input opened")

	u.Resize(m.W, m.H)
	c.px, c.py = float64(m.W/2), float64(m.H/2)
	c.modeset = true
	u.TerminalChanged()
	u.Present()
	return u.Run()
}

// dpiFor is the pixel density fonts are loaded at on a display: its
// own setting (DisplayDPI), else DPI, else what its physical size gives.
func (o Options) dpiFor(t Target) float64 {
	if d := o.DisplayDPI[t.Connector.Name]; d > 0 {
		return d
	}
	if o.DPI > 0 {
		return o.DPI
	}
	return DPI(t.Mode.W, t.Connector.MMWidth)
}

// locale is the locale for Compose sequences, as libc reads it.
func locale() string {
	for _, v := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if s := os.Getenv(v); s != "" {
			return s
		}
	}
	return "C"
}

// openDisplay opens the first DRM device with a connected display (or
// the connector named by Options.Output), and the dumb buffers for it.
func (c *Console) openDisplay() error {
	cards, _ := filepath.Glob("/dev/dri/card*")
	sort.Strings(cards)
	var errs []error
	for _, path := range cards {
		fd, id, err := c.seat.OpenDevice(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		err = c.useDevice(fd)
		if err == nil {
			c.devFd, c.devID = fd, id
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", path, err))
		c.seat.CloseDevice(fd, id)
	}
	if len(errs) == 0 {
		return errors.New("kms: no DRM device in /dev/dri")
	}
	return errors.Join(errs...)
}

func (c *Console) useDevice(fd int) error {
	dev, err := NewDevice(fd)
	if err != nil {
		return err
	}
	res, err := dev.Resources()
	if err != nil {
		return err
	}
	t, err := Choose(res, c.opt.Output)
	if err != nil {
		return err
	}
	saved, _ := dev.GetCRTC(t.CRTC)
	newOutput := func(w, h int) (Output, error) { return NewDumbOutput(dev, w, h) }
	out, err := newOutput(t.Mode.W, t.Mode.H)
	if err != nil {
		return err
	}
	c.dev, c.disp, c.target, c.saved, c.out = dev, dev, t, saved, out
	c.newOutput = newOutput
	return nil
}

// closeDisplay shows again what the CRTC showed before dtty (the text
// console), if dtty still has the display, and frees the buffers.
func (c *Console) closeDisplay() {
	if c.enabled {
		c.dev.RestoreCRTC(c.saved, c.target.Connector.ID)
	}
	c.out.Close()
	c.seat.CloseDevice(c.devFd, c.devID)
}

// Wait implements ui.Platform.
func (c *Console) Wait(ms int) (ui.Event, bool) {
	if len(c.queue) == 0 {
		c.read(ms)
	}
	return c.Poll()
}

// Poll implements ui.Platform.
func (c *Console) Poll() (ui.Event, bool) {
	if len(c.queue) == 0 {
		c.read(0)
	}
	if len(c.queue) == 0 {
		return nil, false
	}
	ev := c.queue[0]
	c.queue = c.queue[1:]
	return ev, true
}

// read waits for the file descriptors, for at most ms milliseconds or
// until the next key repeat, and queues what they report.
func (c *Console) read(ms int) {
	if next, ok := c.repeat.Next(); ok {
		until := max(0, int(time.Until(next)/time.Millisecond)+1)
		if ms < 0 || until < ms {
			ms = until
		}
	}
	fds := []pollFd{
		{fd: int32(c.wakeP.r), events: pollIn},
		{fd: int32(c.seat.Fd()), events: pollIn},
		{fd: int32(c.in.Fd()), events: pollIn},
		{fd: int32(c.dev.Fd()), events: pollIn},
	}
	if c.hp != nil {
		fds = append(fds, pollFd{fd: int32(c.hp.Fd()), events: pollIn})
	}
	if err := poll(fds, ms); err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms: poll:", err)
		return
	}
	if fds[0].revents != 0 {
		c.wakeP.drain()
		c.queue = append(c.queue, event{typ: evWake})
	}
	if fds[1].revents != 0 {
		evs, err := c.seat.Dispatch(0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
		for _, e := range evs {
			c.queue = append(c.queue, event{typ: evSeat, seat: e})
		}
	}
	if fds[2].revents != 0 {
		if err := c.in.Read(func(e input.Event) {
			c.queue = append(c.queue, event{typ: evInput, in: e})
		}); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
	}
	if fds[3].revents != 0 {
		if n, err := c.dev.Events(); err == nil && len(n) > 0 {
			c.queue = append(c.queue, event{typ: evFlip})
		}
	}
	if len(fds) > 4 && fds[4].revents != 0 && c.hp.Read() {
		c.queue = append(c.queue, event{typ: evHotplug})
	}
	if code, ok := c.repeat.Due(time.Now()); ok {
		c.queue = append(c.queue, event{typ: evRepeat, code: code})
	}
}

// Kind implements ui.Platform.
func (c *Console) Kind(ev ui.Event) ui.EventKind {
	if c.quit.Load() {
		return ui.EventQuit
	}
	if ev.(event).typ == evWake {
		return ui.EventWake
	}
	return ui.EventOther
}

// Handle implements ui.Platform.
func (c *Console) Handle(uev ui.Event) bool {
	ev := uev.(event)
	c.pointerChanged = false
	var present bool
	switch ev.typ {
	case evSeat:
		present = c.seatChanged(ev.seat)
	case evFlip:
		c.flipping = false
		if c.flipWanted {
			c.flipWanted = false
			present = true
		}
	case evRepeat:
		if c.enabled {
			present = c.key(c.kbd.Repeat(ev.code), true)
		}
	case evInput:
		if c.enabled {
			present = c.input(ev.in)
		}
	case evHotplug:
		if !c.enabled {
			c.recheck = true // the display is not ours now
			break
		}
		present = c.displaysChanged()
	}
	return present || c.pointerChanged
}

// seatChanged handles the seat being enabled (dtty's VT came back) or
// disabled (another VT is in front).
func (c *Console) seatChanged(e seat.Event) bool {
	c.u.Mark("seat " + e.String())
	switch e {
	case seat.Enabled:
		c.enabled = true
		c.kbd.Reset()
		c.buttons = map[vt.MouseButton]bool{}
		if err := c.in.Resume(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
		if c.recheck {
			c.recheck = false
			c.displaysChanged()
		}
		// Another session may have set its own mode and buffers.
		c.modeset, c.flipping, c.flipWanted = true, false, false
		c.out.Invalidate()
		c.PaintDirty()
		return true
	case seat.Disabled:
		c.enabled = false
		c.repeat.Stop()
		c.in.Suspend()
		if err := c.seat.AckDisable(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
	}
	return false
}

// pointerShown reports whether the pointer is drawn.
func (c *Console) pointerShown() bool { return c.mouseSeen && !c.pointerHidden }

// input handles a key, button, motion or scroll.
func (c *Console) input(e input.Event) bool {
	if e.Kind != input.Key && !c.mouseSeen {
		c.mouseSeen, c.pointerChanged = true, true
	}
	switch e.Kind {
	case input.Key:
		if e.Pressed {
			k := c.kbd.Press(e.Code)
			if k.Mods&(vt.ModCtrl|vt.ModAlt) == vt.ModCtrl|vt.ModAlt {
				// For -trace: what Ctrl+Alt chords are, as VT switches
				// depend on the keymap (and on laptops, on Fn).
				c.u.Mark(fmt.Sprintf("key %d with Ctrl+Alt: %s", e.Code, xkb.SymName(k.Sym)))
			}
			if n := xkb.SwitchVT(k.Sym); n > 0 {
				if err := c.seat.Switch(n); err != nil {
					fmt.Fprintln(os.Stderr, "dtty-kms:", err)
				} else {
					c.u.Mark(fmt.Sprintf("switch to VT %d requested", n))
				}
				return false
			}
			c.repeat.Press(e.Code, k.Repeats, time.Now())
			return c.key(k, false)
		}
		c.repeat.Release(e.Code)
		k := c.kbd.Release(e.Code)
		if k.Known {
			c.u.KeyUp(vt.KeyEvent{Key: k.Key, Mods: k.Mods, Unshifted: k.Unshifted})
		}
		if ui.ModifierKey(k.Key) {
			return c.u.RefreshLink()
		}
	case input.Motion:
		w, h := c.u.PixelSize()
		c.px = min(max(c.px+e.DX, 0), float64(w-1))
		c.py = min(max(c.py+e.DY, 0), float64(h-1))
		// The pointer is drawn into the frame: it moves only with one.
		return c.u.MouseMotion(c.mouse(e, vt.MouseNone)) || c.pointerShown()
	case input.Absolute:
		w, h := c.u.PixelSize()
		c.px = min(max(e.X*float64(w), 0), float64(w-1))
		c.py = min(max(e.Y*float64(h), 0), float64(h-1))
		return c.u.MouseMotion(c.mouse(e, vt.MouseNone)) || c.pointerShown()
	case input.Button:
		b := button(e.Code)
		if b == vt.MouseNone {
			return false
		}
		c.u.ShowPointer()
		if e.Pressed {
			c.buttons[b] = true
			return c.u.MouseDown(c.mouse(e, b))
		}
		delete(c.buttons, b)
		return c.u.MouseUp(c.mouse(e, b))
	case input.Wheel, input.Scroll:
		c.u.ShowPointer()
		dx, dy := e.DX, e.DY
		if e.Kind == input.Scroll {
			// About the pixels of pointer motion; SDL takes 10 of them
			// as one notch under Wayland, which passes on libinput's
			// values.
			dx, dy = dx/10, dy/10
		}
		// libinput's positive is down; the UI's is up, as SDL's.
		return c.u.MouseWheel(ui.Wheel{X: c.px, Y: c.py, DX: dx, DY: -dy, Mods: c.kbd.Mods()})
	}
	return false
}

// key hands a key press or repeat to the UI.
func (c *Console) key(k xkb.Key, repeat bool) bool {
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
		}
		// The text comes with the key: nothing follows it, unlike SDL's
		// text events.
		present = c.u.KeyDown(ui.KeyPress{
			Event: vt.KeyEvent{
				Key: k.Key, Mods: k.Mods, Repeat: repeat,
				Text: k.Text, Unshifted: k.Unshifted,
			},
			Known: true, Mods: k.Mods, Unshifted: k.Unshifted, Special: special,
		})
	} else if k.Text != "" {
		// A key dtty has no name for that types text: sent as text.
		present = c.u.Commit(k.Text)
	}
	if !repeat && ui.ModifierKey(k.Key) && c.u.RefreshLink() {
		present = true
	}
	return present
}

// mouse builds the UI's mouse event at the pointer.
func (c *Console) mouse(e input.Event, b vt.MouseButton) ui.Mouse {
	m := ui.Mouse{
		X: c.px, Y: c.py, Button: b, Mods: c.kbd.Mods(),
		LeftHeld: c.buttons[vt.MouseLeft],
		AnyHeld:  len(c.buttons) > 0,
		Time:     time.Duration(e.Time) * time.Microsecond,
	}
	for _, h := range []vt.MouseButton{vt.MouseLeft, vt.MouseMiddle, vt.MouseRight} {
		if c.buttons[h] {
			m.Held = h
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

// PaintDirty implements ui.Platform.
func (c *Console) PaintDirty() {
	if st := c.u.Stats(); st != nil {
		defer st.Paint.Since(time.Now())
	}
	c.out.Paint(c.u.Screen(), c.u.Fonts())
}

// Present implements ui.Platform: the frame goes out with a mode set or
// a page flip. While a flip is in flight, the frame waits for it to end
// (Handle of the flip event asks for it again).
func (c *Console) Present() {
	if !c.enabled {
		return
	}
	if c.flipping {
		c.flipWanted = true
		return
	}
	if st := c.u.Stats(); st != nil {
		defer st.Present.Since(time.Now())
	}
	fb, err := c.out.Present(c.overlay)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
	}
	if c.modeset {
		t := c.target
		if err := c.disp.SetCRTC(t.CRTC, fb, t.Connector.ID, t.Mode); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
			return
		}
		c.modeset = false
		return
	}
	if err := c.disp.PageFlip(c.target.CRTC, fb); err != nil {
		// Show it with a mode set instead, next time.
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		c.modeset = true
		return
	}
	c.flipping = true
}

// overlay draws what the shadow canvas does not hold: the cursor, the
// toast and the mouse pointer.
func (c *Console) overlay(p paint.Painter) {
	s, f := c.u.Screen(), c.u.Fonts()
	w, h := c.u.PixelSize()
	if c.u.CursorShown() {
		paint.Cursor(p, s, f, true)
	}
	if t := c.u.Toast(); t != "" {
		paint.Toast(p, s, f, t, w, h)
	}
	if c.pointerShown() {
		drawPointer(p, c.pointer, int(c.px), int(c.py), pointerScale(c.dpi))
	}
}

// SetTitle implements ui.Platform: a VT shows no title.
func (c *Console) SetTitle(string) {}

// Attention implements ui.Platform: a VT has nothing to flash.
func (c *Console) Attention() {}

// ClipboardText implements ui.Platform, from dtty's own register.
func (c *Console) ClipboardText(bool) (string, bool) { return c.clipboard, c.hasClip }

// SetClipboard implements ui.Platform: the clipboard and the primary
// selection are one register, lost when dtty exits.
func (c *Console) SetClipboard(text string, _ bool) bool {
	c.clipboard, c.hasClip = text, true
	return true
}

// SetPointer implements ui.Platform.
func (c *Console) SetPointer(p ui.Pointer) {
	if p != c.pointer {
		c.pointer = p
		c.pointerChanged = c.pointerShown()
	}
}

// ShowPointer implements ui.Platform.
func (c *Console) ShowPointer(show bool) {
	if show == c.pointerHidden {
		c.pointerHidden = !show
		c.pointerChanged = c.mouseSeen
	}
}

// Mods implements ui.Platform.
func (c *Console) Mods() vt.Mods { return c.kbd.Mods() }

// displaysChanged looks at the connectors again after a display was
// plugged in or out, and moves to another one if the one in use is
// gone. It reports whether a frame must be presented.
func (c *Console) displaysChanged() bool {
	res, err := c.dev.Resources()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		return false
	}
	return c.rechoose(res)
}

func (c *Console) rechoose(res *Resources) bool {
	t, moved, err := Rechoose(res, c.target, c.opt.Output)
	if err != nil {
		// Nothing connected: keep everything for when one comes.
		c.u.Mark("displays changed: " + err.Error())
		return false
	}
	if !moved {
		c.target = t
		return false
	}
	return c.moveTo(t)
}

// moveTo shows the frames on another display, or in another mode: new
// buffers, a mode set, the grid fitted to the new size, and the fonts
// loaded again if the pixel density changed.
func (c *Console) moveTo(t Target) bool {
	out, err := c.newOutput(t.Mode.W, t.Mode.H)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		return false
	}
	c.out.Close()
	c.out, c.target = out, t
	if c.dev != nil {
		c.saved, _ = c.dev.GetCRTC(t.CRTC)
	}
	c.modeset, c.flipping, c.flipWanted = true, false, false
	c.u.Mark(fmt.Sprintf("display %s %v (%d mm wide)", t.Connector.Name, t.Mode, t.Connector.MMWidth))
	if dpi := c.opt.dpiFor(t); dpi != c.dpi {
		f, err := font.NewSet(c.opt.Font, c.opt.FontWide, dpi, c.opt.Linespace)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		} else {
			c.dpi = dpi
			c.u.SetFonts(f)
		}
	}
	c.px = min(c.px, float64(t.Mode.W-1))
	c.py = min(c.py, float64(t.Mode.H-1))
	c.u.Resize(t.Mode.W, t.Mode.H)
	c.u.TerminalChanged()
	c.PaintDirty()
	return true
}
