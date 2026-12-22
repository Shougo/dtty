package paint

import (
	"image"
	"math/rand"
	"testing"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
)

// discard is a Painter that draws nothing: what is left is the cost of
// deciding what to draw.
type discard struct{}

func (discard) FillRect(x, y, w, h int, c screen.Color)                    {}
func (discard) DrawGlyph(g *font.Glyph, x, y int, c screen.Color)          {}
func (discard) DrawImage(b *screen.Bitmap, src FRect, dst image.Rectangle) {}

func BenchmarkRows(b *testing.B) {
	f, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		b.Skip(err)
	}
	defer f.Close()
	s := screen.New(200, 60)
	rng := rand.New(rand.NewSource(1))
	for r := range s.Height {
		cells := s.Row(r)
		for c := range cells {
			cells[c] = screen.Cell{Text: string(rune(33 + rng.Intn(94))), Width: 1, FG: screen.Color(rng.Intn(1 << 24)), BG: s.DefaultBG}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		for r := range s.Height {
			Row(discard{}, s, f, r)
		}
	}
}
