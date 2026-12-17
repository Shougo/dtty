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

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/glr"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

const atlasSize = 2048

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

type rect struct{ x, y, w, h int }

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
	a.resetAtlas()
}

func (a *App) resetAtlas() {
	clear(a.glyphs)
	a.packer.Reset()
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

// pixW and pixH are the size of the drawable in pixels.
func (a *App) pixW() int { w, _ := a.u.PixelSize(); return w }
func (a *App) pixH() int { _, h := a.u.PixelSize(); return h }

// ensureScreenTexture (re)creates the texture that holds the painted grid
// (in layered mode, its backgrounds). It reports whether the texture is
// new and must be painted completely.
func (a *App) ensureScreenTexture() bool {
	if a.screenTex != nil && a.screenTex.W == max(1, a.pixW()) && a.screenTex.H == max(1, a.pixH()) {
		return false
	}
	a.gl.Delete(a.screenTex)
	a.gl.Delete(a.textTex)
	a.textTex = nil
	a.screenTex = a.gl.NewTarget(max(1, a.pixW()), max(1, a.pixH()))
	return true
}

// ensureTextTexture creates the text layer of layered mode. It reports
// whether the texture is new and must be painted completely.
func (a *App) ensureTextTexture() bool {
	if a.textTex != nil {
		return false
	}
	a.textTex = a.gl.NewTarget(a.screenTex.W, a.screenTex.H)
	return true
}

// transparent clears an area of a layer texture.
var transparent = glr.Color{}

// PaintDirty implements ui.Platform: it repaints the changed rows into the screen texture.
//
// Most of the time the grid is painted into one texture, backgrounds
// and text together ("flat"). Images above the text are drawn over it
// in present. When an image goes below the text, the backgrounds and the
// text are painted into two textures instead ("layered"), so that
// present can draw images between them (see screen.ImageLayer); cells
// with the default background then stay transparent in the background
// texture, for images below the backgrounds.
func (a *App) PaintDirty() {
	if st := a.u.Stats(); st != nil {
		defer st.Paint.Since(time.Now())
	}
	if a.u.Fonts() == nil {
		return
	}
	full := a.ensureScreenTexture()
	if a.screenTex == nil {
		return
	}
	if layered := a.u.Screen().HasImagesBelowText(); layered != a.layered {
		a.layered = layered
		full = true
		if !layered && a.textTex != nil {
			a.gl.Delete(a.textTex)
			a.textTex = nil
		}
	}
	if a.layered {
		if a.ensureTextTexture() {
			full = true
		}
		if a.textTex == nil {
			a.layered = false // no texture: draw images over the text
		}
	}
	if full {
		a.u.Screen().MarkAllDirty()
	}
	rows := a.u.Screen().TakeDirty()
	gridW := a.u.Screen().Width * a.u.Fonts().CellW
	texW, texH := a.screenTex.W, a.screenTex.H
	a.gl.Target(a.screenTex, 0, 0)
	if a.layered && full {
		a.gl.Clear(0, 0, texW, texH, transparent)
	}
	if full || len(rows) == a.u.Screen().Height {
		paint.Padding(a, a.u.Screen(), a.u.Fonts(), a.pixW(), a.pixH())
	}
	for _, r := range rows {
		if !a.layered {
			paint.Row(a, a.u.Screen(), a.u.Fonts(), r)
			continue
		}
		a.gl.Clear(0, r*a.u.Fonts().CellH, gridW, a.u.Fonts().CellH, transparent)
		paint.RowBackground(a, a.u.Screen(), a.u.Fonts(), r, true)
	}
	a.flushGlyphs()
	if a.layered {
		a.gl.Target(a.textTex, 0, 0)
		if full {
			a.gl.Clear(0, 0, texW, texH, transparent)
		}
		for _, r := range rows {
			if !full {
				a.gl.Clear(0, r*a.u.Fonts().CellH, gridW, a.u.Fonts().CellH, transparent)
			}
			paint.RowText(a, a.u.Screen(), a.u.Fonts(), r)
		}
		a.flushGlyphs()
	}
	a.gl.Target(nil, a.pixW(), a.pixH())
}

// Present implements ui.Platform: it draws the screen texture, images,
// cursor and overlays and presents the frame. It must not touch the
// terminal.
func (a *App) Present() {
	if st := a.u.Stats(); st != nil {
		defer st.Present.Since(time.Now())
	}
	if a.screenTex == nil {
		return
	}
	a.dropUnusedImages()
	a.gl.Target(nil, a.pixW(), a.pixH())
	if a.layered {
		a.FillRect(0, 0, a.pixW(), a.pixH(), a.u.Screen().DefaultBG)
		paint.Images(a, a.u.Screen(), a.u.Fonts(), screen.ImageBelowBackground)
		a.blit(a.screenTex, glr.Alpha)
		paint.Images(a, a.u.Screen(), a.u.Fonts(), screen.ImageBelowText)
		a.blit(a.textTex, glr.Premultiplied)
	} else {
		a.blit(a.screenTex, glr.Replace)
	}
	paint.Images(a, a.u.Screen(), a.u.Fonts(), screen.ImageAboveText)
	if a.u.CursorShown() {
		paint.Cursor(a, a.u.Screen(), a.u.Fonts(), a.u.Focused())
	}
	area, candidateX := paint.CursorRect(a.u.Screen(), a.u.Fonts()), 0
	if pe := a.u.Preedit(); pe.Text != "" {
		area, candidateX = paint.DrawPreedit(a, a.u.Screen(), a.u.Fonts(), pe)
		candidateX -= area.X
	}
	if toast := a.u.Toast(); toast != "" {
		a.flushGlyphs() // the box goes over the cursor's glyph
		paint.Toast(a, a.u.Screen(), a.u.Fonts(), toast, a.pixW(), a.pixH())
	}
	a.flushGlyphs()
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

// blit draws a whole screen texture onto the window with blending b.
// The texture may be larger than the window while a resize is pending;
// only the window's part is drawn, at its own size.
func (a *App) blit(t *glr.Texture, b glr.Blend) {
	if t == nil {
		return
	}
	w, h := float32(min(a.pixW(), t.W)), float32(min(a.pixH(), t.H))
	a.gl.SetBlend(b)
	a.gl.Draw(t, 0, 0, w, h, 0, 0, w, h, glr.White)
	a.gl.SetBlend(glr.Alpha)
}

// FillRect implements paint.Painter.
func (a *App) FillRect(x, y, w, h int, c screen.Color) {
	a.gl.Fill(x, y, w, h, glr.RGB(uint32(c)))
}

// DrawGlyph implements paint.Painter. Glyphs are queued in glr with the
// fills around them and drawn in one call per flushGlyphs.
func (a *App) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r, ok := a.glyphs[g]
	if !ok {
		px, py, fits := a.packer.Alloc(g.W, g.H)
		if !fits {
			// Atlas full: draw what is queued, then start over.
			a.flushGlyphs()
			a.resetAtlas()
			if px, py, fits = a.packer.Alloc(g.W, g.H); !fits {
				return
			}
		}
		if g.RGBA != nil {
			a.upload = append(a.upload[:0], g.RGBA...)
		} else {
			a.upload = atlas.AlphaToRGBA(g.Pix, g.W, g.H, g.Stride, a.upload)
		}
		a.gl.Update(a.atlasTex, px, py, g.W, g.H, a.upload)
		r = rect{px, py, g.W, g.H}
		a.glyphs[g] = r
	}
	col := glr.RGB(uint32(c))
	if g.RGBA != nil {
		// A color glyph (emoji) keeps its own colors.
		col = glr.White
	}
	a.gl.Draw(a.atlasTex, float32(r.x), float32(r.y), float32(r.w), float32(r.h),
		float32(x), float32(y), float32(r.w), float32(r.h), col)
}

// flushGlyphs draws what is queued.
func (a *App) flushGlyphs() {
	a.gl.Flush()
}
