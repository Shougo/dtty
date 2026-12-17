package fb

import (
	"testing"

	"go.ymotongpoo.com/pbt"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/screen"
)

func loadFont(t testing.TB) *font.Set {
	t.Helper()
	f, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	t.Cleanup(f.Close)
	return f
}

func newScreen(cols, rows int) *screen.Screen {
	s := &screen.Screen{DefaultFG: 0xd0d0d0, DefaultBG: 0x101010}
	s.Resize(cols, rows)
	for r := 0; r < rows; r++ {
		cells := s.Row(r)
		for c := range cells {
			cells[c] = screen.Cell{Width: 1, FG: s.DefaultFG, BG: s.DefaultBG}
		}
	}
	return s
}

// put writes one character at (row, col); a wide one takes two cells.
func put(s *screen.Screen, row, col int, text string, wide bool, fg, bg screen.Color) {
	cells := s.Row(row)
	w := 1
	if wide {
		w = 2
	}
	cells[col] = screen.Cell{Text: text, Width: w, FG: fg, BG: bg}
	if wide {
		cells[col+1] = screen.Cell{Width: 0, FG: fg, BG: bg}
	}
	s.MarkDirty(row)
}

func solid(w, h int, c screen.Color, a uint8) *screen.Bitmap {
	r, g, b := c.RGB()
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, a
	}
	return &screen.Bitmap{W: w, H: h, Pix: pix}
}

// TestShadowMatchesFrame paints a screen with text, colors and an image
// in each layer, and expects the pixels of paint.Frame, which paints
// the layers of the whole grid one after another.
func TestShadowMatchesFrame(t *testing.T) {
	f := loadFont(t)
	s := newScreen(12, 4)
	for i, ch := range "dtty on a VT" {
		put(s, 0, i, string(ch), false, s.DefaultFG, s.DefaultBG)
		put(s, 2, i, string(ch), false, 0x20e020, 0x303080)
	}
	put(s, 3, 0, "x", false, 0xffffff, 0x800000)
	cw, ch := f.CellW, f.CellH
	s.Images = []screen.Image{
		{Bitmap: solid(4, 4, 0xff0000, 255), Layer: screen.ImageBelowBackground, X: 0, Y: ch / 2, W: 3 * cw, H: 2 * ch, SrcW: 4, SrcH: 4},
		{Bitmap: solid(4, 4, 0x00ff00, 128), Layer: screen.ImageBelowText, X: 4 * cw, Y: 0, W: 3 * cw, H: 3 * ch, SrcW: 4, SrcH: 4},
		{Bitmap: solid(2, 2, 0x0000ff, 200), Layer: screen.ImageAboveText, X: 8*cw + 1, Y: ch + 3, W: 5 * cw, H: 4 * ch, SrcW: 2, SrcH: 2},
	}
	s.ImageGen++
	w, h := s.Width*cw+3, s.Height*ch+5
	sh := NewShadow(w, h)
	sh.Paint(s, f)
	ref := paint.NewImagePainter(w, h)
	paint.Frame(ref, s, f, w, h)
	if x, y, ok := diff(sh.C, ref.Img); ok {
		t.Fatalf("pixel (%d, %d): %06x, paint.Frame %v", x, y, uint32(sh.C.At(x, y)), ref.Img.RGBAAt(x, y))
	}
}

var texts = []string{" ", "a", "W", "_", "g", "|", "█", "▽", "漢", "あ", "😀", "\ue0b0"}

