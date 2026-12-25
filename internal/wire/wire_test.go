package wire

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"

	"go.ymotongpoo.com/pbt"

	"github.com/Shougo/dtty/internal/screen"
)

// texts are cell texts: ASCII, wide, combining, emoji, and none.
var texts = []string{"", "a", "Z", " ", "漢", "é", "e\u0301", "\U0001F600", "\U0001F44D\U0001F3FD"}

func colorGen() pbt.Gen[screen.Color] {
	return pbt.Map(pbt.IntRange(0, 0xffffff), func(v int) screen.Color { return screen.Color(v) })
}

func intGen() pbt.Gen[int] { return pbt.IntRange(-1<<31, 1<<31-1) }

func posGen(t *pbt.T) Pos {
	return Pos{pbt.Float64Range(-1e4, 1e4).Draw(t, "x"), pbt.Float64Range(-1e4, 1e4).Draw(t, "y")}
}

func idGen() pbt.Gen[uint32] {
	return pbt.Map(pbt.Uint64Range(0, 1<<32-1), func(v uint64) uint32 { return uint32(v) })
}

func modsGen() pbt.Gen[uint16] {
	return pbt.Map(pbt.IntRange(0, 0xffff), func(v int) uint16 { return uint16(v) })
}

func cellsGen(t *pbt.T) []screen.Cell {
	n := pbt.IntRange(0, 40).Draw(t, "cells")
	if n == 0 {
		return nil
	}
	// Few colors, so that runs of equal colors happen.
	colors := []screen.Color{colorGen().Draw(t, "c0"), colorGen().Draw(t, "c1"), 0}
	cg := pbt.SampledFrom(colors)
	cells := make([]screen.Cell, n)
	for i := range cells {
		cells[i] = screen.Cell{
			Text:      pbt.SampledFrom(texts).Draw(t, "text"),
			Width:     pbt.IntRange(0, 2).Draw(t, "width"),
			FG:        cg.Draw(t, "fg"),
			BG:        cg.Draw(t, "bg"),
			SP:        cg.Draw(t, "sp"),
			Bold:      pbt.Bool().Draw(t, "bold"),
			Italic:    pbt.Bool().Draw(t, "italic"),
			Faint:     pbt.Bool().Draw(t, "faint"),
			Invisible: pbt.Bool().Draw(t, "invisible"),
			Strike:    pbt.Bool().Draw(t, "strike"),
			Overline:  pbt.Bool().Draw(t, "overline"),
			Underline: screen.Underline(pbt.IntRange(0, int(screen.UnderlineDashed)).Draw(t, "underline")),
		}
	}
	return cells
}

