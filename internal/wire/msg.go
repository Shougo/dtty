package wire

import (
	"fmt"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
)

// Protocol is the number of this protocol. Hello carries it with the
// build's version; either differing closes the connection.
const Protocol = 3

// Type is the first byte of a message.
type Type uint8

// Message types. Both ways: Hello. Client to daemon: Size to Ack.
// Daemon to client: Frame to Exited. Clipboard goes both ways.
const (
	TypeHello Type = iota + 1

	TypeSize
	TypeKey
	TypeText
	TypePaste
	TypeArrows
	TypeFocus
	TypeMouse
	TypeScroll
	TypeScrollPrompt
	TypeStatusSeen
	TypeSelectPress
	TypeSelectDrag
	TypeSelectRelease
	TypeAutoscrollTick
	TypeClearSelection
	TypeSelectionText
	TypeLinkAt
	TypeAck

	TypeFrame
	TypeBitmap
	TypeSelected
	TypeSelection
	TypeLink
	TypeNotification
	TypeExited

	TypeClipboard

	typeEnd
)

// Msg is a message of the protocol.
type Msg interface {
	Type() Type
	put(e *encoder)
	get(d *decoder)
}

// newMsg returns a zero message of type t, or nil for an unknown type.
func newMsg(t Type) Msg {
	switch t {
	case TypeHello:
		return &Hello{}
	case TypeSize:
		return &Size{}
	case TypeKey:
		return &Key{}
	case TypeText:
		return &Text{}
	case TypePaste:
		return &Paste{}
	case TypeArrows:
		return &Arrows{}
	case TypeFocus:
		return &Focus{}
	case TypeMouse:
		return &Mouse{}
	case TypeScroll:
		return &Scroll{}
	case TypeScrollPrompt:
		return &ScrollPrompt{}
	case TypeStatusSeen:
		return &StatusSeen{}
	case TypeSelectPress:
		return &SelectPress{}
	case TypeSelectDrag:
		return &SelectDrag{}
	case TypeSelectRelease:
		return &SelectRelease{}
	case TypeAutoscrollTick:
		return &AutoscrollTick{}
	case TypeClearSelection:
		return &ClearSelection{}
	case TypeSelectionText:
		return &SelectionText{}
	case TypeLinkAt:
		return &LinkAt{}
	case TypeAck:
		return &Ack{}
	case TypeFrame:
		return &Frame{}
	case TypeBitmap:
		return &Bitmap{}
	case TypeSelected:
		return &Selected{}
	case TypeSelection:
		return &Selection{}
	case TypeLink:
		return &Link{}
	case TypeNotification:
		return &Notification{}
	case TypeExited:
		return &Exited{}
	case TypeClipboard:
		return &Clipboard{}
	}
	return nil
}

// Hello is the first message both ways.
type Hello struct {
	Protocol int
	// Version is the build's version line (cli.VersionLine).
	Version string
}

func (*Hello) Type() Type { return TypeHello }
func (m *Hello) put(e *encoder) {
	e.int(m.Protocol)
	e.str(m.Version)
}
func (m *Hello) get(d *decoder) {
	m.Protocol = d.int()
	m.Version = d.str()
}

// Pos is a pointer position in cells of the client's grid: the cell
// (int part) and where in the cell (fraction). The daemon turns it into
// pixels of its own cell size (4.5). It can be negative or past the
// grid while a drag is outside the window.
type Pos struct{ X, Y float64 }

func (p Pos) put(e *encoder)  { e.f64(p.X); e.f64(p.Y) }
func (p *Pos) get(d *decoder) { p.X = d.f64(); p.Y = d.f64() }

// Size is the client's grid and cell size. A client sends it after
// Hello, when it becomes the active client, and when its window changes
// while it is active (4.10).
type Size struct {
	Cols, Rows   int
	CellW, CellH int
}

func (*Size) Type() Type { return TypeSize }
func (m *Size) put(e *encoder) {
	e.int(m.Cols)
	e.int(m.Rows)
	e.int(m.CellW)
	e.int(m.CellH)
}
func (m *Size) get(d *decoder) {
	m.Cols = d.int()
	m.Rows = d.int()
	m.CellW = d.int()
	m.CellH = d.int()
}

// Key is a key press or release (vt.KeyEvent). The daemon encodes it
// for the program's modes.
type Key struct {
	Key       int // ghostty.Key
	Mods      uint16
	Release   bool
	Repeat    bool
	Text      string
	Unshifted rune
}

func (*Key) Type() Type { return TypeKey }
func (m *Key) put(e *encoder) {
	e.int(m.Key)
	e.uvarint(uint64(m.Mods))
	e.u8(b2u(m.Release) | b2u(m.Repeat)<<1)
	e.str(m.Text)
	e.int(int(m.Unshifted))
}
func (m *Key) get(d *decoder) {
	m.Key = d.int()
	mods := d.uvarint()
	if mods > 0xffff {
		d.fail(fmt.Errorf("wire: modifiers %#x", mods))
	}
	m.Mods = uint16(mods)
	f := d.u8()
	if f > 3 {
		d.fail(fmt.Errorf("wire: key flags %#x", f))
	}
	m.Release, m.Repeat = f&1 != 0, f&2 != 0
	m.Text = d.str()
	m.Unshifted = rune(d.int())
}

