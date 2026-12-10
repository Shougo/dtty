// Package screen holds what dtty draws: a grid of cells with their colors
// and attributes resolved, the cursor, and which rows changed.
//
// It has no dependency on libghostty or on any graphics library. Package
// vt fills it from libghostty's render state, and package paint draws it,
// so drawing can be tested without a terminal or a window.
package screen

import "slices"

// Color is a 24-bit RGB value, 0xRRGGBB.
type Color uint32

// RGB returns the components of c.
func (c Color) RGB() (r, g, b uint8) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c)
}

// Underline is the underline style of a cell.
type Underline uint8

const (
	UnderlineNone Underline = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Cell is one grid cell, with its colors already resolved (palette,
// defaults and reverse video applied).
type Cell struct {
	// Text is the grapheme shown in the cell; "" for an empty cell and
	// for the right half of a double-width character.
	Text string
	// Width is 1 or 2 for a cell that starts a character, 0 for the
	// right half of a double-width character.
	Width int

	FG, BG    Color
	SP        Color // underline color
	Bold      bool
	Italic    bool
	Faint     bool
	Invisible bool
	Strike    bool
	Overline  bool
	Underline Underline
}

// CursorShape is how the cursor is drawn.
type CursorShape uint8

const (
	CursorBlock CursorShape = iota
	CursorBar
	CursorUnderline
	CursorBlockHollow
)

// Cursor is the cursor state for drawing.
type Cursor struct {
	Row, Col int
	// Visible is false when the program hid the cursor or the cursor is
	// outside the viewport (scrolled back).
	Visible bool
	Shape   CursorShape
	Blink   bool
	// Color is the cursor color set by the program (OSC 12), if HasColor.
	Color    Color
	HasColor bool
}

// Screen is the drawing state. It is not safe for concurrent use.
type Screen struct {
	Width, Height int
	rows          [][]Cell
	dirty         []bool

	Cursor               Cursor
	DefaultFG, DefaultBG Color
	// CursorText is the color of the text under a block cursor, if
	// HasCursorText; otherwise the cell's background color is used.
	CursorText    Color
	HasCursorText bool
	// PasswordInput draws the cursor as a padlock: the program is
	// probably reading a password (see pty.PasswordInput).
	PasswordInput bool

	// Images are the images on screen, in drawing order (by layer, then
	// by Z). ImageGen changes whenever Images is replaced.
	Images   []Image
	ImageGen uint64

	// Link are the cells of the link under the mouse pointer, drawn
	// underlined (see package link). Whoever changes it must mark the
	// rows of the old and the new spans dirty.
	Link []Span
}

// Span is the cells Start to End (exclusive) of a row.
type Span struct {
	Row, Start, End int
}

// InLink reports whether the cell at (row, col) is part of Link.
func (s *Screen) InLink(row, col int) bool {
	for _, sp := range s.Link {
		if sp.Row == row && col >= sp.Start && col < sp.End {
			return true
		}
	}
	return false
}

// SetLink replaces Link and marks the rows of the old and new spans
// dirty. It reports whether Link changed.
func (s *Screen) SetLink(spans []Span) bool {
	if slices.Equal(s.Link, spans) {
		return false
	}
	for _, sp := range s.Link {
		s.MarkDirty(sp.Row)
	}
	for _, sp := range spans {
		s.MarkDirty(sp.Row)
	}
	s.Link = spans
	return true
}

// New returns a blank screen of the given size.
func New(width, height int) *Screen {
	s := &Screen{DefaultFG: 0xffffff, DefaultBG: 0x000000}
	s.Resize(width, height)
	return s
}

// Resize changes the grid size. Every row becomes dirty; the contents
// are kept where they fit, until the next fill replaces them.
func (s *Screen) Resize(width, height int) {
	width, height = max(width, 1), max(height, 1)
	rows := make([][]Cell, height)
	for r := range rows {
		rows[r] = make([]Cell, width)
		n := 0
		if r < len(s.rows) {
			n = copy(rows[r], s.rows[r])
		}
		for c := n; c < width; c++ {
			rows[r][c] = Cell{Width: 1, FG: s.DefaultFG, BG: s.DefaultBG}
		}
	}
	s.Width, s.Height, s.rows = width, height, rows
	s.Link = nil
	s.dirty = make([]bool, height)
	s.MarkAllDirty()
}

// Row returns the cells of a row, for reading or filling. A caller that
// changes a row must call MarkDirty.
func (s *Screen) Row(row int) []Cell { return s.rows[row] }

// Cell returns one cell.
func (s *Screen) Cell(row, col int) Cell { return s.rows[row][col] }

// MarkDirty records that a row must be painted again.
func (s *Screen) MarkDirty(row int) {
	if row >= 0 && row < len(s.dirty) {
		s.dirty[row] = true
	}
}

// MarkAllDirty records that every row must be painted again.
func (s *Screen) MarkAllDirty() {
	for i := range s.dirty {
		s.dirty[i] = true
	}
}

// TakeDirty returns the rows to paint, in order, and forgets them.
func (s *Screen) TakeDirty() []int {
	var out []int
	for i, d := range s.dirty {
		if d {
			out = append(out, i)
			s.dirty[i] = false
		}
	}
	return out
}

// Text returns the text of a row with trailing blanks removed, for tests
// and debugging.
func (s *Screen) Text(row int) string {
	var b []byte
	for _, c := range s.rows[row] {
		switch {
		case c.Width == 0:
		case c.Text == "":
			b = append(b, ' ')
		default:
			b = append(b, c.Text...)
		}
	}
	end := len(b)
	for end > 0 && b[end-1] == ' ' {
		end--
	}
	return string(b[:end])
}
