package vt

import (
	"bytes"
	"slices"
	"testing"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/screen"
)

func newTerm(t *testing.T, out *bytes.Buffer) *Terminal {
	t.Helper()
	vt, err := New(Options{Cols: 20, Rows: 4, Out: out, TermName: "xterm-ghostty"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vt.Close)
	return vt
}

func TestSyncText(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Write([]byte("hello\r\n\x1b[1;31mred\x1b[0m 漢字\r\n"))
	if _, err := vt.Sync(s); err != nil {
		t.Fatal(err)
	}
	if s.Width != 20 || s.Height != 4 {
		t.Fatalf("size %dx%d", s.Width, s.Height)
	}
	if got := s.Text(0); got != "hello" {
		t.Errorf("row 0 = %q", got)
	}
	if got := s.Text(1); got != "red 漢字" {
		t.Errorf("row 1 = %q", got)
	}
	r := s.Cell(1, 0)
	if !r.Bold || r.FG == s.DefaultFG {
		t.Errorf("red cell = %+v", r)
	}
	if c := s.Cell(1, 4); c.Width != 2 || c.Text != "漢" {
		t.Errorf("wide cell = %+v", c)
	}
	if c := s.Cell(1, 5); c.Width != 0 {
		t.Errorf("spacer cell = %+v", c)
	}
	if s.Cursor.Row != 2 || s.Cursor.Col != 0 || !s.Cursor.Visible {
		t.Errorf("cursor = %+v", s.Cursor)
	}
}

func TestSyncDirtyRows(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Sync(s)
	s.TakeDirty()
	vt.Write([]byte("\x1b[3;1Hx"))
	changed, err := vt.Sync(s)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	// The row written to, and the row the cursor left.
	if got := s.TakeDirty(); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("dirty rows = %v", got)
	}
	if changed, _ := vt.Sync(s); changed {
		t.Errorf("changed without output")
	}
}

func TestInverse(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Write([]byte("\x1b[7mx"))
	vt.Sync(s)
	if c := s.Cell(0, 0); c.FG != s.DefaultBG || c.BG != s.DefaultFG {
		t.Errorf("inverse cell = %+v (default fg %06x bg %06x)", c, s.DefaultFG, s.DefaultBG)
	}
}

func TestResize(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	if err := vt.Resize(30, 6, 8, 16); err != nil {
		t.Fatal(err)
	}
	vt.Sync(s)
	if s.Width != 30 || s.Height != 6 {
		t.Errorf("size %dx%d", s.Width, s.Height)
	}
}

func TestReplies(t *testing.T) {
	var out bytes.Buffer
	vt := newTerm(t, &out)
	vt.Write([]byte("\x1b[6n")) // cursor position report
	if got := out.String(); got != "\x1b[1;1R" {
		t.Errorf("reply = %q", got)
	}
}

func TestTitle(t *testing.T) {
	vt := newTerm(t, nil)
	vt.Write([]byte("\x1b]2;hello\x07"))
	if title, ok := vt.TakeTitle(); !ok || title != "hello" {
		t.Errorf("title = %q, %v", title, ok)
	}
	if _, ok := vt.TakeTitle(); ok {
		t.Errorf("title changed twice")
	}
}

func TestEncodeKey(t *testing.T) {
	vt := newTerm(t, nil)
	tests := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"a", KeyEvent{Key: ghostty.KeyA, Text: "a", Unshifted: 'a'}, "a"},
		{"ctrl+c", KeyEvent{Key: ghostty.KeyC, Mods: ModCtrl, Unshifted: 'c'}, "\x03"},
		{"alt+x", KeyEvent{Key: ghostty.KeyX, Mods: ModAlt, Unshifted: 'x'}, "\x1bx"},
		{"enter", KeyEvent{Key: ghostty.KeyEnter}, "\r"},
		{"backspace", KeyEvent{Key: ghostty.KeyBackspace}, "\x7f"},
		{"up", KeyEvent{Key: ghostty.KeyArrowUp}, "\x1b[A"},
		{"release", KeyEvent{Key: ghostty.KeyA, Release: true, Unshifted: 'a'}, ""},
	}
	for _, tt := range tests {
		got, err := vt.EncodeKey(tt.ev)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if string(got) != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
	// Application cursor keys.
	vt.Write([]byte("\x1b[?1h"))
	if got, _ := vt.EncodeKey(KeyEvent{Key: ghostty.KeyArrowUp}); string(got) != "\x1bOA" {
		t.Errorf("up in DECCKM = %q", got)
	}
}

