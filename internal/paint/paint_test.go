package paint

import (
	"image/png"
	"os"
	"testing"

	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/screen"
)

func loadFont(t *testing.T) *font.Set {
	t.Helper()
	f, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	t.Cleanup(f.Close)
	return f
}

// put writes text into a row from col, one cell per rune; a rune in
// wide takes two cells.
func put(s *screen.Screen, row, col int, text string, wide bool) {
	cells := s.Row(row)
	for _, r := range text {
		w := 1
		if wide {
			w = 2
		}
		cells[col] = screen.Cell{Text: string(r), Width: w, FG: s.DefaultFG, BG: s.DefaultBG}
		if wide {
			cells[col+1] = screen.Cell{Width: 0, FG: s.DefaultFG, BG: s.DefaultBG}
		}
		col += w
	}
	s.MarkDirty(row)
}

func newScreen(cols, rows int) *screen.Screen {
	s := &screen.Screen{DefaultFG: 0xd0d0d0, DefaultBG: 0x101010}
	s.Resize(cols, rows)
	return s
}

func paintAll(s *screen.Screen, f *font.Set) *ImagePainter {
	p := NewImagePainter(s.Width*f.CellW, s.Height*f.CellH)
	for r := 0; r < s.Height; r++ {
		Row(p, s, f, r)
	}
	return p
}

