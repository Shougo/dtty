package vt

import (
	"bytes"
	"strings"
	"testing"
)

func TestProgramStatusTitle(t *testing.T) {
	vt := newTerm(t, nil)
	steps := []struct {
		write     string
		title     string // "" for no change
		attention bool
	}{
		{"\x1b]2;agent\x07", "agent", false},
		{"\x1b]7501;state=working:progress=42\x1b\\", "[working 42%] agent", false},
		{"\x1b]7501;state=blocked:kind=permission:msg=QXBwbHk/\x1b\\", "[blocked: permission] agent", true},
		{"\x1b]7501;state=working\x07", "[working] agent", false},
		{"\x1b]7501;state=done\x07", "[done] agent", true},
		{"\x1b]7501;state=clear\x07", "agent", false},
		{"\x1b]2;\x07", "dtty", false},
	}
	for _, s := range steps {
		vt.Write([]byte(s.write))
		title, ok := vt.TakeTitle()
		if s.title == "" {
			if ok {
				t.Errorf("%q: title changed to %q", s.write, title)
			}
		} else if !ok || title != s.title {
			t.Errorf("%q: title = %q, %v, want %q", s.write, title, ok, s.title)
		}
		if a := vt.TakeAttention(); a != s.attention {
			t.Errorf("%q: attention = %v, want %v", s.write, a, s.attention)
		}
	}
}

func TestProgramStatusSeenAndPrompt(t *testing.T) {
	vt := newTerm(t, nil)
	vt.Write([]byte("\x1b]7501;state=done:id=a\x07\x1b]7501;state=working:id=b\x07"))
	vt.TakeTitle()
	vt.Write([]byte("\x1b]133;A\x07")) // a new prompt drops b, keeps a
	if title, ok := vt.TakeTitle(); !ok || title != "[done] dtty" {
		t.Errorf("after prompt: title = %q, %v", title, ok)
	}
	vt.StatusSeen()
	if title, ok := vt.TakeTitle(); !ok || title != "dtty" {
		t.Errorf("after seen: title = %q, %v", title, ok)
	}
	vt.Write([]byte("\x1b]7501;state=blocked\x07\x1bc")) // full reset clears
	if vt.Status().Len() != 0 {
		t.Errorf("after reset: %d records", vt.Status().Len())
	}
}

func TestProgramStatusQuery(t *testing.T) {
	var out bytes.Buffer
	vt := newTerm(t, &out)
	vt.Write([]byte("\x1b]7501;?\x1b\\"))
	if got := out.String(); !strings.HasPrefix(got, "\x1b]7501;?:states=") || !strings.Contains(got, "blocked") {
		t.Errorf("reply = %q", got)
	}
}
