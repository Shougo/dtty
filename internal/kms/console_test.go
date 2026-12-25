package kms

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Shougo/dtty/internal/fb"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/xkb"
)

// fakeOutput records frames instead of drawing them.
type fakeOutput struct {
	painted, presented int
	closed             bool
}

func (o *fakeOutput) Paint(s *screen.Screen, f *font.Set) { s.TakeDirty(); o.painted++ }
func (o *fakeOutput) Present(overlay func(paint.Painter)) (uint32, error) {
	o.presented++
	return uint32(100 + o.presented%2), nil
}
func (o *fakeOutput) Invalidate() {}
func (o *fakeOutput) Close()      { o.closed = true }

// fakeDisplay records mode sets and flips.
type fakeDisplay struct {
	mu    sync.Mutex
	calls []string
}

func (d *fakeDisplay) SetCRTC(crtc, fb, conn uint32, m Mode) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, fmt.Sprintf("modeset %d", crtc))
	return nil
}

func (d *fakeDisplay) PageFlip(crtc, fb uint32) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, fmt.Sprintf("flip %d", crtc))
	return nil
}

// testConsole returns a console without a seat or devices, with a US
// keyboard, whose heads do not run: tests run them (runHead) or read
// what the console sends them (events).
func testConsole(t *testing.T, displays string) (*Console, *fakeDisplay) {
	t.Helper()
	kbd, err := xkb.New(xkb.Names{Layout: "us"}, "C")
	if err != nil {
		t.Skipf("no keymap: %v", err)
	}
	t.Cleanup(kbd.Close)
	d := &fakeDisplay{}
	c := newConsole(Options{Displays: displays, DPI: 96})
	c.kbd, c.disp, c.enabled = kbd, d, true
	c.newOutput = func(w, h int) (Output, error) { return &fakeOutput{}, nil }
	c.startHead = func(*head) {}
	return c, d
}

// target is a display for tests: name on connector id, w x h, CRTC
// crtc.
func target(name string, id uint32, w, h int, crtc uint32) Target {
	m := Mode{W: w, H: h, Refresh: 60, Preferred: true}
	return Target{Connector: Connector{ID: id, Name: name, Connected: true, Modes: []Mode{m}}, Mode: m, CRTC: crtc}
}

// startUI starts h's UI as run does, without its loop, running command.
func startUI(t *testing.T, h *head, command ...string) {
	t.Helper()
	fonts, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	h.opt = ui.Options{Cols: 40, Rows: 10, Command: command, TermName: "xterm-256color", CopyOnSelect: ui.CopyPrimary}
	u, err := ui.New(h.opt, ui.Hooks{Wake: h.wakeNow, Env: os.Environ()})
	if err != nil {
		fonts.Close()
		t.Fatal(err)
	}
	t.Cleanup(u.Close)
	h.u = u
	u.Attach(h)
	u.SetFonts(fonts)
	u.Resize(40*fonts.CellW, 10*fonts.CellH)
}

// pump handles every event the console sent h.
func pump(h *head) (present bool) {
	for {
		select {
		case e := <-h.ev:
			if h.Handle(e) {
				present = true
			}
		default:
			return present
		}
	}
}

// events returns the types of the events the console sent h.
func events(h *head) []hevType {
	var ts []hevType
	for {
		select {
		case e := <-h.ev:
			ts = append(ts, e.typ)
		default:
			return ts
		}
	}
}

func TestFlips(t *testing.T) {
	c, d := testConsole(t, "one")
	h := c.addHead(target("eDP-1", 1, 800, 600, 40), true, true)
	startUI(t, h, "sleep", "10")
	h.Present()
	h.Present()
	// A flip is in flight: the next frame waits for it.
	h.Present()
	if !h.flipWanted {
		t.Fatal("frame not kept for after the flip")
	}
	// The flip event of the CRTC reaches the head.
	c.handle(event{typ: evFlip, crtcs: []uint32{40}})
	if !pump(h) {
		t.Fatal("the end of a flip with a frame waiting asks for no present")
	}
	h.Present()
	// A flip of another CRTC is not this head's.
	c.handle(event{typ: evFlip, crtcs: []uint32{41}})
	if got := events(h); len(got) != 0 {
		t.Fatalf("flip of another CRTC sent %v", got)
	}
	if h.Handle(hevent{typ: hFlip}) {
		t.Fatal("the end of a flip asks for a present with nothing waiting")
	}
	want := []string{"modeset 40", "flip 40", "flip 40"}
	if !slices.Equal(d.calls, want) {
		t.Fatalf("calls %v, want %v", d.calls, want)
	}
	// No frames on another VT; the console waits for the head to stop.
	done := make(chan struct{})
	go func() {
		for e := range h.ev {
			h.Handle(e)
			if e.typ == hSeat {
				close(done)
				return
			}
		}
	}()
	c.disableHeads()
	<-done
	h.Present()
	if len(d.calls) != 3 {
		t.Fatalf("drew while disabled: %v", d.calls)
	}
}

