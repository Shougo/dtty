package paint

import (
	"image"
	"testing"

	"github.com/Shougo/dtty/internal/screen"
)

// solid returns a w x h bitmap of one color and alpha.
func solid(w, h int, c screen.Color, a uint8) *screen.Bitmap {
	r, g, b := c.RGB()
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, a
	}
	return &screen.Bitmap{W: w, H: h, Pix: pix}
}

func TestClipImage(t *testing.T) {
	bm := solid(20, 10, 0, 255)
	for _, tc := range []struct {
		name    string
		im      screen.Image
		src     FRect
		dst     image.Rectangle
		visible bool
	}{
		{
			name:    "inside, scaled 2x",
			im:      screen.Image{X: 10, Y: 5, W: 40, H: 20, SrcW: 20, SrcH: 10},
			src:     FRect{0, 0, 20, 10},
			dst:     image.Rect(10, 5, 50, 25),
			visible: true,
		},
		{
			name: "above and left of the grid",
			im:   screen.Image{X: -20, Y: -10, W: 40, H: 20, SrcW: 20, SrcH: 10},
			// Half of each side is cut, so half of the bitmap remains.
			src:     FRect{10, 5, 10, 5},
			dst:     image.Rect(0, 0, 20, 10),
			visible: true,
		},
		{
			name:    "past the right and bottom edges, with a source offset",
			im:      screen.Image{X: 80, Y: 50, W: 40, H: 20, SrcX: 4, SrcY: 2, SrcW: 8, SrcH: 4},
			src:     FRect{4, 2, 4, 2},
			dst:     image.Rect(80, 50, 100, 60),
			visible: true,
		},
		{
			name: "outside",
			im:   screen.Image{X: 100, Y: 0, W: 10, H: 10, SrcW: 20, SrcH: 10},
		},
		{
			name: "empty source",
			im:   screen.Image{X: 0, Y: 0, W: 10, H: 10},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.im.Bitmap = bm
			src, dst, ok := clipImage(&tc.im, 100, 60)
			if ok != tc.visible {
				t.Fatalf("visible = %v, want %v", ok, tc.visible)
			}
			if !ok {
				return
			}
			if src != tc.src || dst != tc.dst {
				t.Errorf("got %v -> %v, want %v -> %v", src, dst, tc.src, tc.dst)
			}
		})
	}
}

// TestFrameLayers checks the drawing order of screen.ImageLayer with
// three images over the same cells: one with the default background, one
// with its own background color, each holding a character.
func TestFrameLayers(t *testing.T) {
	f := loadFont(t)
	const (
		red   screen.Color = 0xff0000
		green screen.Color = 0x00ff00
		blue  screen.Color = 0x0000ff
		cellB screen.Color = 0x404040 // a cell's own background
	)
	// Cell (0, 0): default background, "█"; cell (0, 1): its own
	// background, blank.
	full := func() *screen.Screen {
		s := newScreen(4, 2)
		put(s, 0, 0, "█", false)
		s.Row(0)[1].BG = cellB
		return s
	}
	// at returns the color in the middle of a cell.
	at := func(p *ImagePainter, col int) screen.Color {
		c := p.Img.RGBAAt(col*f.CellW+f.CellW/2, f.CellH/2)
		return screen.Color(c.R)<<16 | screen.Color(c.G)<<8 | screen.Color(c.B)
	}
	img := func(layer screen.ImageLayer, c screen.Color) screen.Image {
		return screen.Image{
			Bitmap: solid(2, 1, c, 255), Layer: layer,
			X: 0, Y: 0, W: 2 * f.CellW, H: f.CellH, SrcW: 2, SrcH: 1,
		}
	}
	paintFrame := func(s *screen.Screen) *ImagePainter {
		w, h := s.Width*f.CellW, s.Height*f.CellH
		p := NewImagePainter(w, h)
		Frame(p, s, f, w, h)
		return p
	}

	t.Run("below background", func(t *testing.T) {
		s := full()
		s.Images = []screen.Image{img(screen.ImageBelowBackground, red)}
		p := paintFrame(s)
		dump(t, "image-below-bg", p)
		// The full block (text) covers its cell; the cell with its own
		// background hides the image.
		if c := at(p, 0); c != s.DefaultFG {
			t.Errorf("text cell: %06x, want the text color %06x", c, s.DefaultFG)
		}
		if c := at(p, 1); c != cellB {
			t.Errorf("own background: %06x, want %06x", c, cellB)
		}
		// A blank cell with the default background shows the image.
		s.Row(0)[0] = screen.Cell{Width: 1, FG: s.DefaultFG, BG: s.DefaultBG}
		if c := at(paintFrame(s), 0); c != red {
			t.Errorf("default background: %06x, want the image %06x", c, red)
		}
	})

	t.Run("below text", func(t *testing.T) {
		s := full()
		s.Images = []screen.Image{img(screen.ImageBelowText, green)}
		p := paintFrame(s)
		if c := at(p, 0); c != s.DefaultFG {
			t.Errorf("text cell: %06x, want the text over the image %06x", c, s.DefaultFG)
		}
		if c := at(p, 1); c != green {
			t.Errorf("own background: %06x, want the image over it %06x", c, green)
		}
	})

	t.Run("above text", func(t *testing.T) {
		s := full()
		s.Images = []screen.Image{img(screen.ImageAboveText, blue)}
		p := paintFrame(s)
		for col := range 2 {
			if c := at(p, col); c != blue {
				t.Errorf("cell %d: %06x, want the image %06x", col, c, blue)
			}
		}
		if c := at(p, 2); c != s.DefaultBG {
			t.Errorf("cell 2 (no image): %06x, want %06x", c, s.DefaultBG)
		}
	})

	t.Run("translucent", func(t *testing.T) {
		s := &screen.Screen{DefaultFG: 0xffffff, DefaultBG: 0x000000}
		s.Resize(4, 2)
		s.Images = []screen.Image{img(screen.ImageAboveText, 0)}
		s.Images[0].Bitmap = solid(2, 1, 0xfe0000, 128)
		if c := at(paintFrame(s), 0); c != 0x7f0000 {
			t.Errorf("half transparent red on black: %06x, want 7f0000", c)
		}
	})
}

func TestFrameWithoutImagesMatchesRows(t *testing.T) {
	f := loadFont(t)
	s := newScreen(6, 2)
	put(s, 0, 0, "ab", false)
	s.Row(1)[2].BG = 0x2050a0
	want := paintAll(s, f)
	got := NewImagePainter(want.Img.Bounds().Dx(), want.Img.Bounds().Dy())
	Frame(got, s, f, got.Img.Bounds().Dx(), got.Img.Bounds().Dy())
	for i := range want.Img.Pix {
		if got.Img.Pix[i] != want.Img.Pix[i] {
			t.Fatalf("Frame differs from Row at byte %d", i)
		}
	}
}
