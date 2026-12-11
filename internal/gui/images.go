package gui

import (
	"image"
	"time"

	"github.com/Shougo/dtty/internal/glr"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

// DrawImage implements paint.Painter. Each bitmap is uploaded to a
// texture once and kept while it is on screen.
func (a *App) DrawImage(b *screen.Bitmap, src paint.FRect, dst image.Rectangle) {
	t, ok := a.imageTex[b]
	if !ok {
		// nil when the GL refuses the texture (larger than its
		// maximum size): remembered so as not to try on every frame.
		t = a.gl.NewTexture(b.W, b.H, true, b.Pix)
		a.imageTex[b] = t
	}
	if t == nil {
		return
	}
	a.gl.Draw(t, float32(src.X), float32(src.Y), float32(src.W), float32(src.H),
		float32(dst.Min.X), float32(dst.Min.Y), float32(dst.Dx()), float32(dst.Dy()), glr.White)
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
			a.gl.Delete(t)
			delete(a.imageTex, b)
		}
	}
}

// forgetImageTextures frees every image texture, before the GL context
// is destroyed.
func (a *App) forgetImageTextures() {
	for b, t := range a.imageTex {
		a.gl.Delete(t)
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
