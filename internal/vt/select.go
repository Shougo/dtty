package vt

import (
	"time"

	ghostty "go.mitchellh.com/libghostty"
)

// Geometry is the drawn grid, in pixels, for turning pointer positions
// into cells. The grid starts at the top-left corner of the window; the
// window may be larger than the grid (the rest is padding).
type Geometry struct {
	Cols, Rows   int
	CellW, CellH int
	// PixW and PixH are the window size in pixels.
	PixW, PixH int
}

// Cell returns the cell under the pixel position (x, y), clamped to the
// grid.
func (g Geometry) Cell(x, y float64) (col, row int) {
	col, row = 0, 0
	if g.CellW > 0 && x > 0 {
		col = int(x) / g.CellW
	}
	if g.CellH > 0 && y > 0 {
		row = int(y) / g.CellH
	}
	return min(max(col, 0), max(g.Cols-1, 0)), min(max(row, 0), max(g.Rows-1, 0))
}

// Double and triple clicks must follow each other within this time and
// distance (pixels), as in GTK's defaults.
const (
	repeatInterval = 400 * time.Millisecond
	repeatDistance = 5.0
)

// selection holds libghostty's selection gesture: it turns presses,
// drags and releases into selections (by cell, word on a double click,
// line on a triple click) and asks for autoscroll when the pointer
// leaves the grid while dragging.
type selection struct {
	gesture *ghostty.SelectionGesture
	press   *ghostty.SelectionGestureEvent
	drag    *ghostty.SelectionGestureEvent
	release *ghostty.SelectionGestureEvent
	tick    *ghostty.SelectionGestureEvent
	// changed is set when the selection changed, so that the next Sync
	// repaints every row.
	changed bool
}

func newSelection() (*selection, error) {
	s := &selection{}
	var err error
	if s.gesture, err = ghostty.NewSelectionGesture(); err != nil {
		return nil, err
	}
	for _, e := range []struct {
		p *(*ghostty.SelectionGestureEvent)
		t ghostty.SelectionGestureEventType
	}{
		{&s.press, ghostty.SelectionGestureEventTypePress},
		{&s.drag, ghostty.SelectionGestureEventTypeDrag},
		{&s.release, ghostty.SelectionGestureEventTypeRelease},
		{&s.tick, ghostty.SelectionGestureEventTypeAutoscrollTick},
	} {
		if *e.p, err = ghostty.NewSelectionGestureEvent(e.t); err != nil {
			return s, err
		}
	}
	if err := s.press.SetRepeatIntervalNS(uint64(repeatInterval)); err != nil {
		return s, err
	}
	if err := s.press.SetRepeatDistance(repeatDistance); err != nil {
		return s, err
	}
	return s, nil
}

func (s *selection) close(t *ghostty.Terminal) {
	for _, e := range []*ghostty.SelectionGestureEvent{s.press, s.drag, s.release, s.tick} {
		e.Close()
	}
	if s.gesture != nil {
		s.gesture.Close(t)
	}
}

func (g Geometry) gesture() ghostty.SelectionGestureGeometry {
	return ghostty.SelectionGestureGeometry{
		Columns:      uint32(max(1, g.Cols)),
		CellWidth:    uint32(max(1, g.CellW)),
		ScreenHeight: uint32(max(1, g.PixH)),
	}
}

// viewportRef returns the grid reference of a viewport cell.
func (vt *Terminal) viewportRef(col, row int) (*ghostty.GridRef, error) {
	return vt.t.GridRef(ghostty.Point{Tag: ghostty.PointTagViewport, X: uint16(col), Y: uint32(row)})
}

// apply makes sel the terminal's selection (nil clears it).
func (vt *Terminal) apply(sel *ghostty.Selection) error {
	if sel == nil {
		old, err := vt.t.Selection()
		if err != nil || old == nil {
			return err
		}
	}
	vt.sel.changed = true
	return vt.t.SetSelection(sel)
}

// SelectPress starts a selection gesture with the left button at pixel
// position (x, y). A single click clears the selection; a double click
// selects a word and a triple click a line. now is the event time, for
// telling double clicks from two clicks.
func (vt *Terminal) SelectPress(x, y float64, now time.Duration, g Geometry) error {
	col, row := g.Cell(x, y)
	ref, err := vt.viewportRef(col, row)
	if err != nil {
		return err
	}
	e := vt.sel.press
	if err := e.SetRef(ref); err != nil {
		return err
	}
	if err := e.SetPosition(ghostty.SurfacePosition{X: x, Y: y}); err != nil {
		return err
	}
	if err := e.SetTimeNS(uint64(now)); err != nil {
		return err
	}
	sel, err := vt.sel.gesture.Event(vt.t, e)
	if err != nil {
		return err
	}
	return vt.apply(sel)
}

