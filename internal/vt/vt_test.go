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
