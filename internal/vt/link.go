package vt

import (
	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
)

// LinkOptions choose which links LinkAt finds.
type LinkOptions struct {
	// URL finds URLs in the text.
	URL bool
	// OSC8 finds hyperlinks the program made with OSC 8.
	OSC8 bool
}

// LinkAt returns the link at viewport cell (col, row): an OSC 8
// hyperlink first, as in Alacritty and Ghostty, then a URL in the text.
// s must have been synced from the terminal (Sync), for the text.
func (vt *Terminal) LinkAt(s *screen.Screen, col, row int, opt LinkOptions) (link.Link, bool) {
	if opt.OSC8 {
		if l, ok := link.HyperlinkAt(s, vt.hyperlinkURI, col, row); ok {
			return l, true
		}
	}
	if opt.URL {
		return link.URLAt(s, vt.wrapped, col, row)
	}
	return link.Link{}, false
}

// hyperlinkURI returns the OSC 8 URI of a viewport cell, "" for none.
func (vt *Terminal) hyperlinkURI(col, row int) string {
	ref, err := vt.viewportRef(col, row)
	if err != nil {
		return ""
	}
	u, err := ref.HyperlinkURI()
	if err != nil {
		return ""
	}
	return u
}

// wrapped reports whether viewport row continues on the next row: the
// terminal wrapped it (soft wrap), the program did not end it.
func (vt *Terminal) wrapped(row int) bool {
	ref, err := vt.viewportRef(0, row)
	if err != nil {
		return false
	}
	r, err := ref.Row()
	if err != nil {
		return false
	}
	w, err := r.Wrap()
	return err == nil && w
}
