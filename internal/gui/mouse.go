package gui

/*
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/vt"
)

// CopyOnSelect is where a selection made with the mouse is copied.
type CopyOnSelect int

const (
	// CopyPrimary copies to the primary selection (the default).
	CopyPrimary CopyOnSelect = iota
	// CopyNone copies only with Ctrl+Shift+C.
	CopyNone
	// CopyClipboard copies to the primary selection and the clipboard.
	CopyClipboard
)

const (
	// toastText and toastTime are the message shown when a selection is
	// copied to the clipboard, and for how long.
	toastText = "Copied to clipboard"
	toastTime = 1500 * time.Millisecond
	// autoscrollEvery is how often the viewport scrolls while a
	// selection is dragged past the top or bottom of the window.
	// Each tick scrolls one row, plus one for every row the pointer is
	// past the edge zone, up to autoscrollMaxRows.
	autoscrollEvery   = 40 * time.Millisecond
	autoscrollMaxRows = 8
	// wheelRows is how many rows a wheel notch scrolls (or how many
	// arrow keys it sends on the alternate screen).
	wheelRows = 3
)

// mouseState is the pointer state.
type mouseState struct {
	// x, y is the last pointer position, in pixels; during a selection
	// drag y is moved past the edge (see edgeY), and rawY keeps where
	// the pointer really is, for the autoscroll speed.
	x, y, rawY float64
	// selecting is set while the left button, pressed over the grid,
	// drives a selection gesture.
	selecting bool
	// rect asks for a rectangular selection (Ctrl+Alt held at press).
	rect bool
	// reported holds the buttons whose press went to the program, so
	// that their release goes there too.
	reported map[vt.MouseButton]bool
	// wheel accumulates fractional wheel amounts (touchpads).
	wheel float64
	// autoscrollAt is when to scroll the selection next; zero when not
	// autoscrolling.
	autoscrollAt time.Time
	// pointer is the pointer shown (pointerArrow...), if pointerSet.
	pointer    int
	pointerSet bool
	// hidden is set while the pointer is hidden because of typing;
	// lastX, lastY is where the last motion event put it, in points.
	hidden       bool
	lastX, lastY float32
	// inside is set while the pointer is over the window.
	inside bool
	// link is the link under the pointer, if onLink (see findLink).
	link   link.Link
	onLink bool
	// linkClick is set from a left press on a link until the pointer
	// leaves the cell it was pressed in: the release then opens the
	// link. pressCol, pressRow is that cell.
	linkClick          bool
	pressCol, pressRow int
	// lookCol, lookRow is the cell motion last looked for a link in
	// (lookIn: on the grid), so that motion within a cell does not
	// look again.
	lookCol, lookRow int
	lookIn           bool
}

// toPixels converts window coordinates (points) to pixels.
func (a *App) toPixels(x, y float32) (float64, float64) {
	d := float64(C.dtty_pixel_density(a.win))
	return float64(x) * d, float64(y) * d
}

func (a *App) geometry() vt.Geometry {
	return vt.Geometry{
		Cols: a.scr.Width, Rows: a.scr.Height,
		CellW: a.fonts.CellW, CellH: a.fonts.CellH,
		PixW: a.pixW, PixH: a.pixH,
	}
}

func sdlButton(b int) vt.MouseButton {
	switch b {
	case C.SDL_BUTTON_LEFT:
		return vt.MouseLeft
	case C.SDL_BUTTON_MIDDLE:
		return vt.MouseMiddle
	case C.SDL_BUTTON_RIGHT:
		return vt.MouseRight
	}
	return vt.MouseNone
}

// heldButton returns the button reported with motion events: the first
// one held, in the order xterm checks them.
func heldButton(state uint32) vt.MouseButton {
	switch {
	case state&(1<<(C.SDL_BUTTON_LEFT-1)) != 0:
		return vt.MouseLeft
	case state&(1<<(C.SDL_BUTTON_MIDDLE-1)) != 0:
		return vt.MouseMiddle
	case state&(1<<(C.SDL_BUTTON_RIGHT-1)) != 0:
		return vt.MouseRight
	}
	return vt.MouseNone
}

// reporting reports whether mouse events go to the program: it asked
// for them and Shift is not held (Shift selects text anyway, as in
// xterm and Ghostty).
func (a *App) reporting(m vt.Mods) bool {
	return m&vt.ModShift == 0 && a.term.MouseTracking()
}

func (a *App) sendMouse(e vt.MouseEvent) {
	b, err := a.term.EncodeMouse(e, a.geometry())
	if err == nil {
		a.send(b)
	}
}

// mouseDown handles a button press and reports whether the window needs
// to be presented again.
func (a *App) mouseDown(e event) bool {
	if a.fonts == nil {
		return false
	}
	if e.x != a.mouse.lastX || e.y != a.mouse.lastY {
		// A motion event without motion (some compositors send one when
		// the pointer image changes) must not show the pointer again.
		a.mouse.lastX, a.mouse.lastY = e.x, e.y
		a.showPointer()
	}
	x, y := a.toPixels(e.x, e.y)
	a.mouse.x, a.mouse.y, a.mouse.rawY = x, y, y
	m := mods(e.mod)
	btn := sdlButton(e.button)
	if btn == vt.MouseNone {
		return false
	}
	if a.reporting(m) {
		a.mouse.reported[btn] = true
		a.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: btn, Mods: m, X: x, Y: y})
		return false
	}
	switch btn {
	case vt.MouseLeft:
		// As Alacritty: a click on a link opens it on release, unless
		// it clears a selection, it is the second click of a double
		// click (which selects a word), or the pointer moves to another
		// cell before the release (a drag selects).
		a.mouse.inside = true
		a.refreshLink()
		hadSelection := a.term.HasSelection()
		a.mouse.pressCol, a.mouse.pressRow, _ = a.gridCell(x, y)
		a.mouse.selecting = true
		a.mouse.rect = m&vt.ModCtrl != 0 && m&vt.ModAlt != 0
		if err := a.term.SelectPress(x, y, e.timestamp, a.geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		a.mouse.linkClick = a.mouse.onLink && !hadSelection && !a.term.HasSelection()
		a.terminalChanged()
		return true
	case vt.MouseMiddle:
		a.paste(C.dtty_primary_selection_text())
	}
	return false
}

// mouseUp handles a button release.
func (a *App) mouseUp(e event) bool {
	if a.fonts == nil {
		return false
	}
	if e.x != a.mouse.lastX || e.y != a.mouse.lastY {
		// A motion event without motion (some compositors send one when
		// the pointer image changes) must not show the pointer again.
		a.mouse.lastX, a.mouse.lastY = e.x, e.y
		a.showPointer()
	}
	x, y := a.toPixels(e.x, e.y)
	a.mouse.x, a.mouse.y, a.mouse.rawY = x, y, y
	m := mods(e.mod)
	btn := sdlButton(e.button)
	if a.mouse.reported[btn] {
		delete(a.mouse.reported, btn)
		a.sendMouse(vt.MouseEvent{Action: vt.MouseRelease, Button: btn, Mods: m, X: x, Y: y})
		return false
	}
	if btn != vt.MouseLeft || !a.mouse.selecting {
		return false
	}
	click := a.mouse.linkClick
	if selected := a.endSelection(x, a.edgeY(y)); click && !selected && a.mouse.onLink {
		a.openLink(a.mouse.link.URL)
	}
	return true
}

// endSelection ends a selection gesture at (x, y), copies what it
// selected and reports whether it selected something.
func (a *App) endSelection(x, y float64) bool {
	a.mouse.selecting = false
	a.mouse.linkClick = false
	a.mouse.autoscrollAt = time.Time{}
	selected, err := a.term.SelectRelease(x, y, a.geometry())
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	if selected {
		a.copyOnSelect()
	}
	a.terminalChanged()
	return selected
}

// edgeY moves a pointer within half a row of the top or bottom edge of
// the window to just outside it, so that dragging a selection there
// scrolls. libghostty's autoscroll starts only outside the window, and a
// window touching the screen's edge (as tiled windows do) cannot have
// the pointer outside it on that side. The inner half of the edge rows
// can still be selected without scrolling.
func (a *App) edgeY(y float64) float64 {
	edge := float64(max(2, a.fonts.CellH/2))
	switch {
	case y < edge:
		return -1
	case y >= float64(a.pixH)-edge:
		return float64(a.pixH) + 1
	}
	return y
}

// autoscrollRows is how many rows an autoscroll tick scrolls: one
// within the edge zone, and one more for each row the pointer is beyond
// it (the compositor reports positions outside the window during a
// drag), so that pulling further away scrolls faster.
func (a *App) autoscrollRows() int {
	edge := float64(max(2, a.fonts.CellH/2))
	var past float64
	switch y := a.mouse.rawY; {
	case y < edge:
		past = edge - y
	case y >= float64(a.pixH)-edge:
		past = y - (float64(a.pixH) - edge)
	}
	return min(autoscrollMaxRows, 1+int(past)/max(1, a.fonts.CellH))
}

// mouseLeft handles the pointer leaving the window. During a selection
// drag the compositor may stop sending motion once the pointer is over
// another window, so the pointer is taken to be past the nearer edge, and
// autoscroll goes on until the button is released.
func (a *App) mouseLeft() bool {
	a.mouse.inside = false
	a.mouse.linkClick = false
	linkGone := a.refreshLink()
	if !a.mouse.selecting || a.fonts == nil {
		return linkGone
	}
	y := -1.0
	if a.mouse.y > float64(a.pixH)/2 {
		y = float64(a.pixH) + 1
	}
	a.mouse.y = y
	if err := a.term.SelectDrag(a.mouse.x, y, a.mouse.rect, a.geometry()); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	a.updateAutoscroll()
	a.terminalChanged()
	return true
}

// mouseMotion handles pointer motion: it extends a selection being
// dragged, or reports the motion to the program.
func (a *App) mouseMotion(e event) bool {
	if a.fonts == nil {
		return false
	}
	if e.x != a.mouse.lastX || e.y != a.mouse.lastY {
		// A motion event without motion (some compositors send one when
		// the pointer image changes) must not show the pointer again.
		a.mouse.lastX, a.mouse.lastY = e.x, e.y
		a.showPointer()
	}
	x, y := a.toPixels(e.x, e.y)
	a.mouse.x, a.mouse.y, a.mouse.rawY = x, y, y
	m := mods(e.mod)
	if a.mouse.linkClick {
		if col, row, in := a.gridCell(x, y); !in || col != a.mouse.pressCol || row != a.mouse.pressRow {
			a.mouse.linkClick = false // a drag, not a click
		}
	}
	linkChanged := false
	if col, row, in := a.gridCell(x, y); !a.mouse.inside || in != a.mouse.lookIn || col != a.mouse.lookCol || row != a.mouse.lookRow {
		a.mouse.lookCol, a.mouse.lookRow, a.mouse.lookIn = col, row, in
		a.mouse.inside = true
		linkChanged = a.refreshLink()
	}
	if a.mouse.selecting && e.state&(1<<(C.SDL_BUTTON_LEFT-1)) == 0 {
		// The release happened where dtty did not see it (over another
		// window): end the selection now.
		a.endSelection(x, y)
		return true
	}
	if a.mouse.selecting {
		a.mouse.rawY = y
		y = a.edgeY(y)
		a.mouse.y = y
		if err := a.term.SelectDrag(x, y, a.mouse.rect, a.geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		a.updateAutoscroll()
		a.terminalChanged()
		return true
	}
	if a.reporting(m) {
		// The encoder drops motion the program did not ask for (all
		// motion, or only with a button held) and motion within a cell.
		a.sendMouse(vt.MouseEvent{Action: vt.MouseMotion, Button: heldButton(e.state),
			Mods: m, X: x, Y: y, AnyPressed: e.state != 0})
	}
	return linkChanged
}

// updateAutoscroll starts or stops scrolling while a selection is
// dragged past the top or bottom of the grid.
func (a *App) updateAutoscroll() {
	if a.term.Autoscroll() == 0 {
		a.mouse.autoscrollAt = time.Time{}
		return
	}
	if a.mouse.autoscrollAt.IsZero() {
		a.mouse.autoscrollAt = time.Now().Add(autoscrollEvery)
	}
}

// autoscroll scrolls one step and extends the selection.
func (a *App) autoscroll() {
	if !a.mouse.selecting {
		a.mouse.autoscrollAt = time.Time{}
		return
	}
	if err := a.term.AutoscrollTick(a.mouse.x, a.mouse.y, a.mouse.rect, a.geometry(), a.autoscrollRows()); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	a.mouse.autoscrollAt = time.Time{}
	a.updateAutoscroll()
	a.terminalChanged()
	a.drawn = true
}

// wheel scrolls: the program gets wheel events if it asked for mouse
// events; on the alternate screen the wheel sends arrow keys (less,
// man); otherwise it scrolls the scrollback, three rows a notch.
func (a *App) wheel(e event) bool {
	if a.fonts == nil {
		return false
	}
	x, y := a.toPixels(e.mouseX, e.mouseY)
	m := mods(e.mod)
	a.mouse.wheel += float64(e.y)
	notches := int(a.mouse.wheel)
	a.mouse.wheel -= float64(notches)

	if a.mouse.selecting {
		// Dragging a selection: the wheel scrolls the scrollback and the
		// selection follows the pointer into what scrolled in, as in
		// Ghostty, whatever the program asked for.
		if notches == 0 {
			return false
		}
		a.term.Scroll(-notches * wheelRows)
		if err := a.term.SelectDrag(a.mouse.x, a.mouse.y, a.mouse.rect, a.geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		a.terminalChanged()
		return true
	}
	if a.reporting(m) {
		btn := vt.WheelUp
		if notches < 0 {
			btn, notches = vt.WheelDown, -notches
		}
		for range notches {
			a.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: btn, Mods: m, X: x, Y: y})
		}
		switch {
		case e.x > 0:
			a.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: vt.WheelRight, Mods: m, X: x, Y: y})
		case e.x < 0:
			a.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: vt.WheelLeft, Mods: m, X: x, Y: y})
		}
		return false
	}
	if notches == 0 {
		return false
	}
	if m&vt.ModShift == 0 && a.term.WheelSendsArrows() {
		// Wheel up (positive) moves up.
		if b, err := a.term.EncodeArrows(-notches * wheelRows); err == nil {
			a.term.ScrollToBottom()
			a.send(b)
		}
		return false
	}
	a.scrollBy(-notches * wheelRows)
	return true
}

// copyOnSelect copies a selection just made with the mouse, as the
// configuration says.
func (a *App) copyOnSelect() {
	switch a.opt.CopyOnSelect {
	case CopyPrimary:
		a.copySelection(true, false)
	case CopyClipboard:
		a.copySelection(true, true)
	}
}

// copySelection copies the selected text to the primary selection and/or
// the clipboard. A copy to the clipboard shows a toast; one to the
// primary selection alone (which every drag makes) does not.
func (a *App) copySelection(primary, clipboard bool) bool {
	text, ok, err := a.term.SelectionText()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty: copy:", err)
	}
	if !ok || text == "" {
		return false
	}
	ct := C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	if primary {
		C.dtty_set_clipboard_text(ct, true)
	}
	if clipboard && bool(C.dtty_set_clipboard_text(ct, false)) {
		a.showToast(toastText)
	}
	return true
}

// showToast shows a message over the window for toastTime.
func (a *App) showToast(text string) {
	a.toast = text
	a.toastUntil = time.Now().Add(toastTime)
	a.drawn = true
}

// clearSelection removes the selection when the user types, as Ghostty
// does.
func (a *App) clearSelection() {
	if a.mouse.selecting || !a.term.HasSelection() {
		return
	}
	a.term.ClearSelection()
}

// updatePointer shows the hand over a link, the I-beam over the grid,
// or the arrow while the program takes mouse events.
func (a *App) updatePointer() {
	kind := pointerText
	switch {
	case a.mouse.onLink:
		kind = pointerLink
	case a.term.MouseTracking():
		kind = pointerArrow
	}
	if a.mouse.pointerSet && kind == a.mouse.pointer {
		return
	}
	a.mouse.pointer, a.mouse.pointerSet = kind, true
	C.dtty_set_pointer(C.int(kind))
}

// The mouse pointers (see dtty_set_pointer).
const (
	pointerArrow = 0
	pointerText  = 1
	pointerLink  = 2
)

// hidePointer hides the mouse pointer while the user types, if the
// configuration asks for it, as Ghostty's mouse-hide-while-typing does.
// The pointer comes back when the mouse moves, a button is pressed or
// released, the wheel turns or the focus changes. It is hidden also
// while the program takes mouse events, as in Ghostty.
func (a *App) hidePointer() {
	if !a.opt.HidePointerWhileTyping || a.mouse.hidden {
		return
	}
	a.mouse.hidden = true
	C.SDL_HideCursor()
	a.mouse.lookCol = -1 // the next motion looks for a link again
	if a.mouse.onLink {
		a.refreshLink()
	}
}

// showPointer shows the mouse pointer hidden by hidePointer.
func (a *App) showPointer() {
	if !a.mouse.hidden {
		return
	}
	a.mouse.hidden = false
	C.SDL_ShowCursor()
}
