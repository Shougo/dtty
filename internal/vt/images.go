package vt

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	ghostty "go.mitchellh.com/libghostty"
	syspng "go.mitchellh.com/libghostty/sys/png"

	"github.com/Shougo/dtty/internal/screen"
)

// imageStorageLimit is how many bytes of decoded images a screen keeps
// (Ghostty's default image-storage-limit; libghostty's own is 10 MB).
const imageStorageLimit uint64 = 320_000_000

var setDecodePng sync.Once

// setupImages turns on the Kitty graphics protocol: PNG decoding with Go's
// image/png, the storage limit, and the ways a program can send an image
// other than in the escape sequence itself (a file, a temporary file, a
// shared memory object), which Ghostty allows too. kitty +kitten icat
// uses them when the program runs on this machine.
func (vt *Terminal) setupImages() error {
	var err error
	setDecodePng.Do(func() { err = ghostty.SysSetDecodePng(syspng.Decode) })
	if err != nil {
		return fmt.Errorf("png decoder: %w", err)
	}
	limit := imageStorageLimit
	tmp := "" // the system temporary directories only
	for _, set := range []func() error{
		func() error { return vt.t.SetKittyImageStorageLimit(&limit) },
		func() error { return vt.t.SetKittyImageMediumFile(true) },
		func() error { return vt.t.SetKittyImageMediumTempFile(&tmp) },
		func() error { return vt.t.SetKittyImageMediumSharedMem(true) },
	} {
		if err := set(); err != nil {
			return err
		}
	}
	if vt.imgIt, err = ghostty.NewRenderStateImageIterator(); err != nil {
		return err
	}
	vt.bitmaps = map[bitmapKey]*screen.Bitmap{}
	return nil
}

// bitmapKey identifies the pixels of one image (one animation frame).
type bitmapKey struct {
	id  uint32
	gen uint64
}

func imageLayer(l ghostty.ImageLayer) screen.ImageLayer {
	switch l {
	case ghostty.ImageLayerBelowBackground:
		return screen.ImageBelowBackground
	case ghostty.ImageLayerBelowText:
		return screen.ImageBelowText
	}
	return screen.ImageAboveText
}

func pixelFormat(f ghostty.KittyImageFormat) (screen.PixelFormat, bool) {
	switch f {
	case ghostty.KittyImageFormatRGBA:
		return screen.FormatRGBA, true
	case ghostty.KittyImageFormatRGB:
		return screen.FormatRGB, true
	case ghostty.KittyImageFormatGrayAlpha:
		return screen.FormatGrayAlpha, true
	case ghostty.KittyImageFormatGray:
		return screen.FormatGray, true
	}
	return 0, false // PNG is decoded before it is stored
}

// syncImages copies the images on screen into s.Images, when they changed
// since the last call. It reports whether they did.
func (vt *Terminal) syncImages(s *screen.Screen, force bool) (bool, error) {
	if vt.imgIt == nil {
		return false, nil
	}
	gen, err := vt.rs.ImagePlacementsGeneration()
	if err != nil {
		return false, err
	}
	if !force && vt.imgSynced && gen == vt.imgGen {
		return false, nil
	}
	vt.imgGen, vt.imgSynced = gen, true

	if err := vt.rs.ImageIterator(vt.imgIt); err != nil {
		return false, err
	}
	var kg *ghostty.KittyGraphics
	used := map[bitmapKey]bool{}
	images := s.Images[:0]
	var info ghostty.RenderStateImageInfo
	for vt.imgIt.Next() {
		if err := vt.imgIt.InfoInto(&info); err != nil {
			return false, err
		}
		if info.Protocol != ghostty.ImageProtocolKitty {
			continue
		}
		key := bitmapKey{info.ImageID, info.ImageGeneration}
		bm := vt.bitmaps[key]
		if bm == nil {
			if kg == nil {
				if kg, err = vt.t.KittyGraphics(); err != nil {
					return false, err
				}
			}
			if bm, err = readBitmap(kg, info.ImageID); err != nil {
				fmt.Fprintf(os.Stderr, "dtty: image %d: %v\n", info.ImageID, err)
				continue
			}
			if bm == nil {
				continue // not loaded yet
			}
			vt.bitmaps[key] = bm
		}
		used[key] = true
		images = append(images, screen.Image{
			Bitmap: bm,
			Layer:  imageLayer(info.Layer),
			Z:      info.Z,
			X:      int(info.ViewportCol)*vt.cellW + int(info.CellOffsetX),
			Y:      int(info.ViewportRow)*vt.cellH + int(info.CellOffsetY),
			W:      int(info.PixelWidth),
			H:      int(info.PixelHeight),
			SrcX:   int(info.SourceX),
			SrcY:   int(info.SourceY),
			SrcW:   int(info.SourceWidth),
			SrcH:   int(info.SourceHeight),
		})
	}
	// Images are listed in no particular order.
	slices.SortStableFunc(images, func(a, b screen.Image) int {
		return cmp.Or(cmp.Compare(a.Layer, b.Layer), cmp.Compare(a.Z, b.Z))
	})
	// Forget the pixels of images that left the screen (or of frames an
	// animation moved past). An image that scrolls back is copied again.
	for k := range vt.bitmaps {
		if !used[k] {
			delete(vt.bitmaps, k)
		}
	}
	s.Images = images
	s.ImageGen++
	return true, nil
}

// readBitmap copies the pixels of a stored image. It returns nil without
// an error for an image whose pixels have not arrived yet.
func readBitmap(kg *ghostty.KittyGraphics, id uint32) (*screen.Bitmap, error) {
	img := kg.Image(id)
	if img == nil {
		return nil, errors.New("not stored")
	}
	ii, err := img.Info()
	if err != nil {
		return nil, err
	}
	if ii.PixelsPending {
		return nil, nil
	}
	f, ok := pixelFormat(ii.Format)
	if !ok || ii.Compression != ghostty.KittyImageCompressionNone {
		return nil, fmt.Errorf("format %d, compression %d", ii.Format, ii.Compression)
	}
	return screen.NewBitmap(f, int(ii.Width), int(ii.Height), ii.Pixels)
}

// Animate moves animated images to the frame due at now, which is the
// time since a fixed start (the same start for every call). It reports
// when the next frame is due, if an animation is playing; the caller then
// calls Animate and Sync again at that time.
func (vt *Terminal) Animate(now time.Duration) (next time.Duration, ok bool) {
	if vt.imgIt == nil {
		return 0, false
	}
	kg, err := vt.t.KittyGraphics()
	if err != nil {
		return 0, false
	}
	next, ok, err = kg.AdvanceAnimations(now)
	if err != nil {
		return 0, false
	}
	return next, ok
}
