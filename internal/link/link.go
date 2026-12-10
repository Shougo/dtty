// Package link finds the link under the mouse pointer: an OSC 8
// hyperlink, or a URL in the text, matched as Alacritty's default hint
// matches it. dtty underlines it while the pointer is over it and opens
// it on a click.
//
// It has no dependency on libghostty or SDL: the terminal is seen
// through a screen.Screen and two functions, so that it can be tested
// without either.
package link

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Shougo/dtty/internal/screen"
)

// Link is a link on screen.
type Link struct {
	// URL is what is opened: the hyperlink's URI, or the matched text.
	URL string
	// Spans are the cells it covers, in order.
	Spans []screen.Span
}

// urlRE is Alacritty's default URL hint (URL_REGEX in
// alacritty/src/config/ui_config.rs): a known scheme, then anything but
// control characters, blanks and <>"{|}^⟨⟩`\. ({-} is the range {|}, as
// in Alacritty.)
var urlRE = regexp.MustCompile(
	`(?:ipfs:|ipns:|magnet:|mailto:|gemini://|gopher://|https://|http://|news:|file:|git://|ssh:|ftp://)` +
		"[^\\x{0000}-\\x{001F}\\x{007F}-\\x{009F}<>\"\\s{-}\\^⟨⟩`\\\\]+")

// maxHyperlinkCells bounds the cells looked at on each side of the
// pointer for the extent of a hyperlink (each costs a call into
// libghostty).
const maxHyperlinkCells = 4096

// cellPos is a cell of a logical line and where its text starts in the
// line's text.
type cellPos struct {
	row, col, width int
	off             int
}

// line is a logical line: rows joined where the terminal wrapped them.
type line struct {
	text  string
	cells []cellPos
}

// logicalLine returns the rows around row that the terminal soft-wrapped
// into one line, within the screen. wrapped(r) reports whether row r
// continues on row r+1.
func logicalLine(s *screen.Screen, wrapped func(row int) bool, row int) line {
	first, last := row, row
	for first > 0 && wrapped(first-1) {
		first--
	}
	for last < s.Height-1 && wrapped(last) {
		last++
	}
	var b strings.Builder
	var cells []cellPos
	for r := first; r <= last; r++ {
		for col, c := range s.Row(r) {
			if c.Width == 0 {
				continue // right half of a double-width character
			}
			cells = append(cells, cellPos{row: r, col: col, width: max(1, c.Width), off: b.Len()})
			if c.Text == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Text)
			}
		}
	}
	return line{text: b.String(), cells: cells}
}

// cellAt returns the index in l.cells of the cell holding byte off.
func (l line) cellAt(off int) int {
	return sort.Search(len(l.cells), func(i int) bool { return l.cells[i].off > off }) - 1
}

// spans returns the cells holding the bytes start to end (exclusive).
func (l line) spans(start, end int) []screen.Span {
	var out []screen.Span
	for i := l.cellAt(start); i < len(l.cells) && l.cells[i].off < end; i++ {
		c := l.cells[i]
		if n := len(out); n > 0 && out[n-1].Row == c.row {
			out[n-1].End = c.col + c.width
			continue
		}
		out = append(out, screen.Span{Row: c.row, Start: c.col, End: c.col + c.width})
	}
	return out
}

// URLAt returns the URL in the text at cell (col, row), if any. wrapped
// reports whether a row continues on the next one, so that a URL broken
// across rows by the terminal is found whole.
func URLAt(s *screen.Screen, wrapped func(row int) bool, col, row int) (Link, bool) {
	if row < 0 || row >= s.Height || col < 0 || col >= s.Width {
		return Link{}, false
	}
	if col > 0 && s.Cell(row, col).Width == 0 {
		col-- // the right half of a double-width character
	}
	l := logicalLine(s, wrapped, row)
	at := -1
	for _, c := range l.cells {
		if c.row == row && c.col == col {
			at = c.off
			break
		}
	}
	if at < 0 {
		return Link{}, false
	}
	for _, m := range urlRE.FindAllStringIndex(l.text, -1) {
		if at < m[0] || at >= m[1] {
			continue
		}
		end := trim(l.text, m[0], m[1])
		if at >= end {
			return Link{}, false
		}
		return Link{URL: l.text[m[0]:end], Spans: l.spans(m[0], end)}, true
	}
	return Link{}, false
}

// trim shortens the match text[start:end] as Alacritty's post_processing
// does (HintPostProcessor::hint_post_processing): it stops before a
// closing bracket that has no opening one in the match, then drops
// trailing characters that are more likely punctuation around the URL
// than part of it. It returns the new end.
func trim(text string, start, end int) int {
	parens, brackets := 0, 0
	for i, r := range text[start:end] {
		switch r {
		case '(':
			parens++
		case '[':
			brackets++
		case ')':
			if parens == 0 {
				end = start + i
			}
			parens--
		case ']':
			if brackets == 0 {
				end = start + i
			}
			brackets--
		}
		if start+i >= end {
			break
		}
	}
	for end > start {
		r, n := utf8.DecodeLastRuneInString(text[start:end])
		if !strings.ContainsRune(".,:;?!([\x27", r) {
			break
		}
		end -= n
	}
	return end
}

// HyperlinkAt returns the OSC 8 hyperlink at cell (col, row), if any.
// uri returns the hyperlink URI of a cell ("" for none). The link covers
// the cells next to each other, in reading order, with the same URI, as
// in Alacritty.
func HyperlinkAt(s *screen.Screen, uri func(col, row int) string, col, row int) (Link, bool) {
	if row < 0 || row >= s.Height || col < 0 || col >= s.Width {
		return Link{}, false
	}
	if col > 0 && s.Cell(row, col).Width == 0 {
		col-- // the right half of a double-width character
	}
	u := uri(col, row)
	if u == "" {
		return Link{}, false
	}
	w := s.Width
	// same reports whether cell i is part of the link. The right half
	// of a double-width character goes with its left half.
	same := func(i int) bool {
		c, r := i%w, i/w
		return s.Cell(r, c).Width == 0 || uri(c, r) == u
	}
	at := row*w + col
	first, last := at, at
	for n := 0; n < maxHyperlinkCells && first > 0 && same(first-1); n++ {
		first--
	}
	for n := 0; n < maxHyperlinkCells && last < s.Height*w-1 && same(last+1); n++ {
		last++
	}
	if s.Cell(first/w, first%w).Width == 0 {
		first++ // the right half of a character before the link
	}
	var spans []screen.Span
	for r := first / w; r <= last/w; r++ {
		sp := screen.Span{Row: r, Start: 0, End: w}
		if r == first/w {
			sp.Start = first % w
		}
		if r == last/w {
			sp.End = last%w + 1
		}
		spans = append(spans, sp)
	}
	return Link{URL: u, Spans: spans}, true
}

// schemeRE is a URI scheme (RFC 3986): a letter, then letters, digits,
// "+", "-" or ".", then ":".
var schemeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// Openable reports whether url can be given to the opener: it starts
// with a scheme. An OSC 8 hyperlink is whatever the program wrote; one
// without a scheme could be a relative path, or start with "-" and be
// read as an option by xdg-open.
func Openable(url string) bool {
	return schemeRE.MatchString(url)
}
