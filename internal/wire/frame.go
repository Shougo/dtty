package wire

import (
	"fmt"
	"math"

	"github.com/Shougo/dtty/internal/screen"
)

// Frame is the screen state the daemon pushes to a client (4.7): the
// rows that changed since the client's last frame, and the rest of the
// state, which is small. With Full set it is a snapshot (4.9): Lines
// hold every row and Images is set.
type Frame struct {
	Full          bool
	Width, Height int
	// CellW and CellH are the cell size of the terminal, in pixels:
	// the active client's (4.10). Images are placed in these pixels.
	CellW, CellH int
	Lines        []Line

	Cursor               screen.Cursor
	DefaultFG, DefaultBG screen.Color
	PasswordInput        bool

	// Flags the client reads while handling input (4.5).
	MouseTracking    bool
	WheelSendsArrows bool
	AltScreen        bool
	HasSelection     bool
	Autoscroll       int

	// Title is set if HasTitle: the title changed.
	Title    string
	HasTitle bool
	Bell     bool
	// Attention: the program wants the user (vt.TakeAttention).
	Attention bool

	// Images replace the client's images if HasImages. The bitmaps they
	// refer to were sent before, in Bitmap messages.
	Images    []Placement
	HasImages bool
}

// Line is one row of the grid.
type Line struct {
	Row   int
	Cells []screen.Cell
}

// Placement is a screen.Image whose bitmap is named by id.
type Placement struct {
	Bitmap uint64
	Layer  screen.ImageLayer
	Z      int32

	X, Y, W, H             int
	SrcX, SrcY, SrcW, SrcH int
}

// Bits of the frame's flags.
const (
	fFull = 1 << iota
	fPasswordInput
	fMouseTracking
	fWheelSendsArrows
	fAltScreen
	fHasSelection
	fHasTitle
	fBell
	fAttention
	fHasImages
	fCursorVisible
	fCursorBlink
	fCursorHasColor
	fEnd
)

func (*Frame) Type() Type { return TypeFrame }

func (m *Frame) put(e *encoder) {
	var f uint64
	set := func(b bool, bit uint64) {
		if b {
			f |= bit
		}
	}
	set(m.Full, fFull)
	set(m.PasswordInput, fPasswordInput)
	set(m.MouseTracking, fMouseTracking)
	set(m.WheelSendsArrows, fWheelSendsArrows)
	set(m.AltScreen, fAltScreen)
	set(m.HasSelection, fHasSelection)
	set(m.HasTitle, fHasTitle)
	set(m.Bell, fBell)
	set(m.Attention, fAttention)
	set(m.HasImages, fHasImages)
	set(m.Cursor.Visible, fCursorVisible)
	set(m.Cursor.Blink, fCursorBlink)
	set(m.Cursor.HasColor, fCursorHasColor)
	e.uvarint(f)

	e.int(m.Width)
	e.int(m.Height)
	e.int(m.CellW)
	e.int(m.CellH)
	e.int(m.Cursor.Row)
	e.int(m.Cursor.Col)
	e.u8(uint8(m.Cursor.Shape))
	e.rgb(uint32(m.Cursor.Color))
	e.rgb(uint32(m.DefaultFG))
	e.rgb(uint32(m.DefaultBG))
	e.int(m.Autoscroll)
	if m.HasTitle {
		e.str(m.Title)
	}

	e.uvarint(uint64(len(m.Lines)))
	for _, l := range m.Lines {
		e.int(l.Row)
		putCells(e, l.Cells)
	}
	if m.HasImages {
		e.uvarint(uint64(len(m.Images)))
		for _, p := range m.Images {
			e.uvarint(p.Bitmap)
			e.u8(uint8(p.Layer))
			e.varint(int64(p.Z))
			for _, v := range [...]int{p.X, p.Y, p.W, p.H, p.SrcX, p.SrcY, p.SrcW, p.SrcH} {
				e.int(v)
			}
		}
	}
}

