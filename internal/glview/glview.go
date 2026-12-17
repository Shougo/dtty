// Package glview draws dtty's screen with OpenGL (package glr): the grid
// painted into textures kept between frames, the images, the cursor and
// the overlays. It knows nothing of the window: the caller makes the GL
// context current and presents the frame (SDL_GL_SwapWindow today; an
// EGL surface on GBM later, see docs/vt-design.md).
package glview

import (
	"errors"
	"image"

	"github.com/Shougo/dtty/internal/atlas"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/glr"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

const atlasSize = 2048

type rect struct{ x, y, w, h int }

// View draws into a GL context. It implements paint.Painter for the
// drawing it does.
type View struct {
	gl        *glr.Renderer
	screenTex *glr.Texture
	atlasTex  *glr.Texture
	packer    *atlas.Packer
	glyphs    map[*font.Glyph]rect
	upload    []byte
	// textTex is the text in layered mode (see PaintDirty), when
	// screenTex holds only the backgrounds.
	textTex *glr.Texture
	layered bool

	// imageTex are the textures of the images on screen; imageGen is the
	// screen.ImageGen they were last checked against.
	imageTex map[*screen.Bitmap]*glr.Texture
	imageGen uint64

	// s, f, w and h are the screen, fonts and drawing area of the call
	// in progress.
	s    *screen.Screen
	f    *font.Set
	w, h int
}

// New returns a View drawing with gl.
func New(gl *glr.Renderer) (*View, error) {
	v := &View{
		gl:       gl,
		packer:   atlas.NewPacker(atlasSize, atlasSize),
		glyphs:   map[*font.Glyph]rect{},
		imageTex: map[*screen.Bitmap]*glr.Texture{},
	}
	if v.atlasTex = gl.NewTexture(atlasSize, atlasSize, false, nil); v.atlasTex == nil {
		return nil, errors.New("glr: cannot make the glyph atlas texture")
	}
	return v, nil
}

// ResetAtlas forgets the glyphs in the atlas, when the fonts change or
// the atlas is full.
func (v *View) ResetAtlas() {
	clear(v.glyphs)
	v.packer.Reset()
}

// ensureScreenTexture (re)creates the texture that holds the painted grid
// (in layered mode, its backgrounds). It reports whether the texture is
// new and must be painted completely.
func (v *View) ensureScreenTexture() bool {
	if v.screenTex != nil && v.screenTex.W == max(1, v.w) && v.screenTex.H == max(1, v.h) {
		return false
	}
	v.gl.Delete(v.screenTex)
	v.gl.Delete(v.textTex)
	v.textTex = nil
	v.screenTex = v.gl.NewTarget(max(1, v.w), max(1, v.h))
	return true
}

// ensureTextTexture creates the text layer of layered mode. It reports
// whether the texture is new and must be painted completely.
func (v *View) ensureTextTexture() bool {
	if v.textTex != nil {
		return false
	}
	v.textTex = v.gl.NewTarget(v.screenTex.W, v.screenTex.H)
	return true
}

// transparent clears an area of a layer texture.
var transparent = glr.Color{}

// PaintDirty repaints the changed rows of s (s.TakeDirty) into the
// screen texture, for a drawing area of w x h pixels.
//
// Most of the time the grid is painted into one texture, backgrounds
// and text together ("flat"). Images above the text are drawn over it
// in present. When an image goes below the text, the backgrounds and the
// text are painted into two textures instead ("layered"), so that
// present can draw images between them (see screen.ImageLayer); cells
// with the default background then stay transparent in the background
// texture, for images below the backgrounds.
func (v *View) PaintDirty(s *screen.Screen, f *font.Set, w, h int) {
	v.s, v.f, v.w, v.h = s, f, w, h
	if v.f == nil {
		return
	}
	full := v.ensureScreenTexture()
	if v.screenTex == nil {
		return
	}
	if layered := v.s.HasImagesBelowText(); layered != v.layered {
		v.layered = layered
		full = true
		if !layered && v.textTex != nil {
			v.gl.Delete(v.textTex)
			v.textTex = nil
		}
	}
	if v.layered {
		if v.ensureTextTexture() {
			full = true
		}
		if v.textTex == nil {
			v.layered = false // no texture: draw images over the text
		}
	}
	if full {
		v.s.MarkAllDirty()
	}
	rows := v.s.TakeDirty()
	gridW := v.s.Width * v.f.CellW
	texW, texH := v.screenTex.W, v.screenTex.H
	v.gl.Target(v.screenTex, 0, 0)
	if v.layered && full {
		v.gl.Clear(0, 0, texW, texH, transparent)
	}
	if full || len(rows) == v.s.Height {
		paint.Padding(v, v.s, v.f, v.w, v.h)
	}
	for _, r := range rows {
		if !v.layered {
			paint.Row(v, v.s, v.f, r)
			continue
		}
		v.gl.Clear(0, r*v.f.CellH, gridW, v.f.CellH, transparent)
		paint.RowBackground(v, v.s, v.f, r, true)
	}
	v.flushGlyphs()
	if v.layered {
		v.gl.Target(v.textTex, 0, 0)
		if full {
			v.gl.Clear(0, 0, texW, texH, transparent)
		}
		for _, r := range rows {
			if !full {
				v.gl.Clear(0, r*v.f.CellH, gridW, v.f.CellH, transparent)
			}
			paint.RowText(v, v.s, v.f, r)
		}
		v.flushGlyphs()
	}
	v.gl.Target(nil, v.w, v.h)
}

// Overlay is what is drawn over the grid when a frame is presented.
type Overlay struct {
	// CursorShown is false in the hidden phase of a blinking cursor.
	CursorShown bool
	// Focused draws a hollow cursor when false.
	Focused bool
	// Preedit is the text the input method is composing.
	Preedit paint.Preedit
	// Toast is a message shown over the grid, or "".
	Toast string
}

// Draw draws a frame into the current framebuffer: the screen texture,
// the images, the cursor and the overlays, for a drawing area of w x h
// pixels. It returns where the cursor or the preedit text is, and where
// the input method's candidate window should go (relative to area.X),
// and false when there is nothing to draw yet (no PaintDirty).
func (v *View) Draw(s *screen.Screen, f *font.Set, w, h int, o Overlay) (area paint.Rect, candidateX int, ok bool) {
	v.s, v.f, v.w, v.h = s, f, w, h
	if v.screenTex == nil {
		return paint.Rect{}, 0, false
	}
	v.dropUnusedImages()
	v.gl.Target(nil, v.w, v.h)
	if v.layered {
		v.FillRect(0, 0, v.w, v.h, v.s.DefaultBG)
		paint.Images(v, v.s, v.f, screen.ImageBelowBackground)
		v.blit(v.screenTex, glr.Alpha)
		paint.Images(v, v.s, v.f, screen.ImageBelowText)
		v.blit(v.textTex, glr.Premultiplied)
	} else {
		v.blit(v.screenTex, glr.Replace)
	}
	paint.Images(v, v.s, v.f, screen.ImageAboveText)
	if o.CursorShown {
		paint.Cursor(v, v.s, v.f, o.Focused)
	}
	area = paint.CursorRect(v.s, v.f)
	if o.Preedit.Text != "" {
		area, candidateX = paint.DrawPreedit(v, v.s, v.f, o.Preedit)
		candidateX -= area.X
	}
	if o.Toast != "" {
		v.flushGlyphs() // the box goes over the cursor's glyph
		paint.Toast(v, v.s, v.f, o.Toast, v.w, v.h)
	}
	v.flushGlyphs()
	return area, candidateX, true
}

// blit draws a whole screen texture onto the window with blending b.
// The texture may be larger than the window while a resize is pending;
// only the window's part is drawn, at its own size.
func (v *View) blit(t *glr.Texture, b glr.Blend) {
	if t == nil {
		return
	}
	w, h := float32(min(v.w, t.W)), float32(min(v.h, t.H))
	v.gl.SetBlend(b)
	v.gl.Draw(t, 0, 0, w, h, 0, 0, w, h, glr.White)
	v.gl.SetBlend(glr.Alpha)
}

// FillRect implements paint.Painter.
func (v *View) FillRect(x, y, w, h int, c screen.Color) {
	v.gl.Fill(x, y, w, h, glr.RGB(uint32(c)))
}

// DrawGlyph implements paint.Painter. Glyphs are queued in glr with the
// fills around them and drawn in one call per flushGlyphs.
func (v *View) DrawGlyph(g *font.Glyph, x, y int, c screen.Color) {
	r, ok := v.glyphs[g]
	if !ok {
		px, py, fits := v.packer.Alloc(g.W, g.H)
		if !fits {
			// Atlas full: draw what is queued, then start over.
			v.flushGlyphs()
			v.ResetAtlas()
			if px, py, fits = v.packer.Alloc(g.W, g.H); !fits {
				return
			}
		}
		if g.RGBA != nil {
			v.upload = append(v.upload[:0], g.RGBA...)
		} else {
			v.upload = atlas.AlphaToRGBA(g.Pix, g.W, g.H, g.Stride, v.upload)
		}
		v.gl.Update(v.atlasTex, px, py, g.W, g.H, v.upload)
		r = rect{px, py, g.W, g.H}
		v.glyphs[g] = r
	}
	col := glr.RGB(uint32(c))
	if g.RGBA != nil {
		// A color glyph (emoji) keeps its own colors.
		col = glr.White
	}
	v.gl.Draw(v.atlasTex, float32(r.x), float32(r.y), float32(r.w), float32(r.h),
		float32(x), float32(y), float32(r.w), float32(r.h), col)
}

// flushGlyphs draws what is queued.
func (v *View) flushGlyphs() {
	v.gl.Flush()
}

// DrawImage implements paint.Painter. Each bitmap is uploaded to a
// texture once and kept while it is on screen.
func (v *View) DrawImage(b *screen.Bitmap, src paint.FRect, dst image.Rectangle) {
	t, ok := v.imageTex[b]
	if !ok {
		// nil when the GL refuses the texture (larger than its
		// maximum size): remembered so as not to try on every frame.
		t = v.gl.NewTexture(b.W, b.H, true, b.Pix)
		v.imageTex[b] = t
	}
	if t == nil {
		return
	}
	v.gl.Draw(t, float32(src.X), float32(src.Y), float32(src.W), float32(src.H),
		float32(dst.Min.X), float32(dst.Min.Y), float32(dst.Dx()), float32(dst.Dy()), glr.White)
}

// dropUnusedImages frees the textures of images that left the screen,
// once each time the image list changes.
func (v *View) dropUnusedImages() {
	if v.imageGen == v.s.ImageGen {
		return
	}
	v.imageGen = v.s.ImageGen
	used := make(map[*screen.Bitmap]bool, len(v.s.Images))
	for _, im := range v.s.Images {
		used[im.Bitmap] = true
	}
	for b, t := range v.imageTex {
		if !used[b] {
			v.gl.Delete(t)
			delete(v.imageTex, b)
		}
	}
}

// Close frees every image texture, before the GL context is destroyed.
func (v *View) Close() {
	for b, t := range v.imageTex {
		v.gl.Delete(t)
		delete(v.imageTex, b)
	}
}
