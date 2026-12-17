package wire

import (
	"fmt"

	"github.com/Shougo/dtty/internal/screen"
)

// Apply applies a frame's screen state to a client's screen: size,
// rows, cursor, default colors, password input and images. The rows it
// changes are marked dirty. bitmaps are the Bitmap messages received so
// far, by id. Title, bell and the flags are for the caller.
//
// A frame that does not fit the screen it describes (a row out of range
// or of the wrong width, an unknown bitmap) is an error: the daemon and
// the client disagree, and the connection should be closed.
func Apply(s *screen.Screen, f *Frame, bitmaps map[uint64]*screen.Bitmap) error {
	if f.Width < 1 || f.Height < 1 {
		return fmt.Errorf("wire: frame size %dx%d", f.Width, f.Height)
	}
	if s.Width != f.Width || s.Height != f.Height {
		s.Resize(f.Width, f.Height)
	}
	if s.DefaultFG != f.DefaultFG || s.DefaultBG != f.DefaultBG {
		s.DefaultFG, s.DefaultBG = f.DefaultFG, f.DefaultBG
		s.MarkAllDirty()
	}
	for _, l := range f.Lines {
		if l.Row < 0 || l.Row >= s.Height || len(l.Cells) != s.Width {
			return fmt.Errorf("wire: row %d of %d cells in a %dx%d frame", l.Row, len(l.Cells), s.Width, s.Height)
		}
		copy(s.Row(l.Row), l.Cells)
		s.MarkDirty(l.Row)
	}
	if s.Cursor != f.Cursor {
		// The cells under the old and new cursor are painted again.
		s.MarkDirty(s.Cursor.Row)
		s.MarkDirty(f.Cursor.Row)
		s.Cursor = f.Cursor
	}
	s.PasswordInput = f.PasswordInput
	if f.HasImages {
		images := make([]screen.Image, len(f.Images))
		for i, p := range f.Images {
			b, ok := bitmaps[p.Bitmap]
			if !ok {
				return fmt.Errorf("wire: image of unknown bitmap %d", p.Bitmap)
			}
			images[i] = screen.Image{
				Bitmap: b, Layer: p.Layer, Z: p.Z,
				X: p.X, Y: p.Y, W: p.W, H: p.H,
				SrcX: p.SrcX, SrcY: p.SrcY, SrcW: p.SrcW, SrcH: p.SrcH,
			}
		}
		s.Images = images
		s.ImageGen++
	}
	return nil
}

// PlacementOf returns the placement of an image whose bitmap has the
// given id.
func PlacementOf(im screen.Image, id uint64) Placement {
	return Placement{
		Bitmap: id, Layer: im.Layer, Z: im.Z,
		X: im.X, Y: im.Y, W: im.W, H: im.H,
		SrcX: im.SrcX, SrcY: im.SrcY, SrcW: im.SrcW, SrcH: im.SrcH,
	}
}
