package vt

import (
	"testing"
	"time"

	"github.com/Shougo/dtty/internal/screen"
)

// geom is newTerm's 20x4 grid with 10x20 pixel cells.
var geom = Geometry{Cols: 20, Rows: 4, CellW: 10, CellH: 20, PixW: 200, PixH: 80}

func TestGeometryCell(t *testing.T) {
	for _, c := range []struct {
		x, y     float64
		col, row int
	}{
		{0, 0, 0, 0},
		{19.9, 39.9, 1, 1},
		{-5, -30, 0, 0},   // above and left of the window
		{500, 500, 19, 3}, // beyond the grid
		{199, 79, 19, 3},
	} {
		if col, row := geom.Cell(c.x, c.y); col != c.col || row != c.row {
			t.Errorf("Cell(%v, %v) = %d, %d; want %d, %d", c.x, c.y, col, row, c.col, c.row)
		}
	}
}

func TestSelectDrag(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Write([]byte("hello world\r\nsecond line"))
	vt.Sync(s)

	if err := vt.SelectPress(2, 10, 0, geom); err != nil {
		t.Fatal(err)
	}
	if vt.HasSelection() {
		t.Error("a press alone selected something")
	}
	if err := vt.SelectDrag(46, 10, false, geom); err != nil {
		t.Fatal(err)
	}
	ok, err := vt.SelectRelease(46, 10, geom)
	if err != nil || !ok {
		t.Fatalf("release: selected=%v err=%v", ok, err)
	}
	text, ok, err := vt.SelectionText()
	if err != nil || !ok || text != "hello" {
		t.Errorf("SelectionText = %q, %v, %v; want hello", text, ok, err)
	}

	// The selected cells are drawn in reverse colors.
	if _, err := vt.Sync(s); err != nil {
		t.Fatal(err)
	}
	for col := range 7 {
		c := s.Cell(0, col)
		sel := c.FG == s.DefaultBG && c.BG == s.DefaultFG
		if sel != (col < 5) {
			t.Errorf("cell %d %q: selected=%v", col, c.Text, sel)
		}
	}

	// A plain click clears the selection.
	vt.SelectPress(30, 50, time.Second, geom)
	if ok, _ := vt.SelectRelease(30, 50, geom); ok || vt.HasSelection() {
		t.Error("click kept the selection")
	}
	vt.Sync(s)
	if c := s.Cell(0, 0); c.FG != s.DefaultFG {
		t.Errorf("cell still selected after click: %+v", c)
	}
}

func TestSelectMultiLine(t *testing.T) {
	vt := newTerm(t, nil)
	vt.Write([]byte("hello world\r\nsecond line"))
	vt.SelectPress(60, 10, 0, geom) // "w" of world
	// The cell under the pointer is selected once the pointer is past
	// its middle, as in Ghostty: x=56 is in the right half of "d".
	vt.SelectDrag(56, 30, false, geom)
	vt.SelectRelease(56, 30, geom)
	if text, _, _ := vt.SelectionText(); text != "world\nsecond" {
		t.Errorf("SelectionText = %q", text)
	}
}

func TestSelectDoubleClickWord(t *testing.T) {
	vt := newTerm(t, nil)
	vt.Write([]byte("hello world"))
	for i, at := range []time.Duration{time.Second, time.Second + 100*time.Millisecond} {
		if err := vt.SelectPress(75, 10, at, geom); err != nil {
			t.Fatal(err)
		}
		ok, err := vt.SelectRelease(75, 10, geom)
		if err != nil || ok != (i == 1) {
			t.Fatalf("click %d: selected=%v err=%v", i+1, ok, err)
		}
	}
	if text, _, _ := vt.SelectionText(); text != "world" {
		t.Errorf("double click selected %q", text)
	}
	vt.ClearSelection()
	if vt.HasSelection() {
		t.Error("ClearSelection left a selection")
	}
	if _, ok, _ := vt.SelectionText(); ok {
		t.Error("SelectionText without a selection")
	}
}

func TestSelectionColors(t *testing.T) {
	fg, bg := screen.Color(0x111111), screen.Color(0xeeeeee)
	vt, err := New(Options{Cols: 20, Rows: 4, Selection: SelectionColors{Foreground: &fg, Background: &bg}})
	if err != nil {
		t.Fatal(err)
	}
	defer vt.Close()
	s := screen.New(1, 1)
	vt.Write([]byte("hello"))
	vt.SelectPress(2, 10, 0, geom)
	vt.SelectDrag(26, 10, false, geom)
	vt.Sync(s)
	if c := s.Cell(0, 1); c.FG != fg || c.BG != bg {
		t.Errorf("selected cell = %+v", c)
	}
	if c := s.Cell(0, 4); c.FG == fg {
		t.Errorf("unselected cell = %+v", c)
	}
}

