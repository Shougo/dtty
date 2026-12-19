package kms

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Shougo/dtty/internal/fb"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/xkb"
)

// fakeOutput records frames instead of drawing them.
type fakeOutput struct {
	painted, presented int
	overlays           int
}

func (o *fakeOutput) Paint(s *screen.Screen, f *font.Set) { s.TakeDirty(); o.painted++ }
func (o *fakeOutput) Present(overlay func(paint.Painter)) (uint32, error) {
	o.presented++
	return uint32(100 + o.presented%2), nil
}
func (o *fakeOutput) Invalidate() {}
func (o *fakeOutput) Close()      {}

// fakeDisplay records mode sets and flips.
type fakeDisplay struct{ calls []string }

func (d *fakeDisplay) SetCRTC(crtc, fb, conn uint32, m Mode) error {
	d.calls = append(d.calls, "modeset")
	return nil
}

func (d *fakeDisplay) PageFlip(crtc, fb uint32) error {
	d.calls = append(d.calls, "flip")
	return nil
}

// console returns a console without a seat or devices, running command,
// with a US keyboard.
func console(t *testing.T, command ...string) (*Console, *fakeDisplay) {
	t.Helper()
	fonts, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	kbd, err := xkb.New(xkb.Names{Layout: "us"}, "C")
	if err != nil {
		fonts.Close()
		t.Skipf("no keymap: %v", err)
	}
	t.Cleanup(kbd.Close)
	d := &fakeDisplay{}
	c := &Console{
		kbd: kbd, out: &fakeOutput{}, disp: d,
		enabled: true, modeset: true, dpi: 96,
		buttons: map[vt.MouseButton]bool{},
	}
	opt := ui.Options{Cols: 40, Rows: 10, Command: command, TermName: "xterm-256color", CopyOnSelect: ui.CopyPrimary}
	u, err := ui.New(opt, ui.Hooks{Wake: func() {}, Env: os.Environ()})
	if err != nil {
		fonts.Close()
		t.Fatal(err)
	}
	t.Cleanup(u.Close)
	c.u = u
	u.Attach(c)
	u.SetFonts(fonts)
	u.Resize(40*fonts.CellW, 10*fonts.CellH)
	return c, d
}

func TestFlips(t *testing.T) {
	c, d := console(t, "sleep", "10")
	c.Present()
	c.Present()
	// A flip is in flight: the next frame waits for it.
	c.Present()
	if !c.flipWanted {
		t.Fatal("frame not kept for after the flip")
	}
	if !c.Handle(event{typ: evFlip}) {
		t.Fatal("the end of a flip with a frame waiting asks for no present")
	}
	c.Present()
	if c.Handle(event{typ: evFlip}) {
		t.Fatal("the end of a flip asks for a present with nothing waiting")
	}
	want := []string{"modeset", "flip", "flip"}
	if len(d.calls) != len(want) {
		t.Fatalf("calls %v, want %v", d.calls, want)
	}
	for i := range want {
		if d.calls[i] != want[i] {
			t.Fatalf("calls %v, want %v", d.calls, want)
		}
	}
	// No frames on another VT.
	c.enabled = false
	c.Present()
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
)

// TestKeysReachTheProgram types on the console's keyboard into a program
// that writes what it reads to a file, the terminal in raw mode.
func TestKeysReachTheProgram(t *testing.T) {
	dir := t.TempDir()
	out, ready := filepath.Join(dir, "out"), filepath.Join(dir, "ready")
	c, _ := console(t, "sh", "-c", "stty raw -echo; touch "+ready+"; head -c 6 > "+out)
	waitFile(t, ready, 0)

	press := func(code uint32) {
		c.Handle(event{typ: evInput, in: input.Event{Kind: input.Key, Code: code, Pressed: true}})
	}
	release := func(code uint32) { c.Handle(event{typ: evInput, in: input.Event{Kind: input.Key, Code: code}}) }
	tap := func(code uint32) { press(code); release(code) }

	tap(keyA)
	press(keyLeftShift)
	tap(keyA)
	release(keyLeftShift)
	press(keyLeftCtrl)
	tap(keyC)
	release(keyLeftCtrl)
	tap(keyEnter)
	// Shift+Insert pastes dtty's own register.
	c.SetClipboard("xy", false)
	press(keyLeftShift)
	tap(keyInsert)
	release(keyLeftShift)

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
