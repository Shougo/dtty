package ui

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/vt"
)

// LinkOptions configure links: what is underlined under the mouse
// pointer and opened on a click.
type LinkOptions struct {
	// URL finds URLs in the text; OSC8 finds OSC 8 hyperlinks.
	URL, OSC8 bool
	// Mods must be held. While the program takes mouse events, Shift
	// is needed as well (as in Alacritty), since a click without it
	// goes to the program.
	Mods vt.Mods
	// Command opens a link, given as its last argument.
	Command []string
}

// linkMods are the modifiers that count for Mods: Caps Lock and Num
// Lock do not.
const linkMods = vt.ModShift | vt.ModCtrl | vt.ModAlt | vt.ModSuper

// linksOn reports whether the modifiers held let links be used.
func (u *UI) linksOn(m vt.Mods) bool {
	o := u.opt.Link
	if (!o.URL && !o.OSC8) || len(o.Command) == 0 {
		return false
	}
	need := o.Mods
	if u.t.MouseTracking() {
		need |= vt.ModShift
	}
	return m&linkMods&need == need
}

// findLink looks for the link under the mouse pointer and underlines it
// on the screen. It reports whether the underlined cells changed; the
// caller paints them.
func (u *UI) findLink() bool {
	var l link.Link
	ok := false
	if u.fonts != nil && u.mouse.inside && !u.mouse.hidden &&
		(!u.mouse.selecting || u.mouse.linkClick) &&
		u.linksOn(u.p.Mods()) {
		if col, row, in := u.gridCell(u.mouse.x, u.mouse.y); in {
			u.t.LinkAt(u.scr, col, row, vt.LinkOptions{URL: u.opt.Link.URL, OSC8: u.opt.Link.OSC8}, func(found link.Link, has bool) {
				l, ok = found, has
			})
		}
	}
	u.mouse.link, u.mouse.onLink = l, ok
	var spans []screen.Span
	if ok {
		spans = l.Spans
	}
	changed := u.scr.SetLink(spans)
	u.updatePointer()
	return changed
}

// RefreshLink is findLink, painting what changed.
func (u *UI) RefreshLink() bool {
	if !u.findLink() {
		return false
	}
	u.withoutTerm(u.p.PaintDirty)
	u.drawn = true
	return true
}

// gridCell returns the cell under pixel position (x, y), and whether
// the position is on the grid (not in the padding or outside).
func (u *UI) gridCell(x, y float64) (col, row int, in bool) {
	g := u.Geometry()
	if x < 0 || y < 0 || x >= float64(g.Cols*g.CellW) || y >= float64(g.Rows*g.CellH) {
		return 0, 0, false
	}
	col, row = g.Cell(x, y)
	return col, row, true
}

// openLink runs the link command with url, in its own session so that
// it outlives dtty, without waiting for it.
func (u *UI) openLink(url string) {
	if !link.Openable(url) {
		// An OSC 8 URI without a scheme: a relative path, or an option
		// for the command.
		fmt.Fprintf(os.Stderr, "dtty: not opening %q: no URI scheme\n", url)
		return
	}
	c := u.opt.Link.Command
	cmd := exec.Command(c[0], append(c[1:len(c):len(c)], url)...)
	cmd.Env = u.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: open link:", err)
		return
	}
	go cmd.Wait()
}