func dump(t *testing.T, name string, p *ImagePainter) {
	dir := os.Getenv("DTTY_PAINT_DUMP")
	if dir == "" {
		return
	}
	f, err := os.Create(dir + "/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, p.Img)
}

// Repainting only the dirty rows must give the same pixels as painting
// the final state from scratch.
func TestIncrementalRepaintMatchesFullPaint(t *testing.T) {
	f := loadFont(t)
	s := newScreen(16, 3)
	put(s, 0, 0, "▽かんじです", false)
	put(s, 1, 0, "abc", false)
	s.TakeDirty()
	p := paintAll(s, f)

	put(s, 0, 1, "漢字", true)
	for _, r := range s.TakeDirty() {
		Row(p, s, f, r)
	}
	want := paintAll(s, f)
	dump(t, "incremental", p)
	if string(p.Img.Pix) != string(want.Img.Pix) {
		t.Error("incremental repaint differs from a full paint")
	}
}

func TestRowColors(t *testing.T) {
	f := loadFont(t)
	s := newScreen(4, 1)
	s.Row(0)[1] = screen.Cell{Width: 1, FG: 0xffffff, BG: 0xff0000}
	p := paintAll(s, f)
	if got := p.Img.RGBAAt(f.CellW+1, 1); got.R != 0xff || got.G != 0 {
		t.Errorf("background of cell 1 = %v", got)
	}
	if got := p.Img.RGBAAt(1, 1); got.R != 0x10 {
		t.Errorf("default background = %v", got)
	}
}

func TestCursorShapes(t *testing.T) {
	f := loadFont(t)
	s := newScreen(4, 2)
	s.Cursor = screen.Cursor{Row: 1, Col: 2, Visible: true, Shape: screen.CursorBlock}
	p := paintAll(s, f)
	Cursor(p, s, f, true)
	x, y := 2*f.CellW+f.CellW/2, f.CellH+f.CellH/2
	if got := p.Img.RGBAAt(x, y); got.R != 0xd0 {
		t.Errorf("block cursor center = %v", got)
	}
	// Unfocused: hollow, the center keeps the background.
	p = paintAll(s, f)
	Cursor(p, s, f, false)
	if got := p.Img.RGBAAt(x, y); got.R != 0x10 {
		t.Errorf("hollow cursor center = %v", got)
	}
	// Hidden.
	s.Cursor.Visible = false
	p = paintAll(s, f)
	Cursor(p, s, f, true)
	if got := p.Img.RGBAAt(x, y); got.R != 0x10 {
		t.Errorf("hidden cursor center = %v", got)
	}
}

func TestPreeditAtCursor(t *testing.T) {
	f := loadFont(t)
	s := newScreen(20, 3)
	s.Cursor = screen.Cursor{Row: 1, Col: 3, Visible: true}
	area, cx := DrawPreedit(NewImagePainter(20*f.CellW, 3*f.CellH), s, f,
		Preedit{Text: "にほんご", Cursor: 4})
	want := Rect{X: 3 * f.CellW, Y: f.CellH, W: 8 * f.CellW, H: f.CellH}
	if area != want {
		t.Errorf("area %+v, want %+v", area, want)
	}
	if cx != 3*f.CellW {
		t.Errorf("candidate x %d, want %d", cx, 3*f.CellW)
	}
}

func TestPreeditShiftsLeftAtRightEdge(t *testing.T) {
	f := loadFont(t)
	s := newScreen(10, 3)
	s.Cursor = screen.Cursor{Row: 1, Col: 8, Visible: true}
	area, _ := DrawPreedit(NewImagePainter(10*f.CellW, 3*f.CellH), s, f,
		Preedit{Text: "変換中", Cursor: 0, SelLen: 3})
	if area.X != 4*f.CellW || area.W != 6*f.CellW {
		t.Errorf("area %+v, want x=%d w=%d", area, 4*f.CellW, 6*f.CellW)
	}
}

func TestToast(t *testing.T) {
	f := loadFont(t)
	s := newScreen(40, 10)
	winW, winH := 40*f.CellW+3, 10*f.CellH+5
	p := NewImagePainter(winW, winH)
	r := Toast(p, s, f, "Copied to clipboard", winW, winH)
	dump(t, "toast", p)
	if r.W != 21*f.CellW || r.Y+r.H > winH || r.Y <= winH/2 {
		t.Errorf("area %+v in %dx%d", r, winW, winH)
	}
	if mid := r.X + r.W/2; mid < winW/2-1 || mid > winW/2+1 {
		t.Errorf("not centered: %+v in width %d", r, winW)
	}
	// The box corner has the reverse of the default colors.
	if got := p.Img.RGBAAt(r.X+1, r.Y+1); got.R != 0xd0 {
		t.Errorf("box corner = %v", got)
	}
	// Text is drawn: some pixel in the box has the text color.
	found := false
	for y := r.Y; y < r.Y+r.H && !found; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if p.Img.RGBAAt(x, y).R < 0x80 {
				found = true
				break
			}
		}
	}
	if !found {
		t.Error("no text drawn in the box")
	}
	if r := Toast(p, s, f, "", winW, winH); r != (Rect{}) {
		t.Errorf("empty text drew %+v", r)
	}
}

