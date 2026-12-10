// Package gui is dtty's window: SDL3 for the window, input and drawing
// (with SDL_Renderer, so it runs on OpenGL, Vulkan or SDL's software
// renderer under xrdp), package vt for the terminal state and package
// paint for what to draw.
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
	"syscall"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/font"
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
}

// App is the running terminal window. Everything is owned by the main
// thread, except the output channel filled by the pty reader.
type App struct {
	opt Options

	cmd    *exec.Cmd
	master *os.File
	output chan []byte // program output, from the reader goroutine
	exited chan struct{}

	term *vt.Terminal
	scr  *screen.Screen

	win       *C.SDL_Window
	ren       *C.SDL_Renderer
	screenTex *C.SDL_Texture
	texW      int
	texH      int
	atlasTex  *C.SDL_Texture
	packer    *atlas.Packer
	glyphs    map[*font.Glyph]rect
	upload    []byte
	verts     []C.SDL_Vertex
	idx       []C.int

	fonts      *font.Set
	pixW, pixH int
	focused    bool
	drawn      bool // painted since the last present
	preedit    paint.Preedit
	imeArea    [5]int      // last area sent to SDL_SetTextInputArea
	refreshAt  []time.Time // when to repaint again after a size change
	presented  bool

	// pending is a key press waiting for its text (SDL_EVENT_TEXT_INPUT),
	// to be encoded together.
	pending *vt.KeyEvent
	// suppressText drops the next text event: the key press was already
	// sent (a Ctrl or Alt chord).
	suppressText bool

	trace      io.Writer
	traceStart time.Time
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
		focused:    true,
		output:     make(chan []byte, 16),
		exited:     make(chan struct{}),
		trace:      opt.Trace,
		traceStart: opt.Start,
	}
	if a.traceStart.IsZero() {
		a.traceStart = time.Now()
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
	})
	if err != nil {
		return err
	}
	defer a.term.Close()
	a.scr = screen.New(opt.Cols, opt.Rows)
	if opt.CursorText != nil {
		a.scr.CursorText, a.scr.HasCursorText = *opt.CursorText, true
	}

	if !C.dtty_init() {
		return sdlError("SDL_Init")
	}
	defer C.SDL_Quit()
	a.mark("sdl initialized (video driver " + C.GoString(C.SDL_GetCurrentVideoDriver()) + ")")

	title := C.CString("dtty")
	a.win = C.dtty_create_window(title, 800, 600)
	C.free(unsafe.Pointer(title))
	if a.win == nil {
		return sdlError("SDL_CreateWindow")
	}
	defer C.SDL_DestroyWindow(a.win)
	a.ren = C.SDL_CreateRenderer(a.win, nil)
	if a.ren == nil {
		return sdlError("SDL_CreateRenderer")
	}
	defer C.SDL_DestroyRenderer(a.ren)
	if a.atlasTex = C.dtty_create_texture(a.ren, C.SDL_TEXTUREACCESS_STATIC, atlasSize, atlasSize); a.atlasTex == nil {
		return sdlError("atlas texture")
	}
	a.packer = atlas.NewPacker(atlasSize, atlasSize)
	a.mark("renderer created (" + C.GoString(C.SDL_GetRendererName(a.ren)) + ")")

	if err := a.loadFonts(); err != nil {
		return err
	}
	a.mark("fonts loaded (" + a.fonts.Describe() + ")")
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
	cmd.Env = append(os.Environ(), "TERM="+a.opt.TermName, "COLORTERM=truecolor",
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

// readOutput passes the program's output to the main thread. The channel
// has room for a few chunks only, so a program that writes faster than
// the screen is drawn waits instead of filling memory.
func (a *App) readOutput() {
	buf := make([]byte, 64*1024)
	for {
		n, err := a.master.Read(buf)
		if n > 0 {
			a.output <- append([]byte(nil), buf[:n]...)
			wake()
		}
		if err != nil {
			// EIO once the program and everything it started have closed
			// the pty.
			close(a.exited)
			wake()
			return
		}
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

// timers repaints again after a size change; see refreshAfterResize.
func (a *App) timers() {
	if len(a.refreshAt) == 0 || time.Now().Before(a.refreshAt[0]) {
		return
	}
	for len(a.refreshAt) > 0 && !time.Now().Before(a.refreshAt[0]) {
		a.refreshAt = a.refreshAt[1:]
	}
	a.scr.MarkAllDirty()
	a.paintDirty()
	a.present()
}

// wait waits for the next event into ev, or until the next timer is due
// (false).
func (a *App) wait(ev *C.SDL_Event) bool {
	if len(a.refreshAt) > 0 {
		ms := max(1, int(time.Until(a.refreshAt[0])/time.Millisecond)+1)
		return C.dtty_wait_timeout(ev, C.int(ms)) != 0
	}
	return C.dtty_wait(ev) != 0
}

// coalesce handles the events that follow a paint within quietMs of each
// other, for at most maxDelay, so that they are presented together.
func (a *App) coalesce(ev *C.SDL_Event) (present, closed bool) {
	deadline := time.Now().Add(maxDelay)
	for time.Now().Before(deadline) && C.dtty_wait_timeout(ev, C.int(quietMs)) != 0 {
		p, closed := a.drain(ev)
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
		if e.typ != wakeType && a.handle(e) {
			present = true
		}
		if C.dtty_poll(ev) == 0 {
			break
		}
	}
	fed := false
	for {
		select {
		case data := <-a.output:
			a.term.Write(data)
			fed = true
			continue
		default:
		}
		break
	}
	if !fed {
		select {
		case <-a.exited:
			return present, true
		default:
		}
	}
	if fed {
		a.terminalChanged()
	}
	return present, false
}

// terminalChanged copies the terminal state into the screen, paints the
// rows that changed and applies the title.
func (a *App) terminalChanged() {
	changed, err := a.term.Sync(a.scr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		return
	}
	if title, ok := a.term.TakeTitle(); ok {
		t := C.CString(title)
		C.SDL_SetWindowTitle(a.win, t)
		C.free(unsafe.Pointer(t))
	}
	if a.term.TakeBell() && !a.focused {
		// Ask the window manager for attention (urgency on X11,
		// xdg-activation on Wayland).
		C.SDL_FlashWindow(a.win, C.SDL_FLASH_UNTIL_FOCUSED)
	}
	if changed {
		a.paintDirty()
		a.drawn = true
	}
}
