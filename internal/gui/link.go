package gui

/*
#include "sdl.h"
*/
import "C"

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
func (a *App) linksOn(m vt.Mods) bool {
	o := a.opt.Link
	if (!o.URL && !o.OSC8) || len(o.Command) == 0 {
		return false
	}
	need := o.Mods
	if a.term.MouseTracking() {
		need |= vt.ModShift
	}
	return m&linkMods&need == need
}

// findLink looks for the link under the mouse pointer and underlines it
// on the screen. It reports whether the underlined cells changed; the
// caller paints them.
func (a *App) findLink() bool {
	var l link.Link
	ok := false
	if a.fonts != nil && a.mouse.inside && !a.mouse.hidden &&
		(!a.mouse.selecting || a.mouse.linkClick) &&
		a.linksOn(mods(uint16(C.SDL_GetModState()))) {
		if col, row, in := a.gridCell(a.mouse.x, a.mouse.y); in {
			l, ok = a.term.LinkAt(a.scr, col, row, vt.LinkOptions{URL: a.opt.Link.URL, OSC8: a.opt.Link.OSC8})
		}
	}
	a.mouse.link, a.mouse.onLink = l, ok
	var spans []screen.Span
	if ok {
		spans = l.Spans
	}
	changed := a.scr.SetLink(spans)
	a.updatePointer()
	return changed
}

// refreshLink is findLink, painting what changed.
func (a *App) refreshLink() bool {
	if !a.findLink() {
		return false
	}
	a.withoutTerm(a.paintDirty)
	a.drawn = true
	return true
}

// gridCell returns the cell under pixel position (x, y), and whether
// the position is on the grid (not in the padding or outside).
func (a *App) gridCell(x, y float64) (col, row int, in bool) {
	g := a.geometry()
	if x < 0 || y < 0 || x >= float64(g.Cols*g.CellW) || y >= float64(g.Rows*g.CellH) {
		return 0, 0, false
	}
	col, row = g.Cell(x, y)
	return col, row, true
}

// openLink runs the link command with url, in its own session so that
// it outlives dtty, without waiting for it.
func (a *App) openLink(url string) {
	if !link.Openable(url) {
		// An OSC 8 URI without a scheme: a relative path, or an option
		// for the command.
		fmt.Fprintf(os.Stderr, "dtty: not opening %q: no URI scheme\n", url)
		return
	}
	c := a.opt.Link.Command
	cmd := exec.Command(c[0], append(c[1:len(c):len(c)], url)...)
	cmd.Env = childEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: open link:", err)
		return
	}
	go cmd.Wait()
}
