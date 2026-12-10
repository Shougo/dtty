package link

import (
	"slices"
	"testing"

	"github.com/Shougo/dtty/internal/screen"
)

// fill writes rows of text into a screen of the given width, one cell
// per character; a character in wide takes two cells.
func fill(width int, rows ...string) *screen.Screen {
	s := screen.New(width, len(rows))
	for r, text := range rows {
		cells := s.Row(r)
		col := 0
		for _, ch := range text {
			if col >= width {
				break
			}
			if ch >= 0x3000 { // CJK, for the tests: double width
				cells[col] = screen.Cell{Text: string(ch), Width: 2}
				if col+1 < width {
					cells[col+1] = screen.Cell{Width: 0}
				}
				col += 2
				continue
			}
			cells[col] = screen.Cell{Text: string(ch), Width: 1}
			col++
		}
	}
	return s
}

func noWrap(int) bool { return false }

func TestURLAt(t *testing.T) {
	tests := []struct {
		name string
		text string
		col  int
		url  string
		span screen.Span
	}{
		{"plain", "see https://example.com/a for", 10, "https://example.com/a", screen.Span{Start: 4, End: 25}},
		{"first cell", "https://example.com", 0, "https://example.com", screen.Span{Start: 0, End: 19}},
		{"trailing dot", "go to https://example.com.", 8, "https://example.com", screen.Span{Start: 6, End: 25}},
		{"in parentheses", "(https://example.com/x)", 3, "https://example.com/x", screen.Span{Start: 1, End: 22}},
		{"balanced parentheses", "https://en.wikipedia.org/wiki/Go_(lang)", 3,
			"https://en.wikipedia.org/wiki/Go_(lang)", screen.Span{Start: 0, End: 39}},
		{"in brackets", "[https://example.com]", 5, "https://example.com", screen.Span{Start: 1, End: 20}},
		{"quoted", `href="https://example.com/q?a=1&b=2"`, 12, "https://example.com/q?a=1&b=2", screen.Span{Start: 6, End: 35}},
		{"angle brackets", "<mailto:me@example.com>", 2, "mailto:me@example.com", screen.Span{Start: 1, End: 22}},
		{"file", "file:///tmp/a.txt", 3, "file:///tmp/a.txt", screen.Span{Start: 0, End: 17}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := fill(60, tt.text)
			l, ok := URLAt(s, noWrap, tt.col, 0)
			if !ok {
				t.Fatalf("no link at %d in %q", tt.col, tt.text)
			}
			if l.URL != tt.url {
				t.Errorf("URL = %q, want %q", l.URL, tt.url)
			}
			if want := []screen.Span{tt.span}; !slices.Equal(l.Spans, want) {
				t.Errorf("Spans = %v, want %v", l.Spans, want)
			}
		})
	}
}

func TestURLAtMiss(t *testing.T) {
	tests := []struct {
		name string
		text string
		col  int
	}{
		{"before", "see https://example.com", 1},
		{"after", "https://example.com and", 21},
		{"no scheme", "example.com/path", 3},
		{"unknown scheme", "foo://example.com", 3},
		{"trimmed dot", "https://example.com.", 19},
		{"trimmed parenthesis", "(https://example.com)", 20},
		{"scheme only", "http://", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if l, ok := URLAt(fill(40, tt.text), noWrap, tt.col, 0); ok {
				t.Errorf("found %q at %d in %q", l.URL, tt.col, tt.text)
			}
		})
	}
}

