package vt

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/screen"
)

// This file keeps the per-cell reader that readRow replaced, as the
// reference readRow must agree with, and measures both.

// cellSlow reads the cell vt.rc is on, one cgo call per field.
func (vt *Terminal) cellSlow(s *screen.Screen, pal *ghostty.Palette) (screen.Cell, error) {
	c := screen.Cell{Width: 1, FG: s.DefaultFG, BG: s.DefaultBG}
	raw, err := vt.rc.Raw()
	if err != nil {
		return c, err
	}
	wide, err := raw.Wide()
	if err != nil {
		return c, err
	}
	switch wide {
	case ghostty.CellWideWide:
		c.Width = 2
	case ghostty.CellWideSpacerTail:
		c.Width = 0
	}
	if vt.text, err = vt.rc.AppendGraphemes(vt.text[:0]); err != nil {
		return c, err
	}
	if len(vt.text) > 0 {
		c.Text = string(vt.text)
	}
	if fg, err := vt.rc.FgColor(); err != nil {
		return c, err
	} else if fg != nil {
		c.FG = rgb(*fg)
	}
	if bg, err := vt.rc.BgColor(); err != nil {
		return c, err
	} else if bg != nil {
		c.BG = rgb(*bg)
	}
	c.SP = c.FG
	styled, err := raw.HasStyling()
	if err != nil || !styled {
		return c, err
	}
	st, err := vt.rc.Style()
	if err != nil {
		return c, err
	}
	c.Bold, c.Italic, c.Faint = st.Bold(), st.Italic(), st.Faint()
	c.Invisible, c.Strike, c.Overline = st.Invisible(), st.Strikethrough(), st.Overline()
	c.Underline = underline(st.Underline())
	c.SP = resolve(st.UnderlineColor(), pal, c.FG)
	if st.Inverse() {
		c.FG, c.BG = c.BG, c.FG
	}
	return c, nil
}

func resolve(sc ghostty.StyleColor, p *ghostty.Palette, def screen.Color) screen.Color {
	switch sc.Tag {
	case ghostty.StyleColorRGB:
		return rgb(sc.RGB)
	case ghostty.StyleColorPalette:
		return rgb(p[sc.Palette])
	}
	return def
}

// syncRowsSlow is syncRows as it was before readRow: it reads every row
// with cellSlow. It does not clear the dirty flags.
func (vt *Terminal) syncRowsSlow(s *screen.Screen, pal *ghostty.Palette) error {
	if err := vt.rs.RowIterator(vt.ri); err != nil {
		return err
	}
	for y := 0; vt.ri.Next() && y < s.Height; y++ {
		if err := vt.ri.Cells(vt.rc); err != nil {
			return err
		}
		sel, err := vt.ri.Selection()
		if err != nil {
			return err
		}
		row := s.Row(y)
		for x := 0; x < len(row) && vt.rc.Next(); x++ {
			c, err := vt.cellSlow(s, pal)
			if err != nil {
				return err
			}
			if sel != nil && x >= int(sel.StartX) && x <= int(sel.EndX) {
				vt.selected(&c)
			}
			row[x] = c
		}
	}
	return nil
}

// syncSlow fills a new screen with syncRowsSlow.
func syncSlow(t testing.TB, vt *Terminal) *screen.Screen {
	t.Helper()
	if err := vt.rs.Update(vt.t); err != nil {
		t.Fatal(err)
	}
	colors, err := vt.rs.Colors()
	if err != nil {
		t.Fatal(err)
	}
	cols, _ := vt.rs.Cols()
	rows, _ := vt.rs.Rows()
	s := screen.New(int(cols), int(rows))
	s.DefaultFG, s.DefaultBG = rgb(colors.Foreground), rgb(colors.Background)
	if err := vt.syncRowsSlow(s, &colors.Palette); err != nil {
		t.Fatal(err)
	}
	return s
}

// styled is output that uses every cell attribute dtty reads.
var styled = strings.Join([]string{
	"plain \x1b[1mbold\x1b[0m \x1b[3mitalic\x1b[0m \x1b[2mfaint\x1b[0m \x1b[9mstrike\x1b[0m \x1b[53mover\x1b[0m \x1b[8minvis\x1b[0m",
	"\x1b[4:1mu1\x1b[4:2mu2\x1b[4:3mu3\x1b[4:4mu4\x1b[4:5mu5\x1b[0m \x1b[4;58;5;196mpal\x1b[0m \x1b[4;58;2;1;2;3mrgb\x1b[0m",
	"\x1b[31;42mansi\x1b[0m \x1b[38;5;200;48;5;17m256\x1b[0m \x1b[38;2;10;20;30;48;2;40;50;60mtrue\x1b[0m \x1b[7minv\x1b[0m \x1b[7;31;44minv2\x1b[0m",
	"漢字かな 👍🏽 👨‍👩‍👧 é \x1b[1;33m太字\x1b[0m",
	// One cell with more text than readRow's first guess of four
	// bytes a cell.
	"a" + strings.Repeat("́", 30) + " x",
	// A wide character that does not fit at the end of the row.
	strings.Repeat("-", 39) + "漢",
	"\x1b[44m\x1b[K",
}, "\r\n")