// Evdev key codes (linux/input-event-codes.h).
const (
	keyA         = 30
	keyC         = 46
	keyEnter     = 28
	keyInsert    = 110
	keyLeftShift = 42
	keyLeftCtrl  = 29
	keyLeft      = 105
	keyRight     = 106
)

// keys types on the console's keyboard.
type keys struct{ c *Console }

func (k keys) press(code uint32) {
	k.c.input(input.Event{Kind: input.Key, Code: code, Pressed: true})
}
func (k keys) release(code uint32) { k.c.input(input.Event{Kind: input.Key, Code: code}) }
func (k keys) tap(code uint32)     { k.press(code); k.release(code) }

// TestKeysReachTheProgram types on the console's keyboard into a program
// that writes what it reads to a file, the terminal in raw mode.
func TestKeysReachTheProgram(t *testing.T) {
	dir := t.TempDir()
	out, ready := filepath.Join(dir, "out"), filepath.Join(dir, "ready")
	c, _ := testConsole(t, "one")
	h := c.addHead(target("eDP-1", 1, 800, 600, 40), true, true)
	startUI(t, h, "sh", "-c", "stty raw -echo; touch "+ready+"; head -c 6 > "+out)
	waitFile(t, ready, 0)

	k := keys{c}
	k.tap(keyA)
	k.press(keyLeftShift)
	k.tap(keyA)
	k.release(keyLeftShift)
	k.press(keyLeftCtrl)
	k.tap(keyC)
	k.release(keyLeftCtrl)
	k.tap(keyEnter)
	// Shift+Insert pastes dtty's own register.
	c.setClipboard("xy")
	k.press(keyLeftShift)
	k.tap(keyInsert)
	k.release(keyLeftShift)
	pump(h)

	got := waitFile(t, out, 6)
	if want := []byte("aA\x03\rxy"); !bytes.Equal(got, want) {
		t.Fatalf("program read %q, want %q", got, want)
	}
}

// waitFile waits until the file has at least n bytes and returns them.
func waitFile(t *testing.T, path string, n int) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && len(b) >= n {
			return b
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: not written", path)
	return nil
}

// twoHeads returns a console with heads on a built-in panel (800x600,
// focused) and a monitor right of it (1000x700), which do not run.
func twoHeads(t *testing.T, displays string) (c *Console, edp, hdmi *head) {
	t.Helper()
	c, _ = testConsole(t, displays)
	// The monitor starts first; the panel is still left of it.
	hdmi = c.addHead(target("HDMI-A-1", 2, 1000, 700, 41), false, false)
	edp = c.addHead(target("eDP-1", 3, 800, 600, 40), true, true)
	c.under = edp
	c.gx, c.gy = 400, 300
	return c, edp, hdmi
}