func TestURLAtWrapped(t *testing.T) {
	// A URL the terminal wrapped across three rows of 10 cells.
	s := fill(10, "x https://", "example.co", "m/abc y", "http://z.o")
	wrapped := func(r int) bool { return r < 2 }
	want := []screen.Span{{Row: 0, Start: 2, End: 10}, {Row: 1, Start: 0, End: 10}, {Row: 2, Start: 0, End: 5}}
	for _, at := range [][2]int{{3, 0}, {0, 1}, {4, 2}} {
		l, ok := URLAt(s, wrapped, at[0], at[1])
		if !ok {
			t.Fatalf("no link at %v", at)
		}
		if l.URL != "https://example.com/abc" {
			t.Errorf("at %v: URL = %q", at, l.URL)
		}
		if !slices.Equal(l.Spans, want) {
			t.Errorf("at %v: Spans = %v, want %v", at, l.Spans, want)
		}
	}
	// The row after the wrapped line is a line of its own.
	if l, ok := URLAt(s, wrapped, 2, 3); !ok || l.URL != "http://z.o" {
		t.Errorf("row 3: %q, %v", l.URL, ok)
	}
	// Without the wrap flags, the rows are separate lines.
	if _, ok := URLAt(s, noWrap, 0, 1); ok {
		t.Error("found a link in an unwrapped row without a scheme")
	}
}

func TestURLAtWide(t *testing.T) {
	// Double-width characters around and inside the URL.
	s := fill(40, "日本 https://例え.jp/パス 語")
	// Columns: 日 0-1, 本 2-3, space 4, https:// 5-12, 例 13-14,
	// え 15-16, .jp/ 17-20, パ 21-22, ス 23-24, space 25.
	for _, col := range []int{5, 14, 24} {
		l, ok := URLAt(s, noWrap, col, 0)
		if !ok {
			t.Fatalf("no link at %d", col)
		}
		if l.URL != "https://例え.jp/パス" {
			t.Errorf("at %d: URL = %q", col, l.URL)
		}
		if want := []screen.Span{{Start: 5, End: 25}}; !slices.Equal(l.Spans, want) {
			t.Errorf("at %d: Spans = %v, want %v", col, l.Spans, want)
		}
	}
}

func TestHyperlinkAt(t *testing.T) {
	// "click here" on row 0 cols 3-9 and "x" wrapped to row 1 col 0-1
	// carry one URI; row 1 col 5 another.
	s := fill(10, "   click h", "er   z")
	uri := func(col, row int) string {
		switch {
		case row == 0 && col >= 3, row == 1 && col < 2:
			return "https://a.example/"
		case row == 1 && col == 5:
			return "https://b.example/"
		}
		return ""
	}
	l, ok := HyperlinkAt(s, uri, 1, 1)
	if !ok || l.URL != "https://a.example/" {
		t.Fatalf("got %q, %v", l.URL, ok)
	}
	want := []screen.Span{{Row: 0, Start: 3, End: 10}, {Row: 1, Start: 0, End: 2}}
	if !slices.Equal(l.Spans, want) {
		t.Errorf("Spans = %v, want %v", l.Spans, want)
	}
	if l, ok := HyperlinkAt(s, uri, 5, 1); !ok || !slices.Equal(l.Spans, []screen.Span{{Row: 1, Start: 5, End: 6}}) {
		t.Errorf("second link: %v, %v", l, ok)
	}
	if _, ok := HyperlinkAt(s, uri, 3, 1); ok {
		t.Error("found a link on a plain cell")
	}
}

func TestHyperlinkAtWide(t *testing.T) {
	// A link over a double-width character: libghostty may leave the
	// right half without the hyperlink; it still belongs to the link.
	s := fill(10, "a日b")
	uri := func(col, row int) string {
		if col == 1 || col == 3 {
			return "https://w.example/"
		}
		return ""
	}
	l, ok := HyperlinkAt(s, uri, 2, 0)
	if !ok {
		t.Fatal("no link on the right half")
	}
	if want := []screen.Span{{Row: 0, Start: 1, End: 4}}; !slices.Equal(l.Spans, want) {
		t.Errorf("Spans = %v, want %v", l.Spans, want)
	}
}

func TestOpenable(t *testing.T) {
	for url, want := range map[string]bool{
		"https://example.com": true,
		"mailto:a@b":          true,
		"file:///tmp/x":       true,
		"x-man-page://ls":     true,
		"-x":                  false,
		"--help":              false,
		"relative/path":       false,
		"":                    false,
		"1http://x":           false,
	} {
		if got := Openable(url); got != want {
			t.Errorf("Openable(%q) = %v, want %v", url, got, want)
		}
	}
}
