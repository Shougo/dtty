package vt

import (
	"slices"
	"testing"

	"github.com/Shougo/dtty/internal/screen"
)

var allLinks = LinkOptions{URL: true, OSC8: true}

// A URL that the terminal wrapped onto the next row (20 columns) is
// found whole from either row: the wrap flag comes from libghostty.
func TestLinkAtWrappedURL(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Write([]byte("go https://example.com/abc\r\nhttp://next.org"))
	if _, err := vt.Sync(s); err != nil {
		t.Fatal(err)
	}
	want := []screen.Span{{Row: 0, Start: 3, End: 20}, {Row: 1, Start: 0, End: 6}}
	for _, at := range [][2]int{{5, 0}, {2, 1}} {
		l, ok := vt.LinkAt(s, at[0], at[1], allLinks)
		if !ok || l.URL != "https://example.com/abc" || !slices.Equal(l.Spans, want) {
			t.Errorf("at %v: %+v, %v", at, l, ok)
		}
	}
	if l, ok := vt.LinkAt(s, 3, 2, allLinks); !ok || l.URL != "http://next.org" {
		t.Errorf("row 2: %+v, %v", l, ok)
	}
	if _, ok := vt.LinkAt(s, 1, 0, allLinks); ok {
		t.Error("link before the URL")
	}
	if _, ok := vt.LinkAt(s, 5, 0, LinkOptions{OSC8: true}); ok {
		t.Error("URL found with URL matching off")
	}
}

// An OSC 8 hyperlink is found by its URI, not by its text, and takes
// precedence over a URL in the text.
func TestLinkAtOSC8(t *testing.T) {
	vt := newTerm(t, nil)
	s := screen.New(1, 1)
	vt.Write([]byte("a \x1b]8;;https://dtty.example/doc\x1b\\the docs\x1b]8;;\x1b\\ b\r\n" +
		"\x1b]8;;https://x.example/\x1b\\http://text.example\x1b]8;;\x1b\\"))
	if _, err := vt.Sync(s); err != nil {
		t.Fatal(err)
	}
	l, ok := vt.LinkAt(s, 4, 0, allLinks)
	if !ok || l.URL != "https://dtty.example/doc" {
		t.Fatalf("got %+v, %v", l, ok)
	}
	if want := []screen.Span{{Row: 0, Start: 2, End: 10}}; !slices.Equal(l.Spans, want) {
		t.Errorf("Spans = %v, want %v", l.Spans, want)
	}
	if _, ok := vt.LinkAt(s, 4, 0, LinkOptions{URL: true}); ok {
		t.Error("hyperlink found with OSC 8 off")
	}
	if l, ok := vt.LinkAt(s, 3, 1, allLinks); !ok || l.URL != "https://x.example/" {
		t.Errorf("hyperlink over a URL: %+v, %v", l, ok)
	}
	if l, ok := vt.LinkAt(s, 3, 1, LinkOptions{URL: true}); !ok || l.URL != "http://text.example" {
		t.Errorf("URL under a hyperlink, OSC 8 off: %+v, %v", l, ok)
	}
}