func TestFocusKeys(t *testing.T) {
	c, edp, hdmi := twoHeads(t, "each")
	if c.focus != edp || hdmi.initFocus || !edp.initFocus {
		t.Fatal("the panel does not have the focus at start")
	}
	k := keys{c}
	k.tap(keyA)
	if got := events(edp); !slices.Equal(got, []hevType{hKey, hKeyUp}) {
		t.Fatalf("focused head got %v", got)
	}
	if got := events(hdmi); len(got) != 0 {
		t.Fatalf("other head got %v", got)
	}

	// Ctrl+Shift+Right: the focus moves right; neither the key nor its
	// release reaches a program.
	k.press(keyLeftCtrl)
	k.press(keyLeftShift)
	k.tap(keyRight)
	if c.focus != hdmi {
		t.Fatalf("focus on %s after Ctrl+Shift+Right", c.focus.name)
	}
	if got := events(edp); !slices.Equal(got, []hevType{hKey, hKey, hFocus}) {
		t.Fatalf("panel got %v, want Ctrl, Shift and the focus going", got)
	}
	if got := events(hdmi); !slices.Equal(got, []hevType{hFocus}) {
		t.Fatalf("monitor got %v, want the focus only", got)
	}
	// Right of the last display is the first.
	k.tap(keyRight)
	k.release(keyLeftShift)
	k.release(keyLeftCtrl)
	if c.focus != edp {
		t.Fatalf("focus on %s after a second Ctrl+Shift+Right", c.focus.name)
	}
	events(edp)
	events(hdmi)
	k.press(keyLeftCtrl)
	k.press(keyLeftShift)
	k.tap(keyLeft)
	if c.focus != hdmi {
		t.Fatalf("focus on %s after Ctrl+Shift+Left", c.focus.name)
	}
	k.release(keyLeftShift)
	k.release(keyLeftCtrl)

	// With one display a program gets the keys.
	c, edp, _ = twoHeads(t, "one")
	k = keys{c}
	k.press(keyLeftCtrl)
	k.press(keyLeftShift)
	k.tap(keyRight)
	if c.focus != edp {
		t.Fatal("the focus moved with displays = one")
	}
	if got := events(edp); !slices.Equal(got, []hevType{hKey, hKey, hKey, hKeyUp}) {
		t.Fatalf("with displays = one the head got %v", got)
	}
}

func TestPointerAcrossDisplays(t *testing.T) {
	c, edp, hdmi := twoHeads(t, "each")
	move := func(dx, dy float64) { c.input(input.Event{Kind: input.Motion, DX: dx, DY: dy}) }
	click := func(pressed bool) { c.input(input.Event{Kind: input.Button, Code: btnLeft, Pressed: pressed}) }
	last := func(h *head) hevent {
		var e hevent
		for {
			select {
			case e = <-h.ev:
			default:
				return e
			}
		}
	}

	move(450, 0) // 850: 50 pixels into the monitor
	if c.under != hdmi {
		t.Fatal("pointer not on the monitor")
	}
	if e := last(edp); e.typ != hLeave {
		t.Fatalf("panel's last event %v, want leave", e.typ)
	}
	if e := last(hdmi); e.typ != hMotion || e.mouse.X != 50 || e.mouse.Y != 300 {
		t.Fatalf("monitor got %v at %v,%v", e.typ, e.mouse.X, e.mouse.Y)
	}
	// Down past the panel's height, and right past the monitor's width.
	move(5000, 350)
	if e := last(hdmi); e.mouse.X != 999 || e.mouse.Y != 650 {
		t.Fatalf("pointer at %v,%v, want 999,650", e.mouse.X, e.mouse.Y)
	}

	// A click on the monitor, which has not the focus: the focus moves,
	// the click goes nowhere.
	click(true)
	click(false)
	if c.focus != hdmi {
		t.Fatal("a click did not move the focus")
	}
	for _, e := range []hevType{hDown, hUp} {
		if slices.Contains(events(hdmi), e) {
			t.Fatalf("the click that moved the focus reached the head (%v)", e)
		}
	}
	events(edp)

	// A drag from the monitor keeps the pointer on it until the release.
	click(true)
	if got := events(hdmi); !slices.Equal(got, []hevType{hDown}) {
		t.Fatalf("press got %v", got)
	}
	move(-2000, 0)
	if c.under != hdmi || c.gx != 800 {
		t.Fatalf("drag left the monitor: under %s, x %v", c.under.name, c.gx)
	}
	click(false)
	move(-100, 0)
	if c.under != edp {
		t.Fatal("pointer held on the monitor after the release")
	}

	// The wheel goes to the display under the pointer without moving
	// the focus.
	events(hdmi)
	c.input(input.Event{Kind: input.Wheel, DY: 1})
	if c.focus != hdmi || !slices.Contains(events(edp), hWheel) {
		t.Fatal("wheel not sent to the display under the pointer")
	}
}

