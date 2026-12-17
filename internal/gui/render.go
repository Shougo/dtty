package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/glview"
)

// glCacheDir is where glr keeps the compiled shader program:
// $XDG_CACHE_HOME/dtty (~/.cache/dtty). "" (no cache) if there is no
// home.
func glCacheDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "dtty")
}

func (a *App) dpi() float64 {
	s := float64(C.SDL_GetWindowDisplayScale(a.win))
	if s <= 0 {
		s = 1
	}
	return 96 * s
}

// loadFonts loads the font set for the window's display scale. The atlas
// is emptied and every row is repainted.
func (a *App) loadFonts() error {
	return a.loadFontsAt(a.dpi())
}

// loadFontsAt loads the font set for dpi, which may be set before the
// window exists.
func (a *App) loadFontsAt(dpi float64) error {
	f, err := font.NewSet(a.opt.Font, a.opt.FontWide, dpi, a.opt.Linespace)
	if err != nil {
		return err
	}
	a.setFonts(f, dpi)
	return nil
}

// setFonts replaces the font set with f, loaded for dpi.
func (a *App) setFonts(f *font.Set, dpi float64) {
	a.fontDPI = dpi
	a.u.SetFonts(f)
	if a.view != nil {
		a.view.ResetAtlas()
	}
}

// windowSize returns the window size in logical units that holds the
// grid, for the pixel density d.
func (a *App) windowSize(d float64) (w, h int) {
	f := a.u.Fonts()
	w = int(math.Ceil(float64(a.opt.Cols*f.CellW) / d))
	h = int(math.Ceil(float64(a.opt.Rows*f.CellH) / d))
	return w, h
}

// show sizes the window for the grid, if it was created with another
// size, and makes it visible.
func (a *App) show() {
	w, h := a.windowSize(float64(C.dtty_pixel_density(a.win)))
	var cw, ch C.int
	C.SDL_GetWindowSize(a.win, &cw, &ch)
	if int(cw) != w || int(ch) != h {
		C.SDL_SetWindowSize(a.win, C.int(w), C.int(h))
		a.mark(fmt.Sprintf("window resized from %dx%d to %dx%d before showing", cw, ch, w, h))
	}
	C.SDL_ShowWindow(a.win)
	a.mark("window shown")
	a.updatePixelSize()
	a.u.TerminalChanged()
	a.u.Present()
	a.u.RefreshAfterResize()
}

// updatePixelSize reads the drawable size and fits the grid, the
// terminal and the pty to it.
func (a *App) updatePixelSize() {
	var w, h C.int
	C.SDL_GetWindowSizeInPixels(a.win, &w, &h)
	a.u.Resize(int(w), int(h))
}

// PaintDirty implements ui.Platform: it repaints the changed rows into
// the screen texture.
func (a *App) PaintDirty() {
	if st := a.u.Stats(); st != nil {
		defer st.Paint.Since(time.Now())
	}
	w, h := a.u.PixelSize()
	a.view.PaintDirty(a.u.Screen(), a.u.Fonts(), w, h)
}

// Present implements ui.Platform: it draws the screen texture, images,
// cursor and overlays and presents the frame. It must not touch the
// terminal.
func (a *App) Present() {
	if st := a.u.Stats(); st != nil {
		defer st.Present.Since(time.Now())
	}
	w, h := a.u.PixelSize()
	area, candidateX, ok := a.view.Draw(a.u.Screen(), a.u.Fonts(), w, h, glview.Overlay{
		CursorShown: a.u.CursorShown(),
		Focused:     a.u.Focused(),
		Preedit:     a.u.Preedit(),
		Toast:       a.u.Toast(),
	})
	if !ok {
		return
	}
	a.setIMEArea(area, candidateX)
	C.SDL_GL_SwapWindow(a.win)
	if !a.presented {
		a.presented = true
		a.mark("first frame presented")
	}
	if a.u.GotOutput() && !a.presentedOutput {
		a.presentedOutput = true
		a.mark("first frame with program output presented")
	}
}
