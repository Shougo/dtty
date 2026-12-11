// Package glr draws rectangles, solid or from textures, with OpenGL 3.3
// core. Everything queued between two flushes goes to the GPU in one
// instanced draw call, with one small shader program that is compiled
// once and then loaded from a cache (see cache.go).
//
// It replaced SDL_Renderer in dtty: SDL's OpenGL renderer compiles and
// links all of its shaders when it is created, which took about 12 ms
// and 11 MiB of the startup. glr knows nothing about terminals, fonts or
// SDL (the caller passes the function that looks up GL functions), so
// that ng (github.com/Shougo/ng) can take it as it is.
//
// Coordinates are pixels with y down, on the window and on textures
// alike. Calls must come from the thread that owns the GL context.
package glr

/*
#include <stdlib.h>
#include "glr.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// Color is a color with straight (not premultiplied) alpha.
type Color struct{ R, G, B, A uint8 }

// RGB returns the opaque color 0xRRGGBB.
func RGB(c uint32) Color {
	return Color{uint8(c >> 16), uint8(c >> 8), uint8(c), 0xff}
}

// White draws a texture with its own colors.
var White = Color{0xff, 0xff, 0xff, 0xff}

// Blend says how what is drawn combines with the target.
type Blend int

const (
	// Replace writes the color and alpha as they are.
	Replace Blend = iota
	// Alpha blends straight alpha. Drawn onto a transparent texture, it
	// leaves premultiplied pixels (as SDL_BLENDMODE_BLEND does), which
	// Premultiplied then draws correctly.
	Alpha
	// Premultiplied blends premultiplied alpha.
	Premultiplied
)

// Texture is an RGBA texture; a target texture can also be drawn into.
type Texture struct {
	id, fbo uint32
	W, H    int
}

// Renderer queues rectangles and draws them.
type Renderer struct {
	inst   []C.glr_inst
	tex    *Texture // the texture of the queued textured rectangles
	blend  Blend
	maxTex int
	// target is the texture drawn into (nil: the window, of targetW x
	// targetH pixels).
	target           *Texture
	targetW, targetH int
	// Info describes the GL driver and where the program came from, for
	// a trace.
	Info string
}

// New loads the GL functions with getProcAddress, a C function
// void *(*)(const char *name) such as SDL_GL_GetProcAddress, and sets up
// the program. A GL 3.3 core (or newer) context must be current.
// cacheDir is where the linked program is kept between runs; "" turns
// the cache off.
func New(getProcAddress unsafe.Pointer, cacheDir string) (*Renderer, error) {
	if missing := C.glr_load(C.glr_getproc(getProcAddress)); missing != nil {
		return nil, errors.New("glr: OpenGL function " + C.GoString(missing) + " is missing")
	}
	vendor := C.GoString(C.glr_string(0))
	renderer := C.GoString(C.glr_string(1))
	version := C.GoString(C.glr_string(2))
	from, err := loadProgram(cacheDir, vendor+"\x00"+renderer+"\x00"+version)
	if err != nil {
		return nil, err
	}
	C.glr_setup()
	r := &Renderer{
		maxTex: int(C.glr_max_texture_size()),
		blend:  Alpha,
		Info:   fmt.Sprintf("%s, %s; program %s", renderer, version, from),
	}
	return r, nil
}

// compile builds the program from its source.
func compile() error {
	var log [1024]C.char
	if !C.glr_program_compile(&log[0], C.int(len(log))) {
		return errors.New("glr: shader: " + C.GoString(&log[0]))
	}
	return nil
}

// MaxTextureSize is the largest width or height of a texture.
func (r *Renderer) MaxTextureSize() int { return r.maxTex }

// NewTexture makes a w x h texture from pix (RGBA, w*4 bytes a row; nil
// leaves it undefined). linear smooths it when it is scaled; otherwise
// texels are drawn as they are. It returns nil if the GL refuses it
// (larger than MaxTextureSize, or out of memory).
func (r *Renderer) NewTexture(w, h int, linear bool, pix []byte) *Texture {
	if w <= 0 || h <= 0 || w > r.maxTex || h > r.maxTex {
		return nil
	}
	var p unsafe.Pointer
	if pix != nil {
		if len(pix) < w*h*4 {
			return nil
		}
		p = unsafe.Pointer(&pix[0])
	}
	id := C.glr_texture(C.int(w), C.int(h), C.bool(linear), p)
	if id == 0 {
		return nil
	}
	return &Texture{id: uint32(id), W: w, H: h}
}

// NewTarget makes a w x h texture that can be drawn into, cleared to
// transparent.
func (r *Renderer) NewTarget(w, h int) *Texture {
	t := r.NewTexture(w, h, false, nil)
	if t == nil {
		return nil
	}
	if t.fbo = uint32(C.glr_framebuffer(C.uint32_t(t.id))); t.fbo == 0 {
		r.Delete(t)
		return nil
	}
	r.Flush()
	C.glr_target(C.uint32_t(t.fbo), C.int(w), C.int(h))
	C.glr_clear(0, 0, C.int(w), C.int(h), 0, 0, 0, 0)
	r.bind()
	return t
}

// Update replaces the w x h area at x, y of t with pix (RGBA, w*4 bytes
// a row). Rectangles queued earlier that use t are drawn with the new
// contents: replace only areas that they do not use, or Flush first.
func (r *Renderer) Update(t *Texture, x, y, w, h int, pix []byte) {
	if t == nil || w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return
	}
	C.glr_texture_update(C.uint32_t(t.id), C.int(x), C.int(y), C.int(w), C.int(h), unsafe.Pointer(&pix[0]))
}

// Delete frees t, after drawing what is queued.
func (r *Renderer) Delete(t *Texture) {
	if t == nil {
		return
	}
	r.Flush()
	if r.target == t {
		r.target = nil
	}
	C.glr_delete(C.uint32_t(t.id), C.uint32_t(t.fbo))
	t.id, t.fbo = 0, 0
}

// Target draws what is queued and makes t (nil: the window, whose size
// in pixels is w x h) the target.
func (r *Renderer) Target(t *Texture, w, h int) {
	r.Flush()
	r.target, r.targetW, r.targetH = t, w, h
	r.bind()
}

// bind makes r.target the GL target.
func (r *Renderer) bind() {
	fbo, w, h := uint32(0), r.targetW, r.targetH
	if t := r.target; t != nil {
		fbo, w, h = t.fbo, t.W, t.H
	}
	C.glr_target(C.uint32_t(fbo), C.int(w), C.int(h))
}

// SetBlend sets how the rectangles queued from now on are drawn.
func (r *Renderer) SetBlend(b Blend) {
	if b != r.blend {
		r.Flush()
		r.blend = b
	}
}

// Clear sets a rectangle of the target to c, alpha included, after
// drawing what is queued.
func (r *Renderer) Clear(x, y, w, h int, c Color) {
	r.Flush()
	C.glr_clear(C.int(x), C.int(y), C.int(w), C.int(h), C.uint8_t(c.R), C.uint8_t(c.G), C.uint8_t(c.B), C.uint8_t(c.A))
}

// Fill queues a rectangle of color c.
func (r *Renderer) Fill(x, y, w, h int, c Color) {
	if w <= 0 || h <= 0 {
		return
	}
	r.inst = append(r.inst, C.glr_inst{
		dst:   [4]C.float{C.float(x), C.float(y), C.float(w), C.float(h)},
		color: [4]C.uint8_t{C.uint8_t(c.R), C.uint8_t(c.G), C.uint8_t(c.B), C.uint8_t(c.A)},
	})
}

// Draw queues the part (sx, sy, sw, sh) of t, in texels, stretched over
// (dx, dy, dw, dh) and multiplied by c. A rectangle with another texture
// than the queued ones draws those first.
func (r *Renderer) Draw(t *Texture, sx, sy, sw, sh float32, dx, dy, dw, dh float32, c Color) {
	if t == nil || t.id == 0 {
		return
	}
	if r.tex != t {
		if r.tex != nil {
			r.Flush()
		}
		r.tex = t
	}
	r.inst = append(r.inst, C.glr_inst{
		dst:      [4]C.float{C.float(dx), C.float(dy), C.float(dw), C.float(dh)},
		src:      [4]C.float{C.float(sx), C.float(sy), C.float(sw), C.float(sh)},
		color:    [4]C.uint8_t{C.uint8_t(c.R), C.uint8_t(c.G), C.uint8_t(c.B), C.uint8_t(c.A)},
		textured: 1,
	})
}

// Flush draws what is queued.
func (r *Renderer) Flush() {
	if len(r.inst) == 0 {
		r.tex = nil
		return
	}
	var id uint32
	if r.tex != nil {
		id = r.tex.id
	}
	C.glr_draw(&r.inst[0], C.int(len(r.inst)), C.uint32_t(id), C.int(r.blend))
	r.inst = r.inst[:0]
	r.tex = nil
}

// Err returns the first GL error recorded since the last call, if any.
func (r *Renderer) Err() error {
	if e := C.glr_error(); e != 0 {
		return fmt.Errorf("glr: GL error 0x%x", int(e))
	}
	return nil
}