func TestReconcileEach(t *testing.T) {
	c, _ := testConsole(t, "each")
	res := hotplugRes() // HDMI-A-1 (2, CRTC 40), eDP-1 (3)
	ts, err := c.targets(res)
	if err != nil {
		t.Fatal(err)
	}
	c.startHeads(ts)
	if len(c.heads) != 2 || c.focus.name != "eDP-1" {
		t.Fatalf("%d heads, focus on %s", len(c.heads), c.focus.name)
	}
	edp, hdmi := c.heads[0], c.heads[1]
	events(edp)
	events(hdmi)

	// The monitor is unplugged: its head waits, the panel is left.
	res.Connectors[0].Connected = false
	c.reconcile(res)
	if hdmi.lit || !slices.Equal(events(hdmi), []hevType{hDark}) || len(c.heads) != 2 {
		t.Fatal("unplugged head not dark, or not kept")
	}
	if got := events(edp); len(got) != 0 {
		t.Fatalf("panel got %v", got)
	}

	// Plugged back: the same head shows on it.
	res.Connectors[0].Connected = true
	c.reconcile(res)
	if !hdmi.lit || len(c.heads) != 2 {
		t.Fatal("head not back on its display")
	}
	if got := events(hdmi); !slices.Equal(got, []hevType{hMove}) {
		t.Fatalf("head back got %v", got)
	}

	// Unplug the focused panel: the focus moves to the monitor.
	res.Connectors[1].Connected = false
	c.reconcile(res)
	if c.focus != hdmi {
		t.Fatalf("focus on %s after the panel went", c.focus.name)
	}

	// Another display on a new connector gets a head of its own.
	res.Connectors[1].Connected = true
	res.Connectors = append(res.Connectors, Connector{ID: 4, Name: "DP-1", Connected: true,
		Modes: []Mode{{W: 640, H: 480, Refresh: 60, Preferred: true}}, Encoders: []uint32{12}})
	res.CRTCs = append(res.CRTCs, 42)
	res.Encoders = append(res.Encoders, Encoder{ID: 12, PossibleCRTCs: 0b111})
	c.reconcile(res)
	if len(c.heads) != 3 || c.heads[2].name != "DP-1" || !edp.lit {
		t.Fatalf("%d heads; panel lit %v", len(c.heads), edp.lit)
	}
	crtcs := map[uint32]bool{}
	for _, h := range c.heads {
		if crtcs[h.ct.CRTC] {
			t.Fatalf("CRTC %d twice", h.ct.CRTC)
		}
		crtcs[h.ct.CRTC] = true
	}
}

func TestReconcileOne(t *testing.T) {
	c, _ := testConsole(t, "one")
	res := hotplugRes()
	ts, err := c.targets(res)
	if err != nil || len(ts) != 1 {
		t.Fatalf("targets %v err %v", ts, err)
	}
	c.startHeads(ts)
	h := c.heads[0]
	events(h)
	// A display that comes is not followed; the one in use going is.
	res.Connectors[0].Connected = false
	c.reconcile(res)
	if len(c.heads) != 1 || h.ct.Connector.Name != "eDP-1" || !slices.Equal(events(h), []hevType{hMove}) {
		t.Fatalf("heads %d on %s", len(c.heads), h.ct.Connector.Name)
	}
}

// The only display unplugged and plugged back is a new one to the
// kernel, which may need a mode set to show anything: also when it is
// on the same connector with the same mode.
func TestReconcileOnlyDisplayBack(t *testing.T) {
	c, _ := testConsole(t, "one")
	res := hotplugRes()
	res.Connectors = res.Connectors[1:] // eDP-1
	ts, err := c.targets(res)
	if err != nil {
		t.Fatal(err)
	}
	c.startHeads(ts)
	h := c.heads[0]
	events(h)
	res.Connectors[0].Connected = false
	c.reconcile(res)
	if got := events(h); len(got) != 0 {
		t.Fatalf("with no display: %v", got)
	}
	res.Connectors[0].Connected = true
	c.reconcile(res)
	if got := events(h); !slices.Equal(got, []hevType{hMove}) {
		t.Fatalf("display back: %v", got)
	}
	c.reconcile(res)
	if got := events(h); len(got) != 0 {
		t.Fatalf("nothing changed: %v", got)
	}
}