// Text is text typed through an input method.
type Text struct{ Text string }

func (*Text) Type() Type       { return TypeText }
func (m *Text) put(e *encoder) { e.str(m.Text) }
func (m *Text) get(d *decoder) { m.Text = d.str() }

// Paste is pasted text.
type Paste struct{ Text string }

func (*Paste) Type() Type       { return TypePaste }
func (m *Paste) put(e *encoder) { e.str(m.Text) }
func (m *Paste) get(d *decoder) { m.Text = d.str() }

// Arrows sends N up (negative) or down arrow keys (the wheel on the
// alternate screen).
type Arrows struct{ N int }

func (*Arrows) Type() Type       { return TypeArrows }
func (m *Arrows) put(e *encoder) { e.int(m.N) }
func (m *Arrows) get(d *decoder) { m.N = d.int() }

// Focus is a focus change of the client's window.
type Focus struct{ Focused bool }

func (*Focus) Type() Type       { return TypeFocus }
func (m *Focus) put(e *encoder) { e.bool(m.Focused) }
func (m *Focus) get(d *decoder) { m.Focused = d.bool() }

// Mouse is a mouse event to report to the program (vt.MouseEvent).
type Mouse struct {
	Action     int // vt.MouseAction
	Button     int // vt.MouseButton
	Mods       uint16
	Pos        Pos
	AnyPressed bool
}

func (*Mouse) Type() Type { return TypeMouse }
func (m *Mouse) put(e *encoder) {
	e.int(m.Action)
	e.int(m.Button)
	e.uvarint(uint64(m.Mods))
	m.Pos.put(e)
	e.bool(m.AnyPressed)
}
func (m *Mouse) get(d *decoder) {
	m.Action = d.int()
	m.Button = d.int()
	mods := d.uvarint()
	if mods > 0xffff {
		d.fail(fmt.Errorf("wire: modifiers %#x", mods))
	}
	m.Mods = uint16(mods)
	m.Pos.get(d)
	m.AnyPressed = d.bool()
}

// Scroll moves the viewport by Delta rows (negative: back).
type Scroll struct{ Delta int }

func (*Scroll) Type() Type       { return TypeScroll }
func (m *Scroll) put(e *encoder) { e.int(m.Delta) }
func (m *Scroll) get(d *decoder) { m.Delta = d.int() }

// ScrollPrompt moves the viewport by N shell prompts (negative: back).
type ScrollPrompt struct{ N int }

func (*ScrollPrompt) Type() Type       { return TypeScrollPrompt }
func (m *ScrollPrompt) put(e *encoder) { e.int(m.N) }
func (m *ScrollPrompt) get(d *decoder) { m.N = d.int() }

// empty is the payload of messages with no fields.
type empty struct{}

func (empty) put(*encoder) {}
func (empty) get(*decoder) {}

// StatusSeen says the user has seen the program status (OSC 7501).
type StatusSeen struct{ empty }

func (*StatusSeen) Type() Type { return TypeStatusSeen }

// SelectPress starts a selection gesture. Now is the client's clock,
// for double and triple clicks.
type SelectPress struct {
	Pos Pos
	Now int64 // nanoseconds
}

func (*SelectPress) Type() Type { return TypeSelectPress }
func (m *SelectPress) put(e *encoder) {
	m.Pos.put(e)
	e.varint(m.Now)
}
func (m *SelectPress) get(d *decoder) {
	m.Pos.get(d)
	m.Now = d.varint()
}

// SelectDrag extends the selection; Rect makes it rectangular.
type SelectDrag struct {
	Pos  Pos
	Rect bool
}

func (*SelectDrag) Type() Type { return TypeSelectDrag }
func (m *SelectDrag) put(e *encoder) {
	m.Pos.put(e)
	e.bool(m.Rect)
}
func (m *SelectDrag) get(d *decoder) {
	m.Pos.get(d)
	m.Rect = d.bool()
}

// SelectRelease ends a selection gesture. The daemon answers with
// Selected of the same ID.
type SelectRelease struct {
	ID  uint32
	Pos Pos
}

func (*SelectRelease) Type() Type { return TypeSelectRelease }
func (m *SelectRelease) put(e *encoder) {
	e.uvarint(uint64(m.ID))
	m.Pos.put(e)
}
func (m *SelectRelease) get(d *decoder) {
	m.ID = d.id()
	m.Pos.get(d)
}

// AutoscrollTick scrolls during a drag past an edge; Rows is the
// client's grid height.
type AutoscrollTick struct {
	Pos  Pos
	Rect bool
	Rows int
}