// Enter and Tab with Ctrl, Shift or Super are sent as xterm sends them
// without modifyOtherKeys, not as CSI 27;mods;13~, unless the program
// asked for extended keys.
func TestEncodeModifiedEnterAndTab(t *testing.T) {
	enter := func(m Mods) KeyEvent { return KeyEvent{Key: ghostty.KeyEnter, Mods: m} }
	tab := func(m Mods) KeyEvent { return KeyEvent{Key: ghostty.KeyTab, Mods: m} }
	tests := []struct {
		name  string
		setup string
		ev    KeyEvent
		want  string
	}{
		{"ctrl+enter", "", enter(ModCtrl), "\r"},
		{"shift+enter", "", enter(ModShift), "\r"},
		{"super+enter", "", enter(ModSuper), "\r"},
		{"ctrl+shift+enter", "", enter(ModCtrl | ModShift), "\r"},
		{"alt+enter", "", enter(ModAlt), "\x1b\r"},
		{"ctrl+alt+enter", "", enter(ModCtrl | ModAlt), "\x1b\r"},
		{"ctrl+tab", "", tab(ModCtrl), "\t"},
		{"shift+tab", "", tab(ModShift), "\x1b[Z"},
		{"ctrl+shift+tab", "", tab(ModCtrl | ModShift), "\x1b[Z"},
		{"alt+tab", "", tab(ModAlt), "\x1b\t"},
		// modifyOtherKeys mode 2 (Vim asks for it).
		{"ctrl+enter mok2", "\x1b[>4;2m", enter(ModCtrl), "\x1b[27;5;13~"},
		{"shift+enter mok2", "\x1b[>4;2m", enter(ModShift), "\x1b[27;2;13~"},
		{"ctrl+tab mok2", "\x1b[>4;2m", tab(ModCtrl), "\x1b[27;5;9~"},
		{"ctrl+enter mok2 off", "\x1b[>4;2m\x1b[>4m", enter(ModCtrl), "\r"},
		{"ctrl+enter mok2 reset", "\x1b[>4;2m\x1b[!p", enter(ModCtrl), "\r"},
		// Kitty keyboard protocol (disambiguate).
		{"ctrl+enter kitty", "\x1b[>1u", enter(ModCtrl), "\x1b[13;5u"},
		{"shift+enter kitty", "\x1b[>1u", enter(ModShift), "\x1b[13;2u"},
	}
	for _, tt := range tests {
		vt := newTerm(t, nil)
		vt.Write([]byte(tt.setup))
		got, err := vt.EncodeKey(tt.ev)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if string(got) != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestEncodePasteAndFocus(t *testing.T) {
	vt := newTerm(t, nil)
	if got, _ := vt.EncodePaste([]byte("a\nb")); string(got) != "a\rb" {
		t.Errorf("paste = %q", got)
	}
	vt.Write([]byte("\x1b[?2004h\x1b[?1004h"))
	if got, _ := vt.EncodePaste([]byte("a")); string(got) != "\x1b[200~a\x1b[201~" {
		t.Errorf("bracketed paste = %q", got)
	}
	if got, _ := vt.EncodeFocus(true); string(got) != "\x1b[I" {
		t.Errorf("focus = %q", got)
	}
}

// Shift is not lost with Alt: the key's text goes with it.
func TestEncodeAltShift(t *testing.T) {
	o := KeyEvent{Key: ghostty.KeyO, Mods: ModAlt | ModShift, Text: "O", Unshifted: 'o'}
	one := KeyEvent{Key: ghostty.KeyDigit1, Mods: ModAlt | ModShift, Text: "!", Unshifted: '1'}
	comma := KeyEvent{Key: ghostty.KeyComma, Mods: ModAlt | ModShift, Text: "<", Unshifted: ','}
	x := KeyEvent{Key: ghostty.KeyX, Mods: ModAlt, Unshifted: 'x'}
	const (
		mok2   = "\x1b[>4;2m"
		kitty1 = "\x1b[>1u" // disambiguate
		kitty5 = "\x1b[>5u" // and report alternate keys
	)
	tests := []struct {
		name  string
		setup string
		ev    KeyEvent
		want  string
	}{
		{"alt+shift+o", "", o, "\x1bO"},
		{"alt+shift+1", "", one, "\x1b!"},
		{"alt+shift+comma", "", comma, "\x1b<"},
		{"alt+x", "", x, "\x1bx"},
		{"alt+shift+o mok2", mok2, o, "\x1b[27;4;79~"},
		{"alt+shift+1 mok2", mok2, one, "\x1b[27;4;33~"},
		{"alt+shift+o kitty 1", kitty1, o, "\x1b[111;4u"},
		{"alt+shift+1 kitty 1", kitty1, one, "\x1b[49;4u"},
		{"alt+shift+o kitty 5", kitty5, o, "\x1b[111:79;4u"},
		{"alt+shift+1 kitty 5", kitty5, one, "\x1b[49:33;4u"},
	}
	for _, tt := range tests {
		vt := newTerm(t, nil)
		vt.Write([]byte(tt.setup))
		got, err := vt.EncodeKey(tt.ev)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if string(got) != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestTextWithAlt(t *testing.T) {
	for m, want := range map[Mods]bool{
		ModAlt | ModShift:                       true,
		ModAlt | ModShift | ghostty.ModCapsLock: true,
		0:                                       false,
		ModShift:                                false,
		ModAlt:                                  false,
		ModSuper | ModShift:                     false,
		ModAlt | ModShift | ModCtrl:             false,
		ModAlt | ModShift | ModSuper:            false,
	} {
		if got := TextWithAlt(m); got != want {
			t.Errorf("TextWithAlt(%v) = %v", m, got)
		}
	}
}