// TestHeadEnds runs heads whose programs exit: each gives its display
// back, and the focus moves to the display left.
func TestHeadEnds(t *testing.T) {
	if _, err := font.NewSet("monospace:h11", "", 96, 0); err != nil {
		t.Skipf("no font: %v", err)
	}
	c, _, _ := twoHeads(t, "each")
	edp, hdmi := c.heads[1], c.heads[0]
	edp.opt = ui.Options{Font: "monospace:h11", Cols: 40, Rows: 10, Command: []string{"true"}, TermName: "xterm-256color"}
	out := edp.out.(*fakeOutput)
	go edp.run()
	select {
	case <-edp.exited:
	case <-time.After(10 * time.Second):
		t.Fatal("head of a program that exited did not end")
	}
	if !out.closed || edp.out != nil {
		t.Fatal("buffers not freed")
	}
	if edp.err != nil {
		t.Fatalf("head error: %v", edp.err)
	}
	c.endMu.Lock()
	ended := c.ended
	c.ended = nil
	c.endMu.Unlock()
	if len(ended) != 1 || ended[0] != edp {
		t.Fatalf("ended %v", ended)
	}
	c.removeHead(edp)
	if len(c.heads) != 1 || c.focus != hdmi || c.under != hdmi {
		t.Fatalf("after the panel's program ended: %d heads, focus %v", len(c.heads), c.focus)
	}
}

func TestPointerShape(t *testing.T) {
	for _, sh := range []pointerShape{arrowShape, ibeamShape} {
		if sh.hy >= len(sh.rows) || sh.hx >= len(sh.rows[sh.hy]) || sh.rows[sh.hy][sh.hx] == ' ' {
			t.Fatalf("hot spot (%d, %d) not on the shape", sh.hx, sh.hy)
		}
	}
	// The arrow's tip is its hot spot: at scale 2 it covers (10, 20)
	// and nothing left of or above it.
	const bg = 0x123456
	cv := fb.NewCanvas(40, 60)
	fb.NewPainter(cv).FillRect(0, 0, 40, 60, bg)
	drawPointer(fb.NewPainter(cv), ui.PointerArrow, 10, 20, 2)
	if cv.At(10, 20) != pointerOutline || cv.At(11, 21) != pointerOutline || cv.At(9, 20) != bg || cv.At(10, 19) != bg {
		t.Fatalf("arrow tip: %06x %06x %06x", uint32(cv.At(10, 20)), uint32(cv.At(9, 20)), uint32(cv.At(10, 19)))
	}
	// The fill of a link pointer.
	drawPointer(fb.NewPainter(cv), ui.PointerLink, 10, 20, 2)
	if got := cv.At(10+2*1, 20+2*2); got != pointerLinkFill {
		t.Fatalf("link fill %06x", uint32(got))
	}
}

func TestDPIFor(t *testing.T) {
	edp := Target{Connector: Connector{Name: "eDP-1", MMWidth: 310}, Mode: Mode{W: 1920, H: 1080}}
	hdmi := Target{Connector: Connector{Name: "HDMI-A-1", MMWidth: 0}, Mode: Mode{W: 1920, H: 1080}}
	auto := DPI(1920, 310)
	for _, c := range []struct {
		name string
		o    Options
		t    Target
		want float64
	}{
		{"computed", Options{}, edp, auto},
		{"unknown size", Options{}, hdmi, 96},
		{"kms.dpi", Options{DPI: 120}, edp, 120},
		{"display over kms.dpi", Options{DPI: 120, DisplayDPI: map[string]float64{"eDP-1": 140}}, edp, 140},
		{"other display", Options{DPI: 120, DisplayDPI: map[string]float64{"eDP-1": 140}}, hdmi, 120},
		{"display only", Options{DisplayDPI: map[string]float64{"HDMI-A-1": 110}}, hdmi, 110},
		{"display only, other", Options{DisplayDPI: map[string]float64{"HDMI-A-1": 110}}, edp, auto},
	} {
		if got := c.o.dpiFor(c.t); got != c.want {
			t.Errorf("%s: dpiFor = %v, want %v", c.name, got, c.want)
		}
	}
}
