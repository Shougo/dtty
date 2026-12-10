package gui

/*
#include "sdl.h"
*/
import "C"

import (
	"image"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// DrawImage implements paint.Painter. Each bitmap is uploaded to a
// texture once and kept while it is on screen.
func (a *App) DrawImage(b *screen.Bitmap, src paint.FRect, dst image.Rectangle) {
	t, ok := a.imageTex[b]
	if !ok {
		// nil when the renderer refuses the texture (larger than its
		// maximum size): remembered so as not to try on every frame.
		t = C.dtty_create_image(a.ren, C.int(b.W), C.int(b.H), unsafe.Pointer(&b.Pix[0]))
		a.imageTex[b] = t
	}
	if t == nil {
		return
	}
	C.dtty_draw_image(a.ren, t,
		C.float(src.X), C.float(src.Y), C.float(src.W), C.float(src.H),
		C.int(dst.Min.X), C.int(dst.Min.Y), C.int(dst.Dx()), C.int(dst.Dy()))
}

// dropUnusedImages frees the textures of images that left the screen,
// once each time the image list changes.
func (a *App) dropUnusedImages() {
	if a.imageGen == a.scr.ImageGen {
		return
	}
	a.imageGen = a.scr.ImageGen
	used := make(map[*screen.Bitmap]bool, len(a.scr.Images))
	for _, im := range a.scr.Images {
		used[im.Bitmap] = true
	}
	for b, t := range a.imageTex {
		if !used[b] {
			if t != nil {
				C.SDL_DestroyTexture(t)
			}
			delete(a.imageTex, b)
		}
	}
}

// forgetImageTextures frees every image texture: after the renderer
// lost its textures (they are uploaded again when next drawn), and
// before the renderer is destroyed.
func (a *App) forgetImageTextures() {
	for b, t := range a.imageTex {
		if t != nil {
			C.SDL_DestroyTexture(t)
		}
		delete(a.imageTex, b)
	}
}

// minFrameInterval is the shortest time between two animation frames
// (libghostty asks for no less than a display refresh, 8 ms at 120 Hz).
const minFrameInterval = 8 * time.Millisecond

// animate moves animated images to their current frame and sets the
// timer for the next one.
func (a *App) animate() {
	next, ok := a.term.Animate(time.Since(a.traceStart))
	if !ok {
		a.animAt = time.Time{}
		return
	}
	a.animAt = a.traceStart.Add(next)
	if soon := time.Now().Add(minFrameInterval); a.animAt.Before(soon) {
		a.animAt = soon
	}
}
