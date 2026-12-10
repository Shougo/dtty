package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"fmt"
	"math"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/pty"
	"github.com/Shougo/dtty/internal/screen"
)

const atlasSize = 2048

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
	if a.fonts != nil {
		a.fonts.Close()
	}
	a.fonts = f
	a.resetAtlas()
	a.scr.MarkAllDirty()
}

func (a *App) resetAtlas() {
	clear(a.glyphs)
	a.packer.Reset()
}

// windowSize returns the window size in logical units that holds the
// grid, for the pixel density d.
func (a *App) windowSize(d float64) (w, h int) {
	w = int(math.Ceil(float64(a.opt.Cols*a.fonts.CellW) / d))
	h = int(math.Ceil(float64(a.opt.Rows*a.fonts.CellH) / d))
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
	a.terminalChanged()
	a.present()
	a.refreshAfterResize()
}

// updatePixelSize reads the drawable size and fits the grid, the
// terminal and the pty to it.
func (a *App) updatePixelSize() {
	var w, h C.int
	C.SDL_GetWindowSizeInPixels(a.win, &w, &h)
	a.pixW, a.pixH = int(w), int(h)
	cols := max(1, a.pixW/a.fonts.CellW)
	rows := max(1, a.pixH/a.fonts.CellH)
	if err := a.term.Resize(cols, rows, a.fonts.CellW, a.fonts.CellH); err != nil {
		return
	}
	pty.SetSize(a.master, pty.Size{Cols: cols, Rows: rows,
		Width: cols * a.fonts.CellW, Height: rows * a.fonts.CellH})
	a.scr.MarkAllDirty()
}

// refreshAfterResize repaints the whole window again a few frames after
// it is shown or its size changes. ng needed this on ntw (Wayland,
// OpenGL): frames presented within about 10 ms of the first configure
// missed their lower part. Repainting at 16, 33 and 50 ms costs three
// repaints per size change.
func (a *App) refreshAfterResize() {
	now := time.Now()
	a.refreshAt = append(a.refreshAt[:0], now.Add(16*time.Millisecond),
		now.Add(33*time.Millisecond), now.Add(50*time.Millisecond))
}

// ensureScreenTexture (re)creates the texture that holds the painted grid
// (in layered mode, its backgrounds). It reports whether the texture is
// new and must be painted completely.
func (a *App) ensureScreenTexture() bool {
	if a.screenTex != nil && a.texW == a.pixW && a.texH == a.pixH {
		return false
	}
	if a.screenTex != nil {
		C.SDL_DestroyTexture(a.screenTex)
	}
	if a.textTex != nil {
		C.SDL_DestroyTexture(a.textTex)
		a.textTex = nil
	}
	a.screenTex = C.dtty_create_texture(a.ren, C.SDL_TEXTUREACCESS_TARGET, C.int(max(1, a.pixW)), C.int(max(1, a.pixH)))
	a.texW, a.texH = a.pixW, a.pixH
	return true
}

// ensureTextTexture creates the text layer of layered mode. It reports
// whether the texture is new and must be painted completely.
func (a *App) ensureTextTexture() bool {
	if a.textTex != nil {
		return false
	}
	a.textTex = C.dtty_create_texture(a.ren, C.SDL_TEXTUREACCESS_TARGET, C.int(max(1, a.texW)), C.int(max(1, a.texH)))
	return true
}