func TestEncodeMouse(t *testing.T) {
	vt := newTerm(t, nil)
	if vt.MouseTracking() {
		t.Fatal("tracking before the program asked")
	}
	vt.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	if !vt.MouseTracking() {
		t.Fatal("no tracking after ?1000h")
	}
	for _, c := range []struct {
		name string
		e    MouseEvent
		want string
	}{
		{"press", MouseEvent{Action: MousePress, Button: MouseLeft, X: 0, Y: 0}, "\x1b[<0;1;1M"},
		{"release", MouseEvent{Action: MouseRelease, Button: MouseLeft, X: 35, Y: 45}, "\x1b[<0;4;3m"},
		{"right", MouseEvent{Action: MousePress, Button: MouseRight, X: 0, Y: 0}, "\x1b[<2;1;1M"},
		{"wheel up", MouseEvent{Action: MousePress, Button: WheelUp, X: 0, Y: 0}, "\x1b[<64;1;1M"},
		{"wheel down", MouseEvent{Action: MousePress, Button: WheelDown, X: 0, Y: 0}, "\x1b[<65;1;1M"},
		{"ctrl", MouseEvent{Action: MousePress, Button: MouseLeft, Mods: ModCtrl, X: 0, Y: 0}, "\x1b[<16;1;1M"},
		// Mode 1000 does not report motion.
		{"motion", MouseEvent{Action: MouseMotion, X: 50, Y: 50}, ""},
	} {
		got, err := vt.EncodeMouse(c.e, geom)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if string(got) != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	// Mode 1003 reports all motion.
	vt.Write([]byte("\x1b[?1003h"))
	if got, _ := vt.EncodeMouse(MouseEvent{Action: MouseMotion, X: 15, Y: 5}, geom); string(got) != "\x1b[<35;2;1M" {
		t.Errorf("motion in 1003 = %q", got)
	}
	vt.Write([]byte("\x1b[?1003l\x1b[?1000l"))
	if vt.MouseTracking() {
		t.Error("tracking after ?1000l")
	}
}

func TestWheelArrows(t *testing.T) {
	vt := newTerm(t, nil)
	if vt.WheelSendsArrows() {
		t.Error("arrows on the primary screen")
	}
	vt.Write([]byte("\x1b[?1049h"))
	if !vt.WheelSendsArrows() {
		t.Fatal("no arrows on the alternate screen")
	}
	if got, _ := vt.EncodeArrows(-2); string(got) != "\x1b[A\x1b[A" {
		t.Errorf("EncodeArrows(-2) = %q", got)
	}
	vt.Write([]byte("\x1b[?1h")) // application cursor keys
	if got, _ := vt.EncodeArrows(3); string(got) != "\x1bOB\x1bOB\x1bOB" {
		t.Errorf("EncodeArrows(3) in DECCKM = %q", got)
	}
	vt.Write([]byte("\x1b[?1007l"))
	if vt.WheelSendsArrows() {
		t.Error("arrows with alternate scroll mode off")
	}
}

// Scrolling while dragging extends the selection into the scrollback.
func TestSelectDragScroll(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	for i := range 10 {
		vt.Write([]byte("line" + string(rune('0'+i)) + "\r\n"))
	}
	vt.Write([]byte("last"))
	// The viewport shows line7 line8 line9 last.
	vt.Sync(s)
	if got := s.Text(0); got != "line7" {
		t.Fatalf("row 0 = %q", got)
	}
	// Dragging up selects the pressed cell only when the press was in its
	// right half, as in Ghostty.
	vt.SelectPress(8, 70, 0, geom) // "l" of last
	vt.SelectDrag(2, 50, false, geom)
	vt.Scroll(-3)
	if err := vt.SelectDrag(2, 10, false, geom); err != nil {
		t.Fatal(err)
	}
	if ok, err := vt.SelectRelease(2, 10, geom); err != nil || !ok {
		t.Fatalf("release: %v %v", ok, err)
	}
	vt.Sync(s)
	if got := s.Text(0); got != "line4" {
		t.Errorf("row 0 after scrolling = %q", got)
	}
	text, _, _ := vt.SelectionText()
	if text != "line4\nline5\nline6\nline7\nline8\nline9\nl" {
		t.Errorf("SelectionText = %q", text)
	}
}

// Dragging past the top edge asks for autoscroll, and each tick moves
// the viewport up and extends the selection.
func TestAutoscroll(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	for i := range 10 {
		vt.Write([]byte("line" + string(rune('0'+i)) + "\r\n"))
	}
	vt.Write([]byte("last"))
	vt.Sync(s)
	start := vt.ViewportOffset()
	vt.SelectPress(2, 70, 0, geom)
	vt.SelectDrag(2, -1, false, geom)
	if got := vt.Autoscroll(); got != -1 {
		t.Fatalf("Autoscroll = %d after dragging above the window, want -1", got)
	}
	for range 2 {
		if err := vt.AutoscrollTick(2, -1, false, geom, 1); err != nil {
			t.Fatal(err)
		}
	}
	if got := vt.ViewportOffset(); got >= start {
		t.Errorf("viewport offset %d, was %d: no scroll", got, start)
	}
	// A faster tick scrolls several rows at once.
	mid := vt.ViewportOffset()
	if err := vt.AutoscrollTick(2, -1, false, geom, 3); err != nil {
		t.Fatal(err)
	}
	if got := vt.ViewportOffset(); mid-got != 3 {
		t.Errorf("tick of 3 rows moved from %d to %d", mid, got)
	}
	vt.Sync(s)
	text, _, _ := vt.SelectionText()
	if want := s.Text(0); len(text) < len(want) || text[:len(want)] != want {
		t.Errorf("selection %q does not start at the top row %q", text, want)
	}
}