// TestShadowIncremental changes random cells, colors and images and
// paints after some of the changes. Painting only what changed must give
// the pixels of painting the final screen afresh.
func TestShadowIncremental(t *testing.T) {
	f := loadFont(t)
	pbt.Check(t, func(pt *pbt.T) {
		cols := pbt.IntRange(1, 10).Draw(pt, "cols")
		rows := pbt.IntRange(1, 5).Draw(pt, "rows")
		s := newScreen(cols, rows)
		w := cols*f.CellW + pbt.IntRange(0, 3).Draw(pt, "pad x")
		h := rows*f.CellH + pbt.IntRange(0, 3).Draw(pt, "pad y")
		sh := NewShadow(w, h)
		steps := pbt.IntRange(0, 20).Draw(pt, "steps")
		for range steps {
			switch pbt.IntRange(0, 5).Draw(pt, "op") {
			case 0, 1, 2:
				r := pbt.IntRange(0, rows-1).Draw(pt, "row")
				c := pbt.IntRange(0, cols-1).Draw(pt, "col")
				text := pbt.SampledFrom(texts).Draw(pt, "text")
				wide := c+1 < cols && pbt.IntRange(0, 2).Draw(pt, "wide") == 0
				fg := colorGen().Draw(pt, "fg")
				bg := s.DefaultBG
				if pbt.IntRange(0, 1).Draw(pt, "colored bg") == 0 {
					bg = colorGen().Draw(pt, "bg")
				}
				put(s, r, c, text, wide, fg, bg)
				if pbt.IntRange(0, 3).Draw(pt, "underline") == 0 {
					s.Row(r)[c].Underline = screen.UnderlineSingle
				}
			case 3:
				var ims []screen.Image
				for range pbt.IntRange(0, 2).Draw(pt, "images") {
					ims = append(ims, screen.Image{
						Bitmap: solid(2, 2, colorGen().Draw(pt, "image color"), uint8(pbt.IntRange(1, 255).Draw(pt, "image alpha"))),
						Layer:  screen.ImageLayer(pbt.IntRange(0, 2).Draw(pt, "layer")),
						X:      pbt.IntRange(-w/2, w).Draw(pt, "image x"),
						Y:      pbt.IntRange(-h/2, h).Draw(pt, "image y"),
						W:      pbt.IntRange(1, w).Draw(pt, "image w"),
						H:      pbt.IntRange(1, h).Draw(pt, "image h"),
						SrcW:   2, SrcH: 2,
					})
				}
				s.Images = ims
				s.ImageGen++
			case 4:
				s.DefaultBG = colorGen().Draw(pt, "default bg")
				s.MarkAllDirty()
			case 5:
				sh.Paint(s, f)
			}
		}
		sh.Paint(s, f)
		fresh := NewShadow(w, h)
		s.MarkAllDirty()
		fresh.Paint(s, f)
		if x, y, ok := canvasDiff(sh.C, fresh.C); ok {
			pt.Fatalf("pixel (%d, %d): %06x, fresh paint %06x", x, y, uint32(sh.C.At(x, y)), uint32(fresh.C.At(x, y)))
		}
	}, pbt.Checks(3000)) // the default 100 often misses a lost image row
}

// TestShadowDamage checks that a change of one cell reports its row
// only.
func TestShadowDamage(t *testing.T) {
	f := loadFont(t)
	s := newScreen(5, 3)
	sh := NewShadow(5*f.CellW+2, 3*f.CellH)
	if d := sh.Paint(s, f); len(d) == 0 || d[0] != sh.C.Bounds() {
		t.Fatalf("first paint damage %v, want the whole canvas first", d)
	}
	put(s, 1, 2, "a", false, 0xffffff, s.DefaultBG)
	d := sh.Paint(s, f)
	if len(d) != 1 || d[0].Min.Y != f.CellH || d[0].Max.Y != 2*f.CellH || d[0].Min.X != 0 || d[0].Max.X != 5*f.CellW {
		t.Fatalf("damage %v, want row 1", d)
	}
	if d := sh.Paint(s, f); len(d) != 0 {
		t.Fatalf("damage %v with no change", d)
	}
}

// fill fills the screen with text, as a busy full screen.
func fill(s *screen.Screen) {
	const text = "func (sh *Shadow) Paint(s *screen.Screen, f *font.Set) []image.Rectangle {"
	for r := 0; r < s.Height; r++ {
		for c := 0; c < s.Width; c++ {
			put(s, r, c, string(text[(r+c)%len(text)]), false, s.DefaultFG, s.DefaultBG)
		}
	}
}

// BenchmarkShadowFull paints a full 1920x1080 screen of text, as after
// scrolling.
func BenchmarkShadowFull(b *testing.B) {
	f := loadFont(b)
	s := newScreen(1920/f.CellW, 1080/f.CellH)
	fill(s)
	sh := NewShadow(1920, 1080)
	b.ReportMetric(float64(s.Width), "cols")
	for b.Loop() {
		s.MarkAllDirty()
		sh.Paint(s, f)
	}
}

// BenchmarkShadowRow paints one row, as when typing.
func BenchmarkShadowRow(b *testing.B) {
	f := loadFont(b)
	s := newScreen(1920/f.CellW, 1080/f.CellH)
	fill(s)
	sh := NewShadow(1920, 1080)
	sh.Paint(s, f)
	for b.Loop() {
		s.MarkDirty(5)
		sh.Paint(s, f)
	}
}