// SelectDrag extends the selection to the pointer at (x, y). rect asks
// for a rectangular (block) selection.
func (vt *Terminal) SelectDrag(x, y float64, rect bool, g Geometry) error {
	col, row := g.Cell(x, y)
	ref, err := vt.viewportRef(col, row)
	if err != nil {
		return err
	}
	e := vt.sel.drag
	if err := e.SetRef(ref); err != nil {
		return err
	}
	if err := e.SetPosition(ghostty.SurfacePosition{X: x, Y: y}); err != nil {
		return err
	}
	if err := e.SetGeometry(g.gesture()); err != nil {
		return err
	}
	if err := e.SetRectangle(rect); err != nil {
		return err
	}
	sel, err := vt.sel.gesture.Event(vt.t, e)
	if err != nil || sel == nil {
		return err
	}
	return vt.apply(sel)
}

// SelectRelease ends the gesture. It reports whether the gesture made a
// selection (a drag, or a double or triple click), which dtty then
// copies.
func (vt *Terminal) SelectRelease(x, y float64, g Geometry) (bool, error) {
	col, row := g.Cell(x, y)
	ref, err := vt.viewportRef(col, row)
	if err != nil {
		return false, err
	}
	if err := vt.sel.release.SetRef(ref); err != nil {
		return false, err
	}
	if _, err := vt.sel.gesture.Event(vt.t, vt.sel.release); err != nil {
		return false, err
	}
	sel, err := vt.t.Selection()
	return sel != nil, err
}

// Autoscroll reports in which direction the viewport should scroll while
// a selection is dragged past the top (-1) or the bottom (1) of the grid,
// or 0.
func (vt *Terminal) Autoscroll() int {
	a, err := vt.sel.gesture.Autoscroll(vt.t)
	if err != nil {
		return 0
	}
	switch a {
	case ghostty.SelectionGestureAutoscrollUp:
		return -1
	case ghostty.SelectionGestureAutoscrollDown:
		return 1
	}
	return 0
}

// AutoscrollTick scrolls the viewport rows rows (at least one) while the
// pointer is held past the grid's edge and extends the selection to the
// rows that scrolled in. Call it periodically while Autoscroll is not 0.
//
// libghostty's tick event extends the selection and, as the tests show,
// moves the viewport one row. The remaining rows are scrolled here, and
// the selection is then extended with a drag event, which does not move
// the viewport (a second tick would scroll one row too many).
func (vt *Terminal) AutoscrollTick(x, y float64, rect bool, g Geometry, rows int) error {
	dir := vt.Autoscroll()
	before := vt.ViewportOffset()
	if err := vt.tick(x, y, rect, g); err != nil {
		return err
	}
	vt.sel.changed = true
	moved := vt.ViewportOffset() - before
	if moved < 0 {
		moved = -moved
	}
	rows = max(rows, 1)
	if dir == 0 || moved >= rows {
		return nil
	}
	if err := vt.t.ScrollViewportDelta(dir * (rows - moved)); err != nil {
		return err
	}
	return vt.SelectDrag(x, y, rect, g)
}

// tick sends one autoscroll tick to the selection gesture.
func (vt *Terminal) tick(x, y float64, rect bool, g Geometry) error {
	col, row := g.Cell(x, y)
	e := vt.sel.tick
	if err := e.SetPosition(ghostty.SurfacePosition{X: x, Y: y}); err != nil {
		return err
	}
	if err := e.SetViewport(ghostty.PointCoordinate{X: uint16(col), Y: uint32(row)}); err != nil {
		return err
	}
	if err := e.SetGeometry(g.gesture()); err != nil {
		return err
	}
	if err := e.SetRectangle(rect); err != nil {
		return err
	}
	sel, err := vt.sel.gesture.Event(vt.t, e)
	if err != nil || sel == nil {
		return err
	}
	return vt.apply(sel)
}

// ViewportOffset returns how many rows from the top of the scrollback
// the viewport starts (-1 if unknown).
func (vt *Terminal) ViewportOffset() int {
	sb, err := vt.t.Scrollbar()
	if err != nil {
		return -1
	}
	return int(sb.Offset)
}

// ClearSelection removes the selection, if any.
func (vt *Terminal) ClearSelection() {
	vt.sel.gesture.Reset(vt.t)
	vt.apply(nil)
}

// HasSelection reports whether some text is selected.
func (vt *Terminal) HasSelection() bool {
	sel, err := vt.t.Selection()
	return err == nil && sel != nil
}

// SelectionText returns the selected text as Ghostty copies it: plain
// text, soft-wrapped lines joined, trailing blanks removed. ok is false
// when nothing is selected.
func (vt *Terminal) SelectionText() (text string, ok bool, err error) {
	sel, err := vt.t.Selection()
	if err != nil || sel == nil {
		// Terminal.Selection returns nil for no selection; a nil
		// selection given to the formatter would format the whole
		// screen.
		return "", false, err
	}
	f, err := ghostty.NewFormatter(vt.t,
		ghostty.WithFormatterFormat(ghostty.FormatterFormatPlain),
		ghostty.WithFormatterUnwrap(true),
		ghostty.WithFormatterTrim(true),
		ghostty.WithFormatterSelection(sel))
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	text, err = f.FormatString()
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}