func (m *Frame) get(d *decoder) {
	f := d.uvarint()
	if f >= fEnd {
		d.fail(fmt.Errorf("wire: frame flags %#x", f))
	}
	m.Full = f&fFull != 0
	m.PasswordInput = f&fPasswordInput != 0
	m.MouseTracking = f&fMouseTracking != 0
	m.WheelSendsArrows = f&fWheelSendsArrows != 0
	m.AltScreen = f&fAltScreen != 0
	m.HasSelection = f&fHasSelection != 0
	m.HasTitle = f&fHasTitle != 0
	m.Bell = f&fBell != 0
	m.Attention = f&fAttention != 0
	m.HasImages = f&fHasImages != 0
	m.Cursor.Visible = f&fCursorVisible != 0
	m.Cursor.Blink = f&fCursorBlink != 0
	m.Cursor.HasColor = f&fCursorHasColor != 0

	m.Width = d.int()
	m.Height = d.int()
	m.CellW = d.int()
	m.CellH = d.int()
	m.Cursor.Row = d.int()
	m.Cursor.Col = d.int()
	m.Cursor.Shape = screen.CursorShape(d.u8())
	if m.Cursor.Shape > screen.CursorBlockHollow {
		d.fail(fmt.Errorf("wire: cursor shape %d", m.Cursor.Shape))
	}
	m.Cursor.Color = screen.Color(d.rgb())
	m.DefaultFG = screen.Color(d.rgb())
	m.DefaultBG = screen.Color(d.rgb())
	m.Autoscroll = d.int()
	if m.HasTitle {
		m.Title = d.str()
	}

	// A line takes at least 2 bytes: its row and its cell count.
	if n := d.count(2); n > 0 {
		m.Lines = make([]Line, n)
		for i := range m.Lines {
			m.Lines[i].Row = d.int()
			m.Lines[i].Cells = getCells(d)
		}
	}
	if m.HasImages {
		// A placement takes at least 11 bytes.
		if n := d.count(11); n > 0 {
			m.Images = make([]Placement, n)
			for i := range m.Images {
				p := &m.Images[i]
				p.Bitmap = d.uvarint()
				p.Layer = screen.ImageLayer(d.u8())
				if p.Layer > screen.ImageAboveText {
					d.fail(fmt.Errorf("wire: image layer %d", p.Layer))
				}
				z := d.varint()
				if z < math.MinInt32 || z > math.MaxInt32 {
					d.fail(fmt.Errorf("wire: image z %d", z))
				}
				p.Z = int32(z)
				for _, v := range [...]*int{&p.X, &p.Y, &p.W, &p.H, &p.SrcX, &p.SrcY, &p.SrcW, &p.SrcH} {
					*v = d.int()
				}
			}
		}
	}
}

// Bits of a cell's first byte. A cell is
//
//	flags (u8) | width (bits 0-1) and underline (bits 2-4) (u8)
//	[FG BG SP (3 bytes each), unless cSameColors]
//	[text (uvarint length + bytes), if cText]
//
// cSameColors means the colors of the cell before (zero for the first
// cell of a row): most runs of a row share them.
const (
	cBold = 1 << iota
	cItalic
	cFaint
	cInvisible
	cStrike
	cOverline
	cSameColors
	cText
)

func putCells(e *encoder, cells []screen.Cell) {
	e.uvarint(uint64(len(cells)))
	var fg, bg, sp screen.Color
	for i := range cells {
		c := &cells[i]
		var f uint8
		if c.Bold {
			f |= cBold
		}
		if c.Italic {
			f |= cItalic
		}
		if c.Faint {
			f |= cFaint
		}
		if c.Invisible {
			f |= cInvisible
		}
		if c.Strike {
			f |= cStrike
		}
		if c.Overline {
			f |= cOverline
		}
		same := c.FG == fg && c.BG == bg && c.SP == sp
		if same {
			f |= cSameColors
		}
		if c.Text != "" {
			f |= cText
		}
		e.b = append(e.b, f, uint8(c.Width)&3|uint8(c.Underline)<<2)
		if !same {
			e.rgb(uint32(c.FG))
			e.rgb(uint32(c.BG))
			e.rgb(uint32(c.SP))
			fg, bg, sp = c.FG, c.BG, c.SP
		}
		if c.Text != "" {
			e.str(c.Text)
		}
	}
}

func getCells(d *decoder) []screen.Cell {
	// A cell takes at least 2 bytes.
	n := d.count(2)
	if n == 0 {
		return nil
	}
	cells := make([]screen.Cell, n)
	var fg, bg, sp screen.Color
	for i := range cells {
		p := d.raw(2)
		if p == nil {
			return nil
		}
		f, wu := p[0], p[1]
		c := &cells[i]
		c.Bold = f&cBold != 0
		c.Italic = f&cItalic != 0
		c.Faint = f&cFaint != 0
		c.Invisible = f&cInvisible != 0
		c.Strike = f&cStrike != 0
		c.Overline = f&cOverline != 0
		c.Width = int(wu & 3)
		c.Underline = screen.Underline(wu >> 2)
		if c.Width > 2 || c.Underline > screen.UnderlineDashed {
			d.fail(fmt.Errorf("wire: cell %#x %#x", f, wu))
			return nil
		}
		if f&cSameColors == 0 {
			fg, bg, sp = screen.Color(d.rgb()), screen.Color(d.rgb()), screen.Color(d.rgb())
		}
		c.FG, c.BG, c.SP = fg, bg, sp
		if f&cText != 0 {
			if c.Text = d.str(); c.Text == "" {
				d.fail(fmt.Errorf("wire: empty cell text"))
				return nil
			}
		}
	}
	return cells
}

// Bitmap is the pixels of an image (screen.Bitmap), sent once per
// client before the first Frame that places it (4.9).
type Bitmap struct {
	ID   uint64
	W, H int
	// Pix is 8-bit RGBA, W*H*4 bytes.
	Pix []byte
}

func (*Bitmap) Type() Type { return TypeBitmap }
func (m *Bitmap) put(e *encoder) {
	e.uvarint(m.ID)
	e.int(m.W)
	e.int(m.H)
	e.bytes(m.Pix)
}
func (m *Bitmap) get(d *decoder) {
	m.ID = d.uvarint()
	m.W = d.int()
	m.H = d.int()
	m.Pix = d.bytes()
	if d.err == nil && (m.W <= 0 || m.H <= 0 || int64(len(m.Pix)) != int64(m.W)*int64(m.H)*4) {
		d.fail(fmt.Errorf("wire: bitmap %dx%d with %d bytes", m.W, m.H, len(m.Pix)))
	}
}