func frameGen(t *pbt.T) *Frame {
	b := pbt.Bool()
	m := &Frame{
		Full:   b.Draw(t, "full"),
		Width:  pbt.IntRange(1, 500).Draw(t, "width"),
		Height: pbt.IntRange(1, 200).Draw(t, "height"),
		CellW:  pbt.IntRange(1, 100).Draw(t, "cell w"),
		CellH:  pbt.IntRange(1, 100).Draw(t, "cell h"),
		Cursor: screen.Cursor{
			Row:      intGen().Draw(t, "cursor row"),
			Col:      intGen().Draw(t, "cursor col"),
			Visible:  b.Draw(t, "cursor visible"),
			Shape:    screen.CursorShape(pbt.IntRange(0, int(screen.CursorBlockHollow)).Draw(t, "cursor shape")),
			Blink:    b.Draw(t, "cursor blink"),
			Color:    colorGen().Draw(t, "cursor color"),
			HasColor: b.Draw(t, "cursor has color"),
		},
		DefaultFG:        colorGen().Draw(t, "fg"),
		DefaultBG:        colorGen().Draw(t, "bg"),
		PasswordInput:    b.Draw(t, "password"),
		MouseTracking:    b.Draw(t, "mouse tracking"),
		WheelSendsArrows: b.Draw(t, "wheel arrows"),
		AltScreen:        b.Draw(t, "alternate screen"),
		HasSelection:     b.Draw(t, "has selection"),
		Autoscroll:       pbt.IntRange(-1, 1).Draw(t, "autoscroll"),
		HasTitle:         b.Draw(t, "has title"),
		Bell:             b.Draw(t, "bell"),
		Attention:        b.Draw(t, "attention"),
		HasImages:        b.Draw(t, "has images"),
	}
	if m.HasTitle {
		m.Title = pbt.String().Draw(t, "title")
	}
	if n := pbt.IntRange(0, 5).Draw(t, "lines"); n > 0 {
		m.Lines = make([]Line, n)
		for i := range m.Lines {
			m.Lines[i] = Line{Row: intGen().Draw(t, "row"), Cells: cellsGen(t)}
		}
	}
	if m.HasImages {
		if n := pbt.IntRange(0, 4).Draw(t, "images"); n > 0 {
			m.Images = make([]Placement, n)
			for i := range m.Images {
				m.Images[i] = Placement{
					Bitmap: pbt.Uint64().Draw(t, "bitmap"),
					Layer:  screen.ImageLayer(pbt.IntRange(0, int(screen.ImageAboveText)).Draw(t, "layer")),
					Z:      int32(intGen().Draw(t, "z")),
					X:      intGen().Draw(t, "x"), Y: intGen().Draw(t, "y"),
					W: intGen().Draw(t, "w"), H: intGen().Draw(t, "h"),
					SrcX: intGen().Draw(t, "src x"), SrcY: intGen().Draw(t, "src y"),
					SrcW: intGen().Draw(t, "src w"), SrcH: intGen().Draw(t, "src h"),
				}
			}
		}
	}
	return m
}