func TestCursorPadlock(t *testing.T) {
	f := loadFont(t)
	s := newScreen(5, 2)
	s.Cursor = screen.Cursor{Row: 1, Col: 2, Visible: true, Shape: screen.CursorBlock}
	s.PasswordInput = true
	x, y := 2*f.CellW, f.CellH
	lit := func(p *ImagePainter, px, py int) bool { return p.Img.RGBAAt(px, py).R == 0xd0 }
	// extent returns the lit box in the cells from x0 to x1 of row 1.
	extent := func(p *ImagePainter, x0, x1 int) (l, r, top, bottom int) {
		l, top, r, bottom = x1, y+f.CellH, -1, -1
		for py := y; py < y+f.CellH; py++ {
			for px := x0; px < x1; px++ {
				if lit(p, px, py) {
					l, r = min(l, px), max(r, px)
					top, bottom = min(top, py), max(bottom, py)
				}
			}
		}
		return l, r, top, bottom
	}
	for _, focused := range []bool{true, false} {
		p := paintAll(s, f)
		Cursor(p, s, f, focused)
		dump(t, "padlock", p)
		l, r, top, bottom := extent(p, x, x+2*f.CellW)
		// As tall as a letter with its ascent (it was half the cell high
		// and looked small next to the text), and like Ghostty's lock
		// wider than its cell, over the blank cell after it.
		if h := bottom - top + 1; h < f.CellH*2/3 {
			t.Errorf("focused=%v: padlock is %d of %d pixels tall", focused, h, f.CellH)
		}
		if r < x+f.CellW {
			t.Errorf("focused=%v: padlock (x %d..%d) does not overflow its cell (%d..%d)", focused, l, r, x, x+f.CellW-1)
		}
		// The body is solid at the bottom; the shackle is hollow.
		lh := f.CellH * 3 / 4
		if !lit(p, (l+r)/2, bottom-1) || !lit(p, l+1, bottom-2) || !lit(p, r-1, bottom-2) {
			t.Errorf("focused=%v: padlock body not drawn", focused)
		}
		if lit(p, (l+r)/2, top+lh/5+1) {
			t.Errorf("focused=%v: shackle not hollow", focused)
		}
		if lit(p, x, y) || lit(p, x+f.CellW-1, y) {
			t.Errorf("focused=%v: padlock fills the top corners", focused)
		}
	}
	// With text in the next cell, the padlock stays in its own cell.
	put(s, 1, 3, "x", false)
	p := paintAll(s, f)
	Cursor(p, s, f, true)
	dump(t, "padlock-narrow", p)
	before := paintAll(s, f)
	for py := y; py < y+f.CellH; py++ {
		for px := x + f.CellW; px < x+2*f.CellW; px++ {
			if p.Img.RGBAAt(px, py) != before.Img.RGBAAt(px, py) {
				t.Fatalf("padlock drawn over the next cell's text at (%d, %d)", px, py)
			}
		}
	}
	if _, _, top, bottom := extent(p, x, x+f.CellW); bottom-top+1 < f.CellH*2/3 {
		t.Errorf("narrow padlock is %d of %d pixels tall", bottom-top+1, f.CellH)
	}
}

// The link under the pointer is underlined in its text color, on its
// cells only, and the rows of the old link are repainted without it.
func TestLinkUnderline(t *testing.T) {
	f := loadFont(t)
	s := newScreen(10, 2)
	put(s, 0, 0, "ab cd ef", false)
	put(s, 1, 0, "gh", false)
	s.TakeDirty()
	if !s.SetLink([]screen.Span{{Row: 0, Start: 3, End: 5}, {Row: 1, Start: 0, End: 1}}) {
		t.Fatal("SetLink reported no change")
	}
	if got := s.TakeDirty(); len(got) != 2 {
		t.Errorf("dirty rows = %v, want [0 1]", got)
	}
	p := paintAll(s, f)
	dump(t, "link", p)
	t1 := max(1, f.CellH/16)
	uy := min(f.Baseline+max(1, f.CellH/14), f.CellH-t1)
	under := func(row, col int) bool {
		x := col*f.CellW + f.CellW/2
		r, g, b, _ := p.Img.At(x, row*f.CellH+uy).RGBA()
		return screen.Color(r>>8<<16|g>>8<<8|b>>8) == s.DefaultFG
	}
	for _, c := range []struct {
		row, col int
		want     bool
	}{{0, 2, false}, {0, 3, true}, {0, 4, true}, {0, 5, false}, {1, 0, true}, {1, 1, false}} {
		if got := under(c.row, c.col); got != c.want {
			t.Errorf("cell %d,%d underlined = %v, want %v", c.row, c.col, got, c.want)
		}
	}

	if s.SetLink([]screen.Span{{Row: 0, Start: 3, End: 5}, {Row: 1, Start: 0, End: 1}}) {
		t.Error("SetLink of the same spans reported a change")
	}
	s.SetLink(nil)
	for _, r := range s.TakeDirty() {
		Row(p, s, f, r)
	}
	for _, c := range [][2]int{{0, 3}, {1, 0}} {
		if under(c[0], c[1]) {
			t.Errorf("cell %v still underlined", c)
		}
	}
}