func TestReadRowMatchesCells(t *testing.T) {
	vt, err := New(Options{Cols: 40, Rows: 9, TermName: "xterm-ghostty"})
	if err != nil {
		t.Fatal(err)
	}
	defer vt.Close()
	vt.Write([]byte(styled))
	g := Geometry{Cols: 40, Rows: 9, CellW: 10, CellH: 20, PixW: 400, PixH: 180}
	if err := vt.SelectPress(52, 30, 0, g); err != nil {
		t.Fatal(err)
	}
	if err := vt.SelectDrag(255, 70, false, g); err != nil {
		t.Fatal(err)
	}

	want := syncSlow(t, vt)
	got := screen.New(1, 1)
	// Twice: the second time readRow keeps the strings it made the
	// first time.
	for i := range 2 {
		vt.sel.changed = true // read every row
		if _, err := vt.Sync(got); err != nil {
			t.Fatal(err)
		}
		if got.Width != want.Width || got.Height != want.Height {
			t.Fatalf("size %dx%d, want %dx%d", got.Width, got.Height, want.Width, want.Height)
		}
		for y := range want.Height {
			for x := range want.Width {
				if g, w := got.Cell(y, x), want.Cell(y, x); g != w {
					t.Errorf("pass %d cell (%d, %d) = %+v, want %+v", i, y, x, g, w)
				}
			}
		}
	}
	// The first line is 41 columns wide and wraps, so look for the
	// long cell in every row.
	long := false
	for y := range want.Height {
		long = long || strings.HasPrefix(want.Text(y), "a"+strings.Repeat("\u0301", 30))
	}
	if !long {
		t.Error("no row starts with the long cell")
	}
}

// TestReadRowRandom compares readRow with the per-cell reader on random
// screens made of what it treats specially: runs of equal cells, runs of
// one style, and changes between them.
func TestReadRowRandom(t *testing.T) {
	pieces := []string{
		"a", "b", " ", "aaaa", "word", "漢", "漢漢", "e\u0301", "e\u0301e\u0302", "👍🏽", "é",
		"\x1b[0m", "\x1b[1m", "\x1b[31m", "\x1b[38;2;1;2;3m", "\x1b[7m", "\x1b[4:3;58;5;9m", "\x1b[2m",
		"\x1b[41m", "\x1b[48;2;4;5;6m", "\x1b[49m",
		"\x1b[K", "\x1b[1K", "\x1b[3X", "\x1b[2C", "\x1b[5D", "\r\n", "\x1b[2;3H", "\x1b[2P", "\x1b[2@",
		"\x1b]8;;http://x/\x1b\\l", "\x1b]8;;\x1b\\",
	}
	rng := rand.New(rand.NewSource(1))
	for n := range 300 {
		vt, err := New(Options{Cols: 1 + rng.Intn(24), Rows: 4})
		if err != nil {
			t.Fatal(err)
		}
		got := screen.New(1, 1)
		var in string
		// Several syncs, so that readRow also finds old cells.
		for range 4 {
			for range 30 {
				p := pieces[rng.Intn(len(pieces))]
				in += p
				vt.Write([]byte(p))
			}
			if _, err := vt.Sync(got); err != nil {
				t.Fatal(err)
			}
			want := syncSlow(t, vt)
			for y := range want.Height {
				if !slices.Equal(got.Row(y), want.Row(y)) {
					t.Fatalf("screen %d, row %d after %q:\n got %+v\nwant %+v", n, y, in, got.Row(y), want.Row(y))
				}
			}
		}
		vt.Close()
	}
}

// fill writes a screenful of colored text, as a busy program would.
func fill(vt *Terminal, cols, rows int) {
	var b strings.Builder
	b.WriteString("\x1b[H")
	for y := range rows {
		for x := 0; x < cols; x += 10 {
			fmt.Fprintf(&b, "\x1b[38;5;%dm%-10.10s", (x+y)%256, fmt.Sprintf("r%dc%d", y, x))
		}
		if y < rows-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\x1b[0m")
	vt.Write([]byte(b.String()))
}

// BenchmarkSyncRows reads a full 200x60 screen of colored text, with
// readRow ("row") and with the per-cell reader it replaced ("cell").
// Each iteration reads all 12000 cells.
func BenchmarkSyncRows(b *testing.B) {
	const cols, rows = 200, 60
	for _, kind := range []string{"row", "cell"} {
		b.Run(kind, func(b *testing.B) {
			vt, err := New(Options{Cols: cols, Rows: rows, TermName: "xterm-ghostty"})
			if err != nil {
				b.Fatal(err)
			}
			defer vt.Close()
			fill(vt, cols, rows)
			if err := vt.rs.Update(vt.t); err != nil {
				b.Fatal(err)
			}
			colors, err := vt.rs.Colors()
			if err != nil {
				b.Fatal(err)
			}
			s := screen.New(cols, rows)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if kind == "row" {
					err = vt.syncRows(s, true, &colors.Palette)
				} else {
					err = vt.syncRowsSlow(s, &colors.Palette)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*cols*rows), "ns/cell")
		})
	}
}

// BenchmarkWriteSync feeds 1000 lines like `seq` prints and syncs after
// every 4 KiB, as dtty does when a program prints a lot.
func BenchmarkWriteSync(b *testing.B) {
	var out strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&out, "%d\r\n", 100000+i)
	}
	data := []byte(out.String())
	vt, err := New(Options{Cols: 200, Rows: 60, TermName: "xterm-ghostty"})
	if err != nil {
		b.Fatal(err)
	}
	defer vt.Close()
	s := screen.New(1, 1)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		for p := data; len(p) > 0; {
			n := min(len(p), 4096)
			vt.Write(p[:n])
			p = p[n:]
			if _, err := vt.Sync(s); err != nil {
				b.Fatal(err)
			}
		}
	}
}