func (*AutoscrollTick) Type() Type { return TypeAutoscrollTick }
func (m *AutoscrollTick) put(e *encoder) {
	m.Pos.put(e)
	e.bool(m.Rect)
	e.int(m.Rows)
}
func (m *AutoscrollTick) get(d *decoder) {
	m.Pos.get(d)
	m.Rect = d.bool()
	m.Rows = d.int()
}

// ClearSelection drops the selection.
type ClearSelection struct{ empty }

func (*ClearSelection) Type() Type { return TypeClearSelection }

// SelectionText asks for the selected text; the answer is Selection of
// the same ID.
type SelectionText struct{ ID uint32 }

func (*SelectionText) Type() Type       { return TypeSelectionText }
func (m *SelectionText) put(e *encoder) { e.uvarint(uint64(m.ID)) }
func (m *SelectionText) get(d *decoder) { m.ID = d.id() }

// LinkAt asks for the link at a cell of the grid; the answer is Link of
// the same ID.
type LinkAt struct {
	ID       uint32
	Col, Row int
	URL      bool // vt.LinkOptions
	OSC8     bool
}

func (*LinkAt) Type() Type { return TypeLinkAt }
func (m *LinkAt) put(e *encoder) {
	e.uvarint(uint64(m.ID))
	e.int(m.Col)
	e.int(m.Row)
	e.u8(b2u(m.URL) | b2u(m.OSC8)<<1)
}
func (m *LinkAt) get(d *decoder) {
	m.ID = d.id()
	m.Col = d.int()
	m.Row = d.int()
	f := d.u8()
	if f > 3 {
		d.fail(fmt.Errorf("wire: link options %#x", f))
	}
	m.URL, m.OSC8 = f&1 != 0, f&2 != 0
}

// Ack acknowledges a Frame: the daemon sends the next one only then
// (4.7).
type Ack struct{ empty }

func (*Ack) Type() Type { return TypeAck }

// Selected answers SelectRelease.
type Selected struct {
	ID       uint32
	Selected bool
}

func (*Selected) Type() Type { return TypeSelected }
func (m *Selected) put(e *encoder) {
	e.uvarint(uint64(m.ID))
	e.bool(m.Selected)
}
func (m *Selected) get(d *decoder) {
	m.ID = d.id()
	m.Selected = d.bool()
}

// Selection answers SelectionText.
type Selection struct {
	ID   uint32
	Text string
	OK   bool
}

func (*Selection) Type() Type { return TypeSelection }
func (m *Selection) put(e *encoder) {
	e.uvarint(uint64(m.ID))
	e.str(m.Text)
	e.bool(m.OK)
}
func (m *Selection) get(d *decoder) {
	m.ID = d.id()
	m.Text = d.str()
	m.OK = d.bool()
}

// Link answers LinkAt.
type Link struct {
	ID   uint32
	Link link.Link
	OK   bool
}

func (*Link) Type() Type { return TypeLink }
func (m *Link) put(e *encoder) {
	e.uvarint(uint64(m.ID))
	e.str(m.Link.URL)
	e.uvarint(uint64(len(m.Link.Spans)))
	for _, s := range m.Link.Spans {
		e.int(s.Row)
		e.int(s.Start)
		e.int(s.End)
	}
	e.bool(m.OK)
}
func (m *Link) get(d *decoder) {
	m.ID = d.id()
	m.Link.URL = d.str()
	if n := d.count(3); n > 0 {
		m.Link.Spans = make([]screen.Span, n)
		for i := range m.Link.Spans {
			s := &m.Link.Spans[i]
			s.Row, s.Start, s.End = d.int(), d.int(), d.int()
		}
	}
	m.OK = d.bool()
}

// Exited says the program has exited; the client exits too.
type Exited struct{ empty }

func (*Exited) Type() Type { return TypeExited }

// Clipboard is the text last copied. A client sends it when it copies;
// the daemon keeps it and sends it to the other clients, so that a VT
// can paste what a window copied (decision 11). The daemon also sends
// what the program copied with OSC 52 to every client. Primary is for
// the primary selection rather than the clipboard.
type Clipboard struct {
	Text    string
	Primary bool
}

func (*Clipboard) Type() Type { return TypeClipboard }
func (m *Clipboard) put(e *encoder) {
	e.str(m.Text)
	e.bool(m.Primary)
}
func (m *Clipboard) get(d *decoder) {
	m.Text = d.str()
	m.Primary = d.bool()
}

// Notification is a desktop notification the program asked for (OSC 9,
// OSC 777), sent to every client.
type Notification struct {
	Title, Body string
}

func (*Notification) Type() Type { return TypeNotification }
func (m *Notification) put(e *encoder) {
	e.str(m.Title)
	e.str(m.Body)
}
func (m *Notification) get(d *decoder) {
	m.Title = d.str()
	m.Body = d.str()
}

func (d *decoder) id() uint32 {
	v := d.uvarint()
	if v > 0xffffffff {
		d.fail(fmt.Errorf("wire: id %d", v))
	}
	return uint32(v)
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}