// paintDirty repaints the changed rows into the screen texture.
//
// Most of the time the grid is painted into one texture, backgrounds
// and text together ("flat"). Images above the text are drawn over it
// in present. When an image goes below the text, the backgrounds and the
// text are painted into two textures instead ("layered"), so that
// present can draw images between them (see screen.ImageLayer); cells
// with the default background then stay transparent in the background
// texture, for images below the backgrounds.
func (a *App) paintDirty() {
	if a.stats != nil {
		defer a.stats.paint.since(time.Now())
	}
	if a.fonts == nil {
		return
	}
	full := a.ensureScreenTexture()
	if a.screenTex == nil {
		return
	}
	if layered := a.scr.HasImagesBelowText(); layered != a.layered {
		a.layered = layered
		full = true
		if !layered && a.textTex != nil {
			C.SDL_DestroyTexture(a.textTex)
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
		a.scr.MarkAllDirty()
	}
	rows := a.scr.TakeDirty()
	gridW := a.scr.Width * a.fonts.CellW
	C.SDL_SetRenderTarget(a.ren, a.screenTex)
	if a.layered && full {
		C.dtty_clear(a.ren, 0, 0, C.int(a.texW), C.int(a.texH))
	}
	if full || len(rows) == a.scr.Height {
		paint.Padding(a, a.scr, a.fonts, a.pixW, a.pixH)
	}
	for _, r := range rows {
		if !a.layered {
			paint.Row(a, a.scr, a.fonts, r)
			continue
		}
		C.dtty_clear(a.ren, 0, C.int(r*a.fonts.CellH), C.int(gridW), C.int(a.fonts.CellH))
		paint.RowBackground(a, a.scr, a.fonts, r, true)
	}
	a.flushGlyphs()
	if a.layered {
		C.SDL_SetRenderTarget(a.ren, a.textTex)
		if full {
			C.dtty_clear(a.ren, 0, 0, C.int(a.texW), C.int(a.texH))
		}
		for _, r := range rows {
			if !full {
				C.dtty_clear(a.ren, 0, C.int(r*a.fonts.CellH), C.int(gridW), C.int(a.fonts.CellH))
			}
			paint.RowText(a, a.scr, a.fonts, r)
		}
		a.flushGlyphs()
	}
	C.SDL_SetRenderTarget(a.ren, nil)
}

// present shows the screen texture with the images, the cursor and the
// preedit text on top of it.
func (a *App) present() {
	if a.termDirty {
		a.terminalChanged()
		a.drawn = false // painted now, presented below
	}
	// Presenting reads only a.scr (images are copied into it), so the
	// reader may parse meanwhile.
	a.withoutTerm(a.presentScreen)
}

// presentScreen draws the screen texture, images, cursor and overlays
// and presents the frame. It must not touch a.term.
func (a *App) presentScreen() {
	if a.stats != nil {
		defer a.stats.presentPhase.since(time.Now())
	}
	if a.screenTex == nil {
		return
	}
	a.dropUnusedImages()
	if a.layered {
		a.FillRect(0, 0, a.pixW, a.pixH, a.scr.DefaultBG)
		paint.Images(a, a.scr, a.fonts, screen.ImageBelowBackground)
		C.dtty_blit_layer(a.ren, a.screenTex, C.int(a.pixW), C.int(a.pixH), false)
		paint.Images(a, a.scr, a.fonts, screen.ImageBelowText)
		C.dtty_blit_layer(a.ren, a.textTex, C.int(a.pixW), C.int(a.pixH), true)
	} else {
		C.dtty_blit(a.ren, a.screenTex, C.int(a.pixW), C.int(a.pixH))
	}
	paint.Images(a, a.scr, a.fonts, screen.ImageAboveText)
	if !a.blinkOff || a.preedit.Text != "" {
		paint.Cursor(a, a.scr, a.fonts, a.focused)
	}
	area, candidateX := paint.CursorRect(a.scr, a.fonts), 0
	if a.preedit.Text != "" {
		area, candidateX = paint.DrawPreedit(a, a.scr, a.fonts, a.preedit)
		candidateX -= area.X
	}
	if a.toast != "" {
		a.flushGlyphs() // the box goes over the cursor's glyph
		paint.Toast(a, a.scr, a.fonts, a.toast, a.pixW, a.pixH)
	}
	a.flushGlyphs()
	a.setIMEArea(area, candidateX)
	C.SDL_RenderPresent(a.ren)
	if !a.presented {
		a.presented = true
		a.mark("first frame presented")
	}
	if a.gotOutput && !a.presentedOutput {
		a.presentedOutput = true
		a.mark("first frame with program output presented")
	}
}

// FillRect implements paint.Painter.
func (a *App) FillRect(x, y, w, h int, c screen.Color) {
	C.dtty_fill(a.ren, C.int(x), C.int(y), C.int(w), C.int(h), C.Uint32(c))
}

// DrawGlyph implements paint.Painter. Glyph quads are batched and drawn
// with one SDL_RenderGeometry call per flushGlyphs.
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
		C.dtty_update(a.atlasTex, C.int(px), C.int(py), C.int(g.W), C.int(g.H),
			unsafe.Pointer(&a.upload[0]), C.int(g.W*4))
		r = rect{px, py, g.W, g.H}
		a.glyphs[g] = r
	}
	cr, cg, cb := c.RGB()
	col := C.SDL_FColor{r: C.float(cr) / 255, g: C.float(cg) / 255, b: C.float(cb) / 255, a: 1}
	if g.RGBA != nil {
		// A color glyph (emoji) keeps its own colors.
		col = C.SDL_FColor{r: 1, g: 1, b: 1, a: 1}
	}
	x0, y0 := C.float(x), C.float(y)
	x1, y1 := C.float(x+r.w), C.float(y+r.h)
	u0, v0 := C.float(r.x)/atlasSize, C.float(r.y)/atlasSize
	u1, v1 := C.float(r.x+r.w)/atlasSize, C.float(r.y+r.h)/atlasSize
	base := C.int(len(a.verts))
	a.verts = append(a.verts,
		C.SDL_Vertex{position: C.SDL_FPoint{x: x0, y: y0}, color: col, tex_coord: C.SDL_FPoint{x: u0, y: v0}},
		C.SDL_Vertex{position: C.SDL_FPoint{x: x1, y: y0}, color: col, tex_coord: C.SDL_FPoint{x: u1, y: v0}},
		C.SDL_Vertex{position: C.SDL_FPoint{x: x1, y: y1}, color: col, tex_coord: C.SDL_FPoint{x: u1, y: v1}},
		C.SDL_Vertex{position: C.SDL_FPoint{x: x0, y: y1}, color: col, tex_coord: C.SDL_FPoint{x: u0, y: v1}},
	)
	a.idx = append(a.idx, base, base+1, base+2, base, base+2, base+3)
}

func (a *App) flushGlyphs() {
	if len(a.idx) == 0 {
		return
	}
	C.SDL_RenderGeometry(a.ren, a.atlasTex, &a.verts[0], C.int(len(a.verts)), &a.idx[0], C.int(len(a.idx)))
	a.verts, a.idx = a.verts[:0], a.idx[:0]
}