// msgGen draws a message of any type, with any valid content.
func msgGen(t *pbt.T) Msg {
	s := pbt.String()
	switch typ := Type(pbt.IntRange(int(TypeHello), int(typeEnd)-1).Draw(t, "type")); typ {
	case TypeHello:
		return &Hello{Protocol: intGen().Draw(t, "protocol"), Version: s.Draw(t, "version")}
	case TypeSize:
		return &Size{intGen().Draw(t, "cols"), intGen().Draw(t, "rows"), intGen().Draw(t, "cell w"), intGen().Draw(t, "cell h")}
	case TypeKey:
		return &Key{
			Key:       intGen().Draw(t, "key"),
			Mods:      modsGen().Draw(t, "mods"),
			Release:   pbt.Bool().Draw(t, "release"),
			Repeat:    pbt.Bool().Draw(t, "repeat"),
			Text:      s.Draw(t, "text"),
			Unshifted: pbt.Rune().Draw(t, "unshifted"),
		}
	case TypeText:
		return &Text{s.Draw(t, "text")}
	case TypePaste:
		return &Paste{s.Draw(t, "text")}
	case TypeArrows:
		return &Arrows{intGen().Draw(t, "n")}
	case TypeFocus:
		return &Focus{pbt.Bool().Draw(t, "focused")}
	case TypeMouse:
		return &Mouse{
			Action:     intGen().Draw(t, "action"),
			Button:     intGen().Draw(t, "button"),
			Mods:       modsGen().Draw(t, "mods"),
			Pos:        posGen(t),
			AnyPressed: pbt.Bool().Draw(t, "any pressed"),
		}
	case TypeScroll:
		return &Scroll{intGen().Draw(t, "delta")}
	case TypeScrollPrompt:
		return &ScrollPrompt{intGen().Draw(t, "n")}
	case TypeStatusSeen:
		return &StatusSeen{}
	case TypeSelectPress:
		return &SelectPress{posGen(t), pbt.Int64().Draw(t, "now")}
	case TypeSelectDrag:
		return &SelectDrag{posGen(t), pbt.Bool().Draw(t, "rect")}
	case TypeSelectRelease:
		return &SelectRelease{idGen().Draw(t, "id"), posGen(t)}
	case TypeAutoscrollTick:
		return &AutoscrollTick{posGen(t), pbt.Bool().Draw(t, "rect"), intGen().Draw(t, "rows")}
	case TypeClearSelection:
		return &ClearSelection{}
	case TypeSelectionText:
		return &SelectionText{idGen().Draw(t, "id")}
	case TypeLinkAt:
		return &LinkAt{idGen().Draw(t, "id"), intGen().Draw(t, "col"), intGen().Draw(t, "row"),
			pbt.Bool().Draw(t, "url"), pbt.Bool().Draw(t, "osc8")}
	case TypeAck:
		return &Ack{}
	case TypeFrame:
		return frameGen(t)
	case TypeBitmap:
		w, h := pbt.IntRange(1, 8).Draw(t, "w"), pbt.IntRange(1, 8).Draw(t, "h")
		pix := make([]byte, w*h*4)
		for i := range pix {
			pix[i] = byte(pbt.IntRange(0, 255).Draw(t, "pix"))
		}
		return &Bitmap{pbt.Uint64().Draw(t, "id"), w, h, pix}
	case TypeSelected:
		return &Selected{idGen().Draw(t, "id"), pbt.Bool().Draw(t, "selected")}
	case TypeSelection:
		return &Selection{idGen().Draw(t, "id"), s.Draw(t, "text"), pbt.Bool().Draw(t, "ok")}
	case TypeLink:
		m := &Link{ID: idGen().Draw(t, "id"), OK: pbt.Bool().Draw(t, "ok")}
		m.Link.URL = s.Draw(t, "url")
		if n := pbt.IntRange(0, 3).Draw(t, "spans"); n > 0 {
			m.Link.Spans = make([]screen.Span, n)
			for i := range m.Link.Spans {
				m.Link.Spans[i] = screen.Span{Row: intGen().Draw(t, "row"), Start: intGen().Draw(t, "start"), End: intGen().Draw(t, "end")}
			}
		}
		return m
	case TypeNotification:
		return &Notification{s.Draw(t, "title"), s.Draw(t, "body")}
	case TypeExited:
		return &Exited{}
	case TypeClipboard:
		return &Clipboard{s.Draw(t, "text"), pbt.Bool().Draw(t, "primary")}
	default:
		t.Fatalf("no generator for type %d", typ)
		return nil
	}
}

// TestRoundTrip writes a sequence of any messages to a stream and
// reads them back: each must come back equal, and the stream must end
// cleanly.
func TestRoundTrip(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		var msgs []Msg
		var buf bytes.Buffer
		for range pbt.IntRange(1, 8).Draw(pt, "messages") {
			m := msgGen(pt)
			msgs = append(msgs, m)
			if err := Write(&buf, m); err != nil {
				pt.Fatal(err)
			}
		}
		r := NewReader(&buf)
		for i, want := range msgs {
			got, err := r.Read()
			if err != nil {
				pt.Fatalf("message %d (%T): %v", i, want, err)
			}
			if !reflect.DeepEqual(got, want) {
				pt.Fatalf("message %d:\n got %#v\nwant %#v", i, got, want)
			}
		}
		if _, err := r.Read(); err != io.EOF {
			pt.Fatalf("after the last message: %v, want EOF", err)
		}
	}, pbt.Checks(2000))
}

// TestTruncated cuts a valid message anywhere: Decode must fail, never
// panic, and the Reader must report an unexpected EOF.
func TestTruncated(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		b := Append(nil, msgGen(pt))
		cut := pbt.IntRange(1, len(b)-1).Draw(pt, "cut")
		if cut > 4 {
			if m, err := Decode(b[4:cut]); err == nil {
				// A shorter payload can only decode if the message
				// ends with fields that may be absent; none do.
				pt.Fatalf("decoded %#v from %d of %d bytes", m, cut, len(b))
			}
		}
		_, err := NewReader(bytes.NewReader(b[:cut])).Read()
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			pt.Fatalf("cut at %d of %d: %v", cut, len(b), err)
		}
	}, pbt.Checks(2000))
}

