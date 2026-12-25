package kms

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/seat"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/xkb"
)

// Options configure Run.
type Options struct {
	ui.Options
	// Output is the connector to use, as HDMI-A-1; "" for the first
	// connected one. With Displays "each", it is the display that has
	// the keyboard focus at start.
	Output string
	// Displays is "one" (or ""): a terminal on one display; or "each":
	// a terminal of its own on each display (docs/vt-design.md, 7).
	Displays string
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

// each reports whether every display gets a terminal of its own.
func (o Options) each() bool { return o.Displays == "each" }

// Console is the VT front end. Its thread owns the seat, the input
// devices, the DRM device and the udev monitor, as libseat and libinput
// expect one thread; each display has a head, whose UI runs in a
// goroutine of its own. Input goes to the head with the keyboard focus,
// or under the pointer.
type Console struct {
	opt Options

	seat  *seat.Seat
	dev   *Device
	disp  display // dev, but a fake in tests
	devFd int
	devID int
	in    *input.Input
	hp    *hotplug // nil if udev could not be watched
	kbd   *xkb.Keyboard
	// newOutput makes the output for a mode (NewDumbOutput on dev; a
	// fake in tests); startHead runs a head (in a goroutine; tests
	// replace it).
	newOutput func(w, h int) (Output, error)
	startHead func(h *head)

	repeat  xkb.Repeater
	wakeP   *wakePipe
	quit    atomic.Bool
	enabled bool
	// recheck is set when displays changed while another VT was in
	// front: they are looked at when the VT comes back.
	recheck bool
	// lost is set while no display is connected (with Displays "one").
	lost bool

	heads  []*head // running, in the order they started
	focus  *head   // nil when no head has a display
	nextID int

	// The pointer, in a layout of the displays side by side (see
	// layout): where, whether a pointing device was used yet (it is not
	// drawn before), the head it is on, the head that took a button
	// press until every button is released, the buttons held, and the
	// buttons and keys taken by dtty-kms whose release must not reach a
	// program either.
	gx, gy      float64
	mouseSeen   bool
	under       *head
	grab        *head
	buttons     map[vt.MouseButton]bool
	takenButton map[vt.MouseButton]bool
	takenKey    map[uint32]bool

	// mods are the modifiers held, for the heads' Mods.
	mods atomic.Uint32

	// clipboard is dtty's own register on a VT, for the clipboard and
	// the primary selection alike, shared by every head.
	clipMu    sync.Mutex
	clipboard string
	hasClip   bool

	// ended are heads whose program ended, for the console thread.
	endMu sync.Mutex
	ended []*head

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
// the DRM device, the key repeat timer, or a wake (a signal, a head that
// ended).
type event struct {
	typ   evType
	seat  seat.Event
	in    input.Event
	code  uint32   // evRepeat: the key
	crtcs []uint32 // evFlip
}

func newConsole(opt Options) *Console {
	c := &Console{
		opt: opt, devFd: -1,
		buttons:     map[vt.MouseButton]bool{},
		takenButton: map[vt.MouseButton]bool{},
		takenKey:    map[uint32]bool{},
	}
	c.repeat = xkb.Repeater{Delay: opt.RepeatDelay, Interval: opt.RepeatInterval}
	c.startHead = func(h *head) { go h.run() }
	return c
}

// Run starts the program on a pty and shows it on the VT dtty runs on,
// on one display or on each, until the programs exit or dtty is told to
// stop (SIGTERM, SIGINT, SIGHUP).
func Run(opt Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if opt.Start.IsZero() {
		opt.Start = time.Now()
	}
	c := newConsole(opt)
	var err error
	if c.wakeP, err = newWakePipe(); err != nil {
		return err
	}
	defer c.wakeP.close()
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
	c.mark("seat opened (" + c.seat.Name() + ")")
	for !c.seat.Enabled() {
		if _, err := c.seat.Dispatch(-1); err != nil {
			return err
		}
	}
	c.enabled = true

	targets, err := c.openDisplay()
	if err != nil {
		return err
	}
	defer c.closeDisplay()
	if c.hp, err = newHotplug(); err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms: displays plugged in or out will not be noticed:", err)
	} else {
		defer c.hp.close()
	}

	if c.kbd, err = xkb.New(opt.Keymap, locale()); err != nil {
		return err
	}
	defer c.kbd.Close()
	if c.in, err = input.New(c.seat.Name(), c.seat, input.Settings{Touchpad: opt.Touchpad, Mouse: opt.Mouse}); err != nil {
		return err
	}
	defer c.in.Close()
	c.mark("input opened")

	c.startHeads(targets)
	return c.loop()
}

// mark writes a line to the trace (-trace), as ui.UI.Mark does.
func (c *Console) mark(what string) {
	if c.opt.Trace != nil {
		ms := float64(time.Since(c.opt.Start).Microseconds()) / 1000
		fmt.Fprintf(c.opt.Trace, "%10.3f %s\n", ms, what)
	}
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

// startHeads starts a head on each target. The first has the keyboard
// focus and the pointer, and attaches to the session (-session) if
// there is one (decision 19).
func (c *Console) startHeads(ts []Target) {
	for i, t := range ts {
		h := c.addHead(t, i == 0, i == 0)
		if i == 0 && h != nil {
			c.under = h
			x0, _ := c.origin(h)
			c.gx, c.gy = float64(x0+t.Mode.W/2), float64(t.Mode.H/2)
		}
	}
}

// addHead starts a head on t. focused gives it the keyboard focus;
// session lets it attach to the session of Options.Conn.
func (c *Console) addHead(t Target, focused, session bool) *head {
	h := newHead(c, t)
	out, err := c.newOutput(t.Mode.W, t.Mode.H)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		return nil
	}
	h.out = out
	if c.dev != nil {
		h.saved, _ = c.dev.GetCRTC(t.CRTC)
	}
	c.nextID++
	h.id = c.nextID
	if !session {
		h.opt.Conn = nil
	}
	h.initFocus = focused
	if focused {
		c.focus = h
	}
	c.heads = append(c.heads, h)
	c.mark(fmt.Sprintf("head %d on %s", h.id, t.Connector.Name))
	c.startHead(h)
	return h
}

// closeDisplay closes the DRM device; each head gave its display back
// when it ended.
func (c *Console) closeDisplay() {
	c.seat.CloseDevice(c.devFd, c.devID)
}

// loop runs the console thread until every head has ended. It returns
// the error of a head that could not run, if any.
func (c *Console) loop() error {
	var err error
	quitting := false
	for {
		c.read()
		for len(c.queue) > 0 {
			ev := c.queue[0]
			c.queue = c.queue[1:]
			c.handle(ev)
		}
		c.endMu.Lock()
		ended := c.ended
		c.ended = nil
		c.endMu.Unlock()
		for _, h := range ended {
			c.removeHead(h)
			if h.err != nil {
				err = h.err
				if len(c.heads) > 0 {
					// The others go on: say it now (the last error is
					// also what Run returns).
					fmt.Fprintf(os.Stderr, "dtty-kms: %s: %v\n", h.name, h.err)
				}
			}
		}
		if c.quit.Load() && !quitting {
			quitting = true
			for _, h := range c.heads {
				c.send(h, hevent{typ: hQuit})
			}
		}
		if len(c.heads) == 0 {
			return err
		}
	}
}

// headEnded is called by a head's goroutine when it ends.
func (c *Console) headEnded(h *head) {
	c.endMu.Lock()
	c.ended = append(c.ended, h)
	c.endMu.Unlock()
	if c.wakeP != nil {
		c.wakeP.wake()
	}
}

// send gives a head an event, unless it has ended.
func (c *Console) send(h *head, e hevent) {
	select {
	case h.ev <- e:
	case <-h.exited:
	}
}

// read waits for the file descriptors, until the next key repeat, and
// queues what they report.
func (c *Console) read() {
	ms := -1
	if next, ok := c.repeat.Next(); ok {
		ms = max(0, int(time.Until(next)/time.Millisecond)+1)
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
		if crtcs, err := c.dev.Events(); err == nil && len(crtcs) > 0 {
			c.queue = append(c.queue, event{typ: evFlip, crtcs: crtcs})
		}
	}
	if len(fds) > 4 && fds[4].revents != 0 && c.hp.Read() {
		c.queue = append(c.queue, event{typ: evHotplug})
	}
	if code, ok := c.repeat.Due(time.Now()); ok {
		c.queue = append(c.queue, event{typ: evRepeat, code: code})
	}
}

// handle handles an event of the console thread.
func (c *Console) handle(ev event) {
	switch ev.typ {
	case evSeat:
		c.seatChanged(ev.seat)
	case evFlip:
		for _, crtc := range ev.crtcs {
			for _, h := range c.heads {
				if h.lit && h.ct.CRTC == crtc {
					c.send(h, hevent{typ: hFlip})
				}
			}
		}
	case evRepeat:
		if c.enabled && c.focus != nil {
			c.send(c.focus, hevent{typ: hKey, key: c.kbd.Repeat(ev.code), repeat: true})
		}
	case evInput:
		if c.enabled {
			c.input(ev.in)
		}
	case evHotplug:
		if !c.enabled {
			c.recheck = true // the displays are not ours now
			break
		}
		c.displaysChanged()
	}
}

// seatChanged handles the seat being enabled (dtty's VT came back) or
// disabled (another VT is in front). Every head goes with it: a head
// cannot stay on screen while another VT is shown.
func (c *Console) seatChanged(e seat.Event) {
	c.mark("seat " + e.String())
	switch e {
	case seat.Enabled:
		c.enabled = true
		c.kbd.Reset()
		c.mods.Store(uint32(c.kbd.Mods()))
		clear(c.buttons)
		clear(c.takenButton)
		clear(c.takenKey)
		c.grab = nil
		if err := c.in.Resume(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
		if c.recheck {
			c.recheck = false
			c.displaysChanged()
		}
		for _, h := range c.heads {
			c.send(h, hevent{typ: hSeat, on: true})
		}
	case seat.Disabled:
		c.enabled = false
		c.repeat.Stop()
		c.in.Suspend()
		c.disableHeads()
		if err := c.seat.AckDisable(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		}
	}
}

// disableHeads tells every head to stop presenting, and waits until it
// has (or a while: a head busy for longer must not keep the VT).
func (c *Console) disableHeads() {
	acks := make([]chan struct{}, len(c.heads))
	for i, h := range c.heads {
		acks[i] = make(chan struct{})
		c.send(h, hevent{typ: hSeat, ack: acks[i]})
	}
	timeout := time.After(500 * time.Millisecond)
	for i, h := range c.heads {
		select {
		case <-acks[i]:
		case <-h.exited:
		case <-timeout:
			return
		}
	}
}

// removeHead forgets a head whose program ended. Its display shows the
// text console again (the head restored its CRTC; decision 15).
func (c *Console) removeHead(gone *head) {
	l := c.layout()
	for i, h := range c.heads {
		if h == gone {
			c.heads = append(c.heads[:i], c.heads[i+1:]...)
			break
		}
	}
	c.mark(fmt.Sprintf("head %d on %s ended", gone.id, gone.name))
	gone.lit = false
	if c.focus == gone {
		c.focusNext(gone, l)
	}
	if c.under == gone {
		c.under = nil
	}
	if c.grab == gone {
		c.grab = nil
		clear(c.buttons)
	}
	c.clampPointer()
}

// clipboardText and setClipboard are the register every head shares.
func (c *Console) clipboardText() (string, bool) {
	c.clipMu.Lock()
	defer c.clipMu.Unlock()
	return c.clipboard, c.hasClip
}

func (c *Console) setClipboard(text string) {
	c.clipMu.Lock()
	c.clipboard, c.hasClip = text, true
	c.clipMu.Unlock()
}
