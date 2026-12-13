// Package gui is dtty's window: SDL3 for the window and input, package
// glr for drawing with OpenGL 3.3 (Mesa's llvmpipe where there is no
// GPU), package vt for the terminal state and package paint for what to
// draw.
//
// The window, input method and drawing code are ported from ng
// (github.com/Shougo/ng, internal/gui); ng's Neovim connection is replaced
// by a pty and libghostty-vt.
package gui

/*
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/feed"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/glr"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/pty"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/vt"
)

// Options configure Run.
type Options struct {
	Cols, Rows int
	// Font is a font list in the 'guifont' form ng uses:
	// "Family One,Family Two:h11".
	Font string
	// FontWide is a font list for double-width characters, tried before
	// Font, in the same form ('guifontwide' in ng); "" for none.
	FontWide string
	// Linespace is extra pixels between rows.
	Linespace int
	// Colors are the default colors.
	Colors vt.Colors
	// CursorText is the color of the text under a block cursor, or nil
	// for the cell's background color.
	CursorText *screen.Color
	// CursorStyle is the default cursor shape, or nil for a block.
	CursorStyle *screen.CursorShape
	// CursorBlink is whether the cursor may blink. When true it blinks
	// unless a program asks for a steady one (DECSCUSR); when false it
	// never blinks, whatever programs ask.
	CursorBlink bool
	// Selection are the colors of selected text.
	Selection vt.SelectionColors
	// CopyOnSelect is where a mouse selection is copied.
	CopyOnSelect CopyOnSelect
	// HidePointerWhileTyping hides the mouse pointer when a key is typed,
	// until the mouse is used again.
	HidePointerWhileTyping bool
	// Link configures links under the mouse pointer.
	Link LinkOptions
	// Command is the program to run, with its arguments.
	Command []string
	// TermName is $TERM for the program.
	TermName string
	// Scrollback is the maximum number of scrollback lines.
	Scrollback uint
	// Trace receives a log of startup steps, or nil.
	Trace io.Writer
	// Start is when the process started, for the trace.
	Start time.Time
	// Stats receives, when dtty exits, counts of the work done (bytes
	// of output, time spent parsing, copying cells, painting and
	// presenting, cgo calls), or nil.
	Stats io.Writer
	// AppID is the Wayland app_id and X11 WM_CLASS; "" for "dtty".
	AppID string
}

// App is the running terminal window. Everything is owned by the main
// thread, except the terminal, which the pty reader also writes to (see
// termMu).
type App struct {
	opt Options

	cmd    *exec.Cmd
	master *os.File
	exited chan struct{}

	// termMu guards term (and the stats of its writes). The pty reader
	// (or its parser goroutine, see readOutput) takes it to feed output
	// to the terminal; the main thread holds
	// it all the time except while it waits for events (waitEvent), so
	// the program's output is parsed while the main thread sleeps, on
	// another core, as Ghostty does with its IO thread.
	termMu sync.Mutex
	// closed is set, under termMu, once the terminal is closed: the
	// reader stops instead of writing to it.
	closed bool
	// outputPending is set by the reader after it fed output and cleared
	// by the main thread when it takes it; the reader sends a wake event
	// only when it sets it, not for every read.
	outputPending atomic.Bool

	term *vt.Terminal
	scr  *screen.Screen

	win *C.SDL_Window
	glc C.SDL_GLContext
	// gl draws the window (see render.go).
	gl        *glr.Renderer
	screenTex *glr.Texture
	atlasTex  *glr.Texture
	packer    *atlas.Packer
	glyphs    map[*font.Glyph]rect
	upload    []byte
	// textTex is the text in layered mode (see paintDirty), when
	// screenTex holds only the backgrounds.
	textTex *glr.Texture
	layered bool

	fonts      *font.Set
	pixW, pixH int
	focused    bool
	drawn      bool // painted since the last present
	preedit    paint.Preedit
	imeArea    [5]int      // last area sent to SDL_SetTextInputArea
	refreshAt  []time.Time // when to repaint again after a size change
	presented  bool
	// gotOutput and presentedOutput are for the trace: the program has
	// written, and a frame with its output has been presented.
	gotOutput       bool
	presentedOutput bool
	// fontDPI is the DPI the fonts were loaded for.
	fontDPI float64

	mouse mouseState
	// toast is a message shown over the window until toastUntil.
	toast      string
	toastUntil time.Time
	// blinkOff is set while a blinking cursor is in its hidden phase;
	// blinkAt is when it next changes (zero: not blinking).
	blinkOff bool
	blinkAt  time.Time
	// passwordAt is when to look at the pty's mode again for password
	// input, until passwordUntil (see watchPassword).
	passwordAt    time.Time
	passwordUntil time.Time

	// pending is a key press waiting for its text (SDL_EVENT_TEXT_INPUT),
	// to be encoded together.
	pending *vt.KeyEvent
	// inputAt is when input was last sent to the program (see coalesce).
	inputAt time.Time
	// suppressText drops the next text event: the key press was already
	// sent (a Ctrl or Alt chord).
	suppressText bool

	// imageTex are the textures of the images on screen; imageGen is the
	// screen.ImageGen they were last checked against.
	imageTex map[*screen.Bitmap]*glr.Texture
	imageGen uint64
	// animAt is when the next frame of an animated image is due.
	animAt time.Time

	trace      io.Writer
	traceStart time.Time
	stats      *stats // nil unless Options.Stats is set

	// termDirty is set when output was fed to the terminal and the
	// screen has not been synced from it yet. The sync and paint wait
	// until the frame is presented (see drain), so that output arriving
	// in many pieces within one frame is copied and painted once.
	termDirty bool
}

// mark writes a startup step to the trace.
func (a *App) mark(what string) {
	if a.trace != nil {
		ms := float64(time.Since(a.traceStart).Microseconds()) / 1000
		fmt.Fprintf(a.trace, "%10.3f %s\n", ms, what)
	}
}

// ptyWriter writes to the pty, ignoring errors: the program may have
// exited, which the reader notices.
type ptyWriter struct{ f *os.File }

func (w ptyWriter) Write(p []byte) (int, error) {
	w.f.Write(p)
	return len(p), nil
}

// Run starts the program on a pty, opens the window and runs until the
// program exits or the window is closed. It must be called from the main
// goroutine.
func Run(opt Options) error {
	a := &App{
		opt:        opt,
		glyphs:     map[*font.Glyph]rect{},
		imageTex:   map[*screen.Bitmap]*glr.Texture{},
		focused:    true,
		exited:     make(chan struct{}),
		trace:      opt.Trace,
		traceStart: opt.Start,
	}
	a.mouse.reported = map[vt.MouseButton]bool{}
	// The main thread holds termMu except while waiting; it is released
	// last, after the terminal is closed. The reader, which starts below,
	// waits for it until the first wait for events.
	a.termMu.Lock()
	defer func() {
		a.closed = true
		a.termMu.Unlock()
	}()
	if a.traceStart.IsZero() {
		a.traceStart = time.Now()
	}
	skipDrircScan()
	if opt.Stats != nil {
		a.stats = newStats()
		defer a.stats.report(opt.Stats)
	}
	// The program starts first, in parallel with fontconfig and SDL: a
	// shell reads its startup files while the window is being created. It
	// gets the real size once the window has one.
	if err := a.startProgram(); err != nil {
		return err
	}
	defer a.stopProgram()
	go font.Warmup()

	var err error
	a.term, err = vt.New(vt.Options{
		Cols: opt.Cols, Rows: opt.Rows,
		Out:         ptyWriter{a.master},
		TermName:    opt.TermName,
		Scrollback:  opt.Scrollback,
		Colors:      opt.Colors,
		CursorStyle: opt.CursorStyle,
		CursorBlink: &opt.CursorBlink,
		Selection:   opt.Selection,
	})
	if err != nil {
		return err
	}
	defer a.term.Close()
	a.scr = screen.New(opt.Cols, opt.Rows)
	if opt.CursorText != nil {
		a.scr.CursorText, a.scr.HasCursorText = *opt.CursorText, true
	}

	appID := "dtty"
	if opt.AppID != "" {
		appID = opt.AppID
	}
	cAppID := C.CString(appID)
	ok := C.dtty_init(cAppID)
	C.free(unsafe.Pointer(cAppID))
	if !ok {
		return sdlError("SDL_Init")
	}
	defer C.SDL_Quit()
	a.mark("sdl initialized (video driver " + C.GoString(C.SDL_GetCurrentVideoDriver()) + ")")

	// The window is created at its real size, so the fonts must be
	// loaded first: a window created at a placeholder size and resized
	// before it was shown was first presented at the placeholder size on
	// Wayland. They are loaded on another thread while this one starts
	// OpenGL, which is the slowest step, so neither waits for the other.
	// The scale is guessed from the displays; if the window turns out to
	// have another, the fonts are loaded again.
	var guessScale, guessDensity C.float
	C.dtty_guess_scale(&guessScale, &guessDensity)
	type loaded struct {
		set *font.Set
		err error
	}
	fontDPI := 96 * float64(guessScale)
	fontsDone := make(chan loaded, 1)
	go func() {
		f, err := font.NewSet(opt.Font, opt.FontWide, fontDPI, opt.Linespace)
		fontsDone <- loaded{f, err}
	}()
	if !C.dtty_preload_gl() {
		return sdlError("SDL_GL_LoadLibrary")
	}
	defer C.SDL_GL_UnloadLibrary()
	a.mark("opengl library loaded")
	fl := <-fontsDone
	if fl.err != nil {
		return fl.err
	}
	a.packer = atlas.NewPacker(atlasSize, atlasSize)
	a.setFonts(fl.set, fontDPI)
	a.mark("fonts loaded (" + a.fonts.Describe() + ")")

	w, h := a.windowSize(float64(guessDensity))
	title := C.CString("dtty")
	a.win = C.dtty_create_window(title, C.int(w), C.int(h))
	C.free(unsafe.Pointer(title))
	if a.win == nil {
		return sdlError("SDL_CreateWindow")
	}
	defer C.SDL_DestroyWindow(a.win)
	a.mark(fmt.Sprintf("window created (%dx%d, scale %.2f, density %.2f)", w, h, float64(guessScale), float64(guessDensity)))
	if a.glc = C.dtty_gl_context(a.win); a.glc == nil {
		return sdlError("SDL_GL_CreateContext (OpenGL 3.3 core)")
	}
	defer C.SDL_GL_DestroyContext(a.glc)
	a.mark("opengl context created")
	if a.gl, err = glr.New(C.dtty_gl_getproc(), glCacheDir()); err != nil {
		return err
	}
	defer a.forgetImageTextures()
	if a.atlasTex = a.gl.NewTexture(atlasSize, atlasSize, false, nil); a.atlasTex == nil {
		return errors.New("glr: cannot make the glyph atlas texture")
	}
	a.mark("renderer created (" + a.gl.Info + ")")

	if dpi := a.dpi(); dpi != a.fontDPI {
		if err := a.loadFontsAt(dpi); err != nil {
			return err
		}
		a.mark(fmt.Sprintf("fonts loaded again for the window's scale %.2f (guessed %.2f)", dpi/96, float64(guessScale)))
	}
	a.show()
	C.SDL_StartTextInput(a.win)
	return a.loop()
}

// startProgram starts the command on a new pty and the goroutines that
// read its output and wait for it.
func (a *App) startProgram() error {
	if len(a.opt.Command) == 0 {
		return errors.New("no command to run")
	}
	cmd := exec.Command(a.opt.Command[0], a.opt.Command[1:]...)
	cmd.Env = append(childEnv(), "TERM="+a.opt.TermName, "COLORTERM=truecolor",
		"TERM_PROGRAM=dtty")
	master, err := pty.Start(cmd, pty.Size{Cols: a.opt.Cols, Rows: a.opt.Rows})
	if err != nil {
		return fmt.Errorf("start %s: %w", a.opt.Command[0], err)
	}
	a.cmd, a.master = cmd, master
	a.mark("program started")
	go a.readOutput()
	return nil
}

// ptyChunk is about the most a pty returns per read.
const ptyChunk = 4096

// ptyAvailable returns how many bytes can be read from fd without
// waiting (FIONREAD), or 0 when it cannot tell.
func ptyAvailable(fd uintptr) int {
	var n int32
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCINQ, uintptr(unsafe.Pointer(&n)))
	if e != 0 {
		return 0
	}
	return int(n)
}

// readOutput feeds the program's output to the terminal as it comes,
// and wakes the main thread to show it. Reading and parsing run on two
// goroutines during a flood (see feed), so the pty keeps being read
// while the terminal parses, and while the main thread holds termMu
// (handling events, painting). When the parser falls behind, the reader
// waits, and so does the program once the pty is full, instead of
// filling memory.
func (a *App) readOutput() {
	fd := a.master.Fd()
	read := func(buf []byte) (int, bool, error) {
		n, err := a.master.Read(buf)
		// Take what else is already waiting in the pty: one lock and one
		// wake for many small reads. The bench read 1.1 KB at a time on
		// average, 740000 times.
		for err == nil && n < len(buf)-ptyChunk && ptyAvailable(fd) > 0 {
			var m int
			m, err = a.master.Read(buf[n:])
			n += m
		}
		// The loop stops on a full buffer or on an empty pty.
		return n, n < len(buf)-ptyChunk, err
	}
	write := func(p []byte) bool {
		a.termMu.Lock()
		if a.closed {
			a.termMu.Unlock()
			return true
		}
		if a.stats != nil {
			t := time.Now()
			a.term.Write(p)
			a.stats.write.since(t)
			a.stats.output(len(p))
		} else {
			a.term.Write(p)
		}
		a.termMu.Unlock()
		if !a.outputPending.Swap(true) {
			wake()
		}
		return false
	}
	var counts *feed.Counts
	if a.stats != nil {
		counts = &a.stats.feed
	}
	if err := feed.Run(read, write, counts); err != nil {
		// EIO once the program and everything it started have closed
		// the pty.
		close(a.exited)
		wake()
	}
}

// stopProgram ends the program if it is still running (the window was
// closed) and reaps it.
func (a *App) stopProgram() {
	if a.cmd == nil || a.cmd.Process == nil {
		return
	}
	select {
	case <-a.exited:
	default:
		// As other terminals do: hang up the program's session.
		syscall.Kill(-a.cmd.Process.Pid, syscall.SIGHUP)
	}
	a.master.Close()
	a.cmd.Wait()
}

// Frame coalescing, as in ng: after output arrives, wait until the
// program has been quiet for quietMs before presenting, but never longer
// than maxDelay (one 60 Hz frame), so that one change written in several
// pieces is shown once.
const (
	quietMs  = 4
	maxDelay = 16 * time.Millisecond
	// inputEcho is how long after input output is taken as its answer
	// and presented without coalescing.
	inputEcho = 50 * time.Millisecond
)

func (a *App) loop() error {
	var ev C.SDL_Event
	for {
		a.timers()
		got := a.wait(&ev)
		evp := &ev
		if !got {
			evp = nil
		}
		present, closed := a.drain(evp)
		if closed {
			return nil
		}
		if a.drawn {
			p, closed := a.coalesce(&ev)
			if closed {
				return nil
			}
			present = present || p
		}
		if a.drawn || present {
			a.drawn = false
			a.present()
		}
	}
}

// cursorBlinkInterval is how long a blinking cursor stays shown, then
// hidden (Ghostty and GTK use 600 ms).
const cursorBlinkInterval = 600 * time.Millisecond

// timers runs what is due: repaints after a size change (see
// refreshAfterResize), selection autoscroll, cursor blinking, the
// frames of animated images and the end of a toast.
func (a *App) timers() {
	now := time.Now()
	present := false
	if len(a.refreshAt) > 0 && !now.Before(a.refreshAt[0]) {
		for len(a.refreshAt) > 0 && !now.Before(a.refreshAt[0]) {
			a.refreshAt = a.refreshAt[1:]
		}
		a.scr.MarkAllDirty()
		a.paintDirty()
		present = true
	}
	if due(a.mouse.autoscrollAt, now) {
		a.autoscroll()
		present = true
	}
	if due(a.blinkAt, now) {
		a.blinkOff = !a.blinkOff
		a.blinkAt = now.Add(cursorBlinkInterval)
		present = true
	}
	if due(a.passwordAt, now) {
		a.passwordAt = time.Time{}
		if now.Before(a.passwordUntil) {
			a.passwordAt = now.Add(passwordPoll)
		}
		if a.checkPassword() {
			present = true
		}
	}
	if due(a.animAt, now) {
		a.animAt = time.Time{}
		a.terminalChanged() // animates, then copies the new frames
		present = true
	}
	if due(a.toastUntil, now) {
		a.toast, a.toastUntil = "", time.Time{}
		present = true
	}
	if present {
		a.drawn = false
		a.present()
	}
}

// due reports whether the timer t is set and has expired.
func due(t, now time.Time) bool { return !t.IsZero() && !now.Before(t) }

// nextTimer returns the earliest pending timer, or false for none.
func (a *App) nextTimer() (time.Time, bool) {
	var next time.Time
	for _, t := range []time.Time{a.mouse.autoscrollAt, a.blinkAt, a.toastUntil, a.animAt, a.passwordAt} {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if len(a.refreshAt) > 0 && (next.IsZero() || a.refreshAt[0].Before(next)) {
		next = a.refreshAt[0]
	}
	return next, !next.IsZero()
}

// wait waits for the next event into ev, or until the next timer is due
// (false).
func (a *App) wait(ev *C.SDL_Event) bool {
	if next, ok := a.nextTimer(); ok {
		ms := max(1, int(time.Until(next)/time.Millisecond)+1)
		return a.waitEvent(ev, ms)
	}
	return a.waitEvent(ev, -1)
}

// updateBlink starts or stops the cursor blinking. A blinking cursor
// blinks only in a focused window; input restarts it in its shown phase
// (see resetBlink).
func (a *App) updateBlink() {
	c := a.scr.Cursor
	if !a.opt.CursorBlink || !c.Blink || !c.Visible || !a.focused || a.scr.PasswordInput {
		if a.blinkOff {
			a.blinkOff = false
			a.drawn = true
		}
		a.blinkAt = time.Time{}
		return
	}
	if a.blinkAt.IsZero() {
		a.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// passwordPoll is how often the pty's mode is read while watching for
// password input (Ghostty reads it every 200 ms, all the time).
const passwordPoll = 200 * time.Millisecond

// passwordWatch is how long after the last output or input the pty's
// mode is still read. A program changes the mode around its output (the
// prompt) or the user's input (the Enter that ends the password), so an
// idle terminal need not wake up for it.
const passwordWatch = 2 * time.Second

// watchPassword looks at the pty's mode now, and again every
// passwordPoll for passwordWatch. It is called on output and input.
func (a *App) watchPassword() {
	if a.checkPassword() {
		a.drawn = true
	}
	now := time.Now()
	a.passwordUntil = now.Add(passwordWatch)
	if a.passwordAt.IsZero() {
		a.passwordAt = now.Add(passwordPoll)
	}
}

// checkPassword updates the padlock cursor from the pty's mode and
// reports whether it changed.
func (a *App) checkPassword() bool {
	on := a.master != nil && pty.PasswordInput(a.master)
	if on == a.scr.PasswordInput {
		return false
	}
	a.scr.PasswordInput = on
	a.updateBlink()
	return true
}

// resetBlink shows the cursor again and restarts its blinking, so that
// it stays visible while the user types or the cursor moves.
func (a *App) resetBlink() {
	if a.blinkOff {
		a.blinkOff = false
		a.drawn = true
	}
	if !a.blinkAt.IsZero() {
		a.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// coalesce handles the events that follow a paint within quietMs of each
// other, for at most maxDelay, so that they are presented together.
//
// Output soon after input (echo, an editor's answer to a key) is
// presented at once instead: under ntw the wait made a typed character
// appear 6 ms later (7.9 ms against 1.8 ms from the key press), as the
// key's release, arriving within the wait, started it again.
//
// It waits without termMu, which the reader needs for every piece of
// output: a wake event only says that output was fed, and taking termMu
// for it made the main thread spin against the reader (5 to 6 % of the
// CPU time with many small writes, as the sgr and cursor benches had).
// termMu is taken only to handle other events.
func (a *App) coalesce(ev *C.SDL_Event) (present, closed bool) {
	if time.Since(a.inputAt) < inputEcho {
		return false, false
	}
	wakeType := uint32(C.dtty_get_wake_type())
	deadline := time.Now().Add(maxDelay)
	a.termMu.Unlock()
	defer a.termMu.Lock()
	for time.Now().Before(deadline) && waitSDL(ev, quietMs) {
		if eventType(ev) == wakeType {
			if a.takeOutput() {
				return present, true
			}
			continue
		}
		a.termMu.Lock()
		p, closed := a.drain(ev)
		a.termMu.Unlock()
		if closed {
			return present, true
		}
		present = present || p
	}
	return present, false
}

// drain handles ev and every other pending event, then feeds the
// program's output to the terminal and paints what changed. It reports
// whether the window must be presented again, and whether dtty must exit.
func (a *App) drain(ev *C.SDL_Event) (present, closed bool) {
	wakeType := uint32(C.dtty_get_wake_type())
	for ev != nil {
		e := flatten(ev)
		if e.typ == C.SDL_EVENT_QUIT || e.typ == C.SDL_EVENT_WINDOW_CLOSE_REQUESTED {
			return false, true
		}
		if e.typ != wakeType {
			// Input and window events see the screen as the terminal
			// has it now.
			if a.termDirty {
				a.terminalChanged()
			}
			if a.handle(e) {
				present = true
			}
		}
		if C.dtty_poll(ev) == 0 {
			break
		}
	}
	return present, a.takeOutput()
}

// takeOutput notes output the reader fed since the last call, to be
// synced and painted by present, and reports whether the program has
// exited. It does not touch the terminal, so termMu need not be held.
func (a *App) takeOutput() (closed bool) {
	fed := a.outputPending.Swap(false)
	if fed && !a.gotOutput {
		a.gotOutput = true
		a.mark("first program output")
	}
	if !fed {
		select {
		case <-a.exited:
			return true
		default:
		}
	}
	if fed {
		// Synced and painted by present, once for the whole frame:
		// syncing here, after every read from the pty, painted a
		// scrolling screen several times per frame shown.
		a.termDirty = true
		a.drawn = true
	}
	return false
}

// waitEvent waits for an event into ev, for at most ms milliseconds
// (-1: no limit), and reports whether one came. The reader can feed the
// terminal meanwhile.
func (a *App) waitEvent(ev *C.SDL_Event, ms int) bool {
	a.termMu.Unlock()
	got := waitSDL(ev, ms)
	a.termMu.Lock()
	return got
}

// waitSDL waits for an event into ev, for at most ms milliseconds (-1:
// no limit), and reports whether one came.
func waitSDL(ev *C.SDL_Event, ms int) bool {
	if ms < 0 {
		return C.dtty_wait(ev) != 0
	}
	return C.dtty_wait_timeout(ev, C.int(ms)) != 0
}

// terminalChanged copies the terminal state into the screen, paints the
// rows that changed and applies the title.
func (a *App) terminalChanged() {
	a.termDirty = false
	oldCursor := a.scr.Cursor
	a.animate()
	var t time.Time
	if a.stats != nil {
		t = time.Now()
	}
	changed, err := a.term.Sync(a.scr)
	if a.stats != nil {
		a.stats.sync.since(t)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		return
	}
	if c := a.scr.Cursor; c.Row != oldCursor.Row || c.Col != oldCursor.Col {
		a.resetBlink()
	}
	a.watchPassword()
	a.updateBlink()
	// The text under the pointer may have changed (scrolled, rewritten):
	// look for a link there again, as Alacritty does after each update.
	if a.findLink() {
		changed = true
	}
	a.updateTitle()
	// A bell, or a program that started waiting for the user (OSC 7501
	// blocked, done or error), asks the window manager for attention.
	bell, attention := a.term.TakeBell(), a.term.TakeAttention()
	if (bell || attention) && !a.focused {
		// Urgency on X11, xdg-activation on Wayland.
		C.SDL_FlashWindow(a.win, C.SDL_FLASH_UNTIL_FOCUSED)
	}
	if changed {
		// Painting reads only a.scr: the reader may parse meanwhile.
		a.withoutTerm(a.paintDirty)
		a.drawn = true
	}
}

// withoutTerm runs f with termMu released, so that the reader can feed
// the terminal meanwhile. f must not touch a.term. Holding termMu while
// painting and presenting made the reader wait for 19 % of a bench run.
func (a *App) withoutTerm(f func()) {
	a.termMu.Unlock()
	defer a.termMu.Lock()
	f()
}

// updateTitle sets the window title if the program changed it or its
// status records changed.
func (a *App) updateTitle() {
	if title, ok := a.term.TakeTitle(); ok {
		t := C.CString(title)
		C.SDL_SetWindowTitle(a.win, t)
		C.free(unsafe.Pointer(t))
	}
}
