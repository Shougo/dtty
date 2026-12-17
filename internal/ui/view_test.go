package ui

import (
	"reflect"
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"

	"github.com/Shougo/dtty/internal/screen"
)

// grid returns a grid whose rows read "r0", "r1"... and whose cursor
// is at row cur.
func grid(cols, rows, cur int) *screen.Screen {
	g := screen.New(cols, rows)
	g.DefaultBG = 0x112233
	for r := range rows {
		row := g.Row(r)
		for c := range row {
			row[c] = screen.Cell{Width: 1, FG: g.DefaultFG, BG: g.DefaultBG}
		}
		for i, ch := range "r" + itoa(r) {
			if i < cols {
				row[i].Text = string(ch)
			}
		}
	}
	g.Cursor = screen.Cursor{Row: cur, Col: 0, Visible: true}
	return g
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func rows(s *screen.Screen) []string {
	var out []string
	for r := range s.Height {
		out = append(out, s.Text(r))
	}
	return out
}

func TestViewSameSize(t *testing.T) {
	g := grid(10, 4, 2)
	s := screen.New(1, 1)
	var v view
	if !v.update(s, g, viewSize{10, 4, 8, 16}, 8, 16) {
		t.Fatal("no change reported")
	}
	if got := rows(s); !reflect.DeepEqual(got, []string{"r0", "r1", "r2", "r3"}) {
		t.Errorf("rows %q", got)
	}
	if s.Cursor != g.Cursor {
		t.Errorf("cursor %+v", s.Cursor)
	}
}

func TestViewLetterbox(t *testing.T) {
	g := grid(4, 2, 1)
	s := screen.New(1, 1)
	var v view
	v.update(s, g, viewSize{8, 4, 8, 16}, 8, 16)
	if s.Width != 8 || s.Height != 4 {
		t.Fatalf("size %dx%d", s.Width, s.Height)
	}
	if got := rows(s); !reflect.DeepEqual(got, []string{"r0", "r1", "", ""}) {
		t.Errorf("rows %q", got)
	}
	for _, c := range []screen.Cell{s.Cell(0, 6), s.Cell(3, 0)} {
		if c.BG != g.DefaultBG || c.Text != "" {
			t.Errorf("letterbox cell %+v", c)
		}
	}
}

func TestViewCrop(t *testing.T) {
	g := grid(10, 60, 50)
	s := screen.New(1, 1)
	var v view
	v.update(s, g, viewSize{5, 20, 8, 16}, 8, 16)
	// The cursor is on the last row shown.
	if v.off != 31 || s.Cursor.Row != 19 || !s.Cursor.Visible {
		t.Fatalf("off %d, cursor %+v", v.off, s.Cursor)
	}
	if s.Text(0) != "r31" || s.Text(19) != "r50" {
		t.Errorf("rows %q", rows(s))
	}
	// The cursor near the top: the top rows.
	g.Cursor.Row = 3
	g.MarkAllDirty()
	v.update(s, g, viewSize{5, 20, 8, 16}, 8, 16)
	if v.off != 0 || s.Cursor.Row != 3 || s.Text(0) != "r0" {
		t.Errorf("off %d, cursor %+v, row 0 %q", v.off, s.Cursor, s.Text(0))
	}
	// A cursor right of the columns shown is hidden.
	g.Cursor.Col = 7
	v.update(s, g, viewSize{5, 20, 8, 16}, 8, 16)
	if s.Cursor.Visible {
		t.Error("cursor past the right edge shown")
	}
}

func TestViewWideCut(t *testing.T) {
	g := grid(4, 1, 0)
	g.Row(0)[1] = screen.Cell{Text: "漢", Width: 2}
	g.Row(0)[2] = screen.Cell{Width: 0}
	s := screen.New(1, 1)
	var v view
	v.update(s, g, viewSize{2, 1, 8, 16}, 8, 16)
	if c := s.Cell(0, 1); c.Width != 1 || c.Text != "" {
		t.Errorf("half a wide character left: %+v", c)
	}
}

func TestViewImages(t *testing.T) {
	g := grid(10, 60, 50)
	b := &screen.Bitmap{W: 1, H: 1, Pix: make([]byte, 4)}
	g.Images = []screen.Image{{Bitmap: b, X: 20, Y: 40 * 20, W: 10, H: 40, SrcW: 1, SrcH: 1}}
	g.ImageGen++
	s := screen.New(1, 1)
	var v view
	// Grid cells 10x20, client cells 5x10, 20 rows shown from row 31.
	v.update(s, g, viewSize{10, 20, 5, 10}, 10, 20)
	if len(s.Images) != 1 {
		t.Fatalf("images %+v", s.Images)
	}
	im := s.Images[0]
	if im.X != 10 || im.Y != (40-31)*10 || im.W != 5 || im.H != 20 {
		t.Errorf("image %+v", im)
	}
}

// TestViewIncremental: updating a view after any changes of the grid
// and of the client's size shows what a fresh view of the same grid
// shows.
func TestViewIncremental(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		g := grid(pbt.IntRange(1, 12).Draw(pt, "cols"), pbt.IntRange(1, 12).Draw(pt, "rows"), 0)
		s := screen.New(1, 1)
		var v view
		vs := viewSize{pbt.IntRange(1, 12).Draw(pt, "view cols"), pbt.IntRange(1, 12).Draw(pt, "view rows"), 8, 16}
		v.update(s, g, vs, 8, 16)
		for range pbt.IntRange(1, 10).Draw(pt, "steps") {
			switch pbt.IntRange(0, 3).Draw(pt, "op") {
			case 0: // a row changes
				r := pbt.IntRange(0, g.Height-1).Draw(pt, "row")
				c := pbt.IntRange(0, g.Width-1).Draw(pt, "col")
				g.Row(r)[c].Text = pbt.SampledFrom([]string{"x", "y", ""}).Draw(pt, "text")
				g.MarkDirty(r)
			case 1: // the cursor moves
				g.Cursor.Row = pbt.IntRange(0, g.Height-1).Draw(pt, "cursor row")
				g.Cursor.Col = pbt.IntRange(0, g.Width-1).Draw(pt, "cursor col")
			case 2: // the client resizes
				vs.cols = pbt.IntRange(1, 12).Draw(pt, "view cols")
				vs.rows = pbt.IntRange(1, 12).Draw(pt, "view rows")
			case 3: // the grid resizes (another client is active)
				g = grid(pbt.IntRange(1, 12).Draw(pt, "cols"), pbt.IntRange(1, 12).Draw(pt, "rows"),
					0)
			}
			v.update(s, g, vs, 8, 16)
		}
		fresh := screen.New(1, 1)
		var fv view
		g.MarkAllDirty()
		fv.update(fresh, g, vs, 8, 16)
		if got, want := strings.Join(rows(s), "|"), strings.Join(rows(fresh), "|"); got != want {
			pt.Fatalf("incremental %q, fresh %q", got, want)
		}
		if s.Cursor != fresh.Cursor {
			pt.Fatalf("cursor %+v, fresh %+v", s.Cursor, fresh.Cursor)
		}
	}, pbt.Checks(2000))
}