// TestGarbage decodes random payloads and mutated messages: errors are
// fine, panics and huge allocations are not.
func TestGarbage(t *testing.T) {
	pbt.Check(t, func(pt *pbt.T) {
		var p []byte
		if pbt.Bool().Draw(pt, "mutate") {
			p = Append(nil, msgGen(pt))[4:]
			for range pbt.IntRange(1, 4).Draw(pt, "flips") {
				i := pbt.IntRange(0, len(p)-1).Draw(pt, "at")
				p[i] = byte(pbt.IntRange(0, 255).Draw(pt, "byte"))
			}
		} else {
			p = pbt.Bytes().Draw(pt, "payload")
		}
		Decode(p)
	}, pbt.Checks(5000))
}

func TestReadLimits(t *testing.T) {
	for _, h := range [][]byte{{0, 0, 0, 0}, {0xff, 0xff, 0xff, 0xff}} {
		if _, err := NewReader(bytes.NewReader(h)).Read(); err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("length %x: %v, want a length error", h, err)
		}
	}
	if _, err := Decode([]byte{byte(typeEnd)}); err == nil {
		t.Error("unknown type decoded")
	}
	// A count larger than the message must not allocate it.
	p := Append(nil, &Link{})[4:]
	p = append(p[:len(p)-2], 0xff, 0xff, 0xff, 0xff, 0x0f, 0)
	if _, err := Decode(p); err == nil {
		t.Error("huge span count decoded")
	}
}

// TestCellsCompact checks that a row of one style costs its text and a
// little, not three colors per cell.
func TestCellsCompact(t *testing.T) {
	row := make([]screen.Cell, 200)
	for i := range row {
		row[i] = screen.Cell{Text: "x", Width: 1, FG: 0xffffff, BG: 0x101010}
	}
	b := Append(nil, &Frame{Width: 200, Height: 1, Lines: []Line{{Cells: row}}})
	if len(b) > 200*4+40 {
		t.Errorf("200 plain cells take %d bytes", len(b))
	}
}

// screenFrame is a full frame of a busy screen: every cell has text
// and the colors change every few cells, like colored `ls` output.
func screenFrame(cols, rows int) *Frame {
	f := &Frame{Full: true, Width: cols, Height: rows}
	for r := range rows {
		cells := make([]screen.Cell, cols)
		for c := range cells {
			cells[c] = screen.Cell{
				Text: string(rune('a' + (r+c)%26)), Width: 1,
				FG: screen.Color(0x102030 * ((c / 7) % 5)), BG: 0x000000,
			}
		}
		f.Lines = append(f.Lines, Line{Row: r, Cells: cells})
	}
	return f
}

// BenchmarkFrame measures encoding and decoding a full screen of 213x60
// cells (docs/vt-design.md, 4.8) and one row.
func BenchmarkFrame(b *testing.B) {
	for _, bc := range []struct {
		name string
		f    *Frame
	}{
		{"screen", screenFrame(213, 60)},
		{"row", screenFrame(213, 1)},
	} {
		b.Run(bc.name, func(b *testing.B) {
			var buf []byte
			for b.Loop() {
				buf = Append(buf[:0], bc.f)
				if _, err := Decode(buf[4:]); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(buf)), "bytes")
		})
	}
}

// The largest image libghostty takes, 10000x10000 pixels, fits in a
// message.
func TestLargestBitmap(t *testing.T) {
	rest := len(Append(nil, &Bitmap{ID: 1 << 63, W: 10000, H: 10000}))
	if n := rest + 10000*10000*4; n > MaxMessage {
		t.Errorf("%d bytes, more than %d", n, MaxMessage)
	}
}
