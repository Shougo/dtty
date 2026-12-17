// Package gui is dtty's window: SDL3 for the window, input, the input
// method and the clipboard, and package glr for drawing with OpenGL 3.3
// (Mesa's llvmpipe where there is no GPU). It is the ui.Platform of a
// ui.UI, which decides what input does and what to draw (package paint);
// the program and its terminal are in package session.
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
	"unsafe"

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/glr"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
)

// Options configure Run.
type Options struct {
	ui.Options
	// AppID is the Wayland app_id and X11 WM_CLASS; "" for "dtty".
	AppID string
}

// App is the window: it is the ui.Platform of the UI that runs in it.
// Everything is owned by the main thread.
type App struct {
	opt Options
	u   *ui.UI
	// ev is the SDL event that Wait and Poll fill in. It is allocated on
	// its own: cgo refuses a pointer into App, which holds Go pointers.
	ev *C.SDL_Event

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

	imeArea   [5]int // last area sent to SDL_SetTextInputArea
	presented bool
	// presentedOutput is for the trace: a frame with the program's
	// output has been presented.
	presentedOutput bool
	// fontDPI is the DPI the fonts were loaded for.
	fontDPI float64

	// imageTex are the textures of the images on screen; imageGen is the
	// screen.ImageGen they were last checked against.
	imageTex map[*screen.Bitmap]*glr.Texture
	imageGen uint64
}

// mark writes a startup step to the trace.
func (a *App) mark(what string) { a.u.Mark(what) }

// Run starts the program on a pty, opens the window and runs until the
// program exits or the window is closed. It must be called from the main
// goroutine.
func Run(opt Options) error {
	a := &App{
		opt:      opt,
		ev:       new(C.SDL_Event),
		glyphs:   map[*font.Glyph]rect{},
		imageTex: map[*screen.Bitmap]*glr.Texture{},
	}
	skipDrircScan()
	// The program starts first, in parallel with fontconfig and SDL: a
	// shell reads its startup files while the window is being created. It
	// gets the real size once the window has one. The UI holds the
	// session's lock except while it waits; it is released last, after
	// the terminal is closed.
	u, err := ui.New(opt.Options, ui.Hooks{Wake: wake, Env: childEnv()})
	if err != nil {
		return err
	}
	defer u.Close()
	a.u = u
	u.Attach(a)
	go font.Warmup()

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
	a.mark("fonts loaded (" + a.u.Fonts().Describe() + ")")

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
	return u.Run()
}

// waitSDL waits for an event into ev, for at most ms milliseconds (-1:
// no limit), and reports whether one came.
func waitSDL(ev *C.SDL_Event, ms int) bool {
	if ms < 0 {
		return C.dtty_wait(ev) != 0
	}
	return C.dtty_wait_timeout(ev, C.int(ms)) != 0
}

// Wait implements ui.Platform. The event is a.ev, until the next Wait
// or Poll.
func (a *App) Wait(ms int) (ui.Event, bool) {
	if !waitSDL(a.ev, ms) {
		return nil, false
	}
	return a.ev, true
}

// Poll implements ui.Platform.
func (a *App) Poll() (ui.Event, bool) {
	if C.dtty_poll(a.ev) == 0 {
		return nil, false
	}
	return a.ev, true
}

// Kind implements ui.Platform.
func (a *App) Kind(ev ui.Event) ui.EventKind {
	switch t := eventType(ev.(*C.SDL_Event)); t {
	case uint32(C.dtty_get_wake_type()):
		return ui.EventWake
	case C.SDL_EVENT_QUIT, C.SDL_EVENT_WINDOW_CLOSE_REQUESTED:
		return ui.EventQuit
	}
	return ui.EventOther
}

// Handle implements ui.Platform.
func (a *App) Handle(ev ui.Event) bool {
	return a.handle(flatten(ev.(*C.SDL_Event)))
}

// SetTitle implements ui.Platform.
func (a *App) SetTitle(title string) {
	t := C.CString(title)
	C.SDL_SetWindowTitle(a.win, t)
	C.free(unsafe.Pointer(t))
}

// Attention implements ui.Platform: urgency on X11, xdg-activation on
// Wayland.
func (a *App) Attention() {
	C.SDL_FlashWindow(a.win, C.SDL_FLASH_UNTIL_FOCUSED)
}

// ClipboardText implements ui.Platform.
func (a *App) ClipboardText(primary bool) (string, bool) {
	var p *C.char
	if primary {
		p = C.dtty_primary_selection_text()
	} else {
		p = C.dtty_clipboard_text()
	}
	if p == nil {
		return "", false
	}
	text := C.GoString(p)
	C.SDL_free(unsafe.Pointer(p))
	return text, true
}

// SetClipboard implements ui.Platform.
func (a *App) SetClipboard(text string, primary bool) bool {
	ct := C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	return bool(C.dtty_set_clipboard_text(ct, C.bool(primary)))
}

// SetPointer implements ui.Platform.
func (a *App) SetPointer(p ui.Pointer) { C.dtty_set_pointer(C.int(p)) }

// ShowPointer implements ui.Platform.
func (a *App) ShowPointer(show bool) {
	if show {
		C.SDL_ShowCursor()
	} else {
		C.SDL_HideCursor()
	}
}

// Mods implements ui.Platform.
func (a *App) Mods() vt.Mods { return mods(uint16(C.SDL_GetModState())) }
