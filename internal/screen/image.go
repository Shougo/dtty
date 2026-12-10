package screen

import "fmt"

// ImageLayer says where an image goes in the drawing order. A frame is
// drawn from back to front:
//
//  1. the default background color,
//  2. images in ImageBelowBackground,
//  3. cell background colors other than the default,
//  4. images in ImageBelowText,
//  5. text,
//  6. images in ImageAboveText.
//
// The Kitty graphics protocol picks the layer from the z-index a program
// gives: z >= 0 above the text (the default), z < 0 below it, and
// z < -1073741824 (INT32_MIN/2) also below cells that have their own
// background color.
type ImageLayer uint8

const (
	ImageBelowBackground ImageLayer = iota
	ImageBelowText
	ImageAboveText
)

// Bitmap is the decoded pixels of an image (of one frame of an animated
// image): 8-bit RGBA, not premultiplied, rows from the top with no
// padding, W*H*4 bytes. A Bitmap never changes once made, so drawing code
// can cache a texture per *Bitmap.
type Bitmap struct {
	W, H int
	Pix  []byte
}

// PixelFormat is the layout of pixels given to NewBitmap.
type PixelFormat uint8

const (
	FormatRGBA PixelFormat = iota
	FormatRGB
	FormatGrayAlpha
	FormatGray
)

func (f PixelFormat) bytes() int {
	switch f {
	case FormatRGB:
		return 3
	case FormatGrayAlpha:
		return 2
	case FormatGray:
		return 1
	}
	return 4
}

// NewBitmap copies w x h pixels of format f into a new RGBA Bitmap. The
// source may be memory that is only borrowed (libghostty's), so it is
// never kept.
func NewBitmap(f PixelFormat, w, h int, pix []byte) (*Bitmap, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("image size %dx%d", w, h)
	}
	n := f.bytes()
	if len(pix) < w*h*n {
		return nil, fmt.Errorf("image %dx%d: %d bytes, want %d", w, h, len(pix), w*h*n)
	}
	out := make([]byte, w*h*4)
	switch f {
	case FormatRGBA:
		copy(out, pix)
	case FormatRGB:
		for i, o := 0, 0; o < len(out); i, o = i+3, o+4 {
			out[o], out[o+1], out[o+2], out[o+3] = pix[i], pix[i+1], pix[i+2], 0xff
		}
	case FormatGrayAlpha:
		for i, o := 0, 0; o < len(out); i, o = i+2, o+4 {
			out[o], out[o+1], out[o+2], out[o+3] = pix[i], pix[i], pix[i], pix[i+1]
		}
	case FormatGray:
		for i, o := 0, 0; o < len(out); i, o = i+1, o+4 {
			out[o], out[o+1], out[o+2], out[o+3] = pix[i], pix[i], pix[i], 0xff
		}
	}
	return &Bitmap{W: w, H: h, Pix: out}, nil
}

// Image is one image to draw.
type Image struct {
	Bitmap *Bitmap
	Layer  ImageLayer
	// Z orders images within a layer: lower values are drawn first.
	Z int32
	// X, Y, W and H are where the image goes, in pixels from the top-left
	// corner of the grid. The image can start above or left of the grid
	// (negative X or Y) and end past it: drawing clips it to the grid.
	X, Y, W, H int
	// SrcX, SrcY, SrcW and SrcH are the part of the bitmap to draw,
	// scaled to W x H.
	SrcX, SrcY, SrcW, SrcH int
}

// HasImagesBelowText reports whether any image goes below the text, so
// that backgrounds and text must be drawn as separate layers.
func (s *Screen) HasImagesBelowText() bool {
	for _, im := range s.Images {
		if im.Layer != ImageAboveText {
			return true
		}
	}
	return false
}
