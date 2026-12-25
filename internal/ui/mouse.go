package ui

import (
	"fmt"
	"os"
	"time"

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

// Mouse is a mouse button or motion event. Positions are in pixels of
// the drawing area.
type Mouse struct {
	X, Y float64
	// Button is the button pressed or released (MouseNone for motion
	// and for buttons dtty does not use).
	Button vt.MouseButton
	Mods   vt.Mods
	// Held is, for motion, the button reported with it: the first one
	// held, in the order xterm checks them. LeftHeld and AnyHeld say
	// whether the left button, and any button, is held.
	Held     vt.MouseButton
	LeftHeld bool
	AnyHeld  bool
	// Time is when the event happened, for double and triple clicks.
	Time time.Duration
}

// Wheel is a wheel or touchpad scroll. DX and DY are in notches,
// positive up and right; X and Y are the pointer position in pixels.
type Wheel struct {
	X, Y   float64
	DX, DY float64
	Mods   vt.Mods
}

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
	// wheel and wheelX accumulate fractional wheel amounts (touchpads).
	wheel, wheelX float64
	// autoscrollAt is when to scroll the selection next; zero when not
	// autoscrolling.
	autoscrollAt time.Time
	// pointer is the pointer shown, if pointerSet.
	pointer    Pointer
	pointerSet bool
	// hidden is set while the pointer is hidden because of typing;
	// lastX, lastY is where the last motion event put it.
	hidden       bool
	lastX, lastY float64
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

// Geometry is the grid's geometry for selections and mouse reports.
func (u *UI) Geometry() vt.Geometry {
	return vt.Geometry{
		Cols: u.scr.Width, Rows: u.scr.Height,
		CellW: u.fonts.CellW, CellH: u.fonts.CellH,
		PixW: u.pixW, PixH: u.pixH,
	}
}

// reporting reports whether mouse events go to the program: it asked
// for them and Shift is not held (Shift selects text anyway, as in
// xterm and Ghostty).
func (u *UI) reporting(m vt.Mods) bool {
	return m&vt.ModShift == 0 && u.t.MouseTracking()
}

func (u *UI) sendMouse(e vt.MouseEvent) {
	if u.t.Mouse(e, u.Geometry()) {
		u.inputAt = time.Now()
	}
}

// moved notes the pointer position of a button or motion event. A
// motion event without motion (some compositors send one when the
// pointer image changes) must not show the pointer again.
func (u *UI) moved(e Mouse) {
	if e.X != u.mouse.lastX || e.Y != u.mouse.lastY {
		u.mouse.lastX, u.mouse.lastY = e.X, e.Y
		u.ShowPointer()
	}
	u.mouse.x, u.mouse.y, u.mouse.rawY = e.X, e.Y, e.Y
}

// MouseDown handles a button press and reports whether the window needs
// to be presented again.
func (u *UI) MouseDown(e Mouse) bool {
	if u.fonts == nil {
		return false
	}
	u.moved(e)
	x, y, m, btn := e.X, e.Y, e.Mods, e.Button
	if btn == vt.MouseNone {
		return false
	}
	if u.reporting(m) {
		u.mouse.reported[btn] = true
		u.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: btn, Mods: m, X: x, Y: y})
		return false
	}
	switch btn {
	case vt.MouseLeft:
		// As Alacritty: a click on a link opens it on release, unless
		// it clears a selection, it is the second click of a double
		// click (which selects a word), or the pointer moves to another
		// cell before the release (a drag selects).
		u.mouse.inside = true
		u.RefreshLink()
		hadSelection := u.t.HasSelection()
		u.mouse.pressCol, u.mouse.pressRow, _ = u.gridCell(x, y)
		u.mouse.selecting = true
		u.mouse.rect = m&vt.ModCtrl != 0 && m&vt.ModAlt != 0
		if err := u.t.SelectPress(x, y, e.Time, u.Geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		u.mouse.linkClick = u.mouse.onLink && !hadSelection && !u.t.HasSelection()
		u.TerminalChanged()
		return true
	case vt.MouseMiddle:
		if text, ok := u.p.ClipboardText(true); ok {
			u.paste(text)
		}
	}
	return false
}

// MouseUp handles a button release.
func (u *UI) MouseUp(e Mouse) bool {
	if u.fonts == nil {
		return false
	}
	u.moved(e)
	x, y, m, btn := e.X, e.Y, e.Mods, e.Button
	if u.mouse.reported[btn] {
		delete(u.mouse.reported, btn)
		u.sendMouse(vt.MouseEvent{Action: vt.MouseRelease, Button: btn, Mods: m, X: x, Y: y})
		return false
	}
	if btn != vt.MouseLeft || !u.mouse.selecting {
		return false
	}
	click, url := u.mouse.linkClick && u.mouse.onLink, u.mouse.link.URL
	u.endSelection(x, u.edgeY(y), func(selected bool) {
		if click && !selected {
			u.openLink(url)
		}
	})
	return true
}

// endSelection ends a selection gesture at (x, y) and copies what it
// selected. then, if not nil, learns whether it selected something.
func (u *UI) endSelection(x, y float64, then func(selected bool)) {
	u.mouse.selecting = false
	u.mouse.linkClick = false
	u.mouse.autoscrollAt = time.Time{}
	err := u.t.SelectRelease(x, y, u.Geometry(), func(selected bool) {
		if selected {
			u.copyOnSelect()
		}
		if then != nil {
			then(selected)
		}
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	u.TerminalChanged()
}

// edgeY moves a pointer within half a row of the top or bottom edge of
// the window to just outside it, so that dragging a selection there
// scrolls. libghostty's autoscroll starts only outside the window, and a
// window touching the screen's edge (as tiled windows do) cannot have
// the pointer outside it on that side. The inner half of the edge rows
// can still be selected without scrolling.
func (u *UI) edgeY(y float64) float64 {
	edge := float64(max(2, u.fonts.CellH/2))
	switch {
	case y < edge:
		return -1
	case y >= float64(u.pixH)-edge:
		return float64(u.pixH) + 1
	}
	return y
}

// autoscrollRows is how many rows an autoscroll tick scrolls: one
// within the edge zone, and one more for each row the pointer is beyond
// it (the compositor reports positions outside the window during a
// drag), so that pulling further away scrolls faster.
func (u *UI) autoscrollRows() int {
	edge := float64(max(2, u.fonts.CellH/2))
	var past float64
	switch y := u.mouse.rawY; {
	case y < edge:
		past = edge - y
	case y >= float64(u.pixH)-edge:
		past = y - (float64(u.pixH) - edge)
	}
	return min(autoscrollMaxRows, 1+int(past)/max(1, u.fonts.CellH))
}

// MouseLeft handles the pointer leaving the window. During a selection
// drag the compositor may stop sending motion once the pointer is over
// another window, so the pointer is taken to be past the nearer edge, and
// autoscroll goes on until the button is released.
func (u *UI) MouseLeft() bool {
	u.mouse.inside = false
	u.mouse.linkClick = false
	linkGone := u.RefreshLink()
	if !u.mouse.selecting || u.fonts == nil {
		return linkGone
	}
	y := -1.0
	if u.mouse.y > float64(u.pixH)/2 {
		y = float64(u.pixH) + 1
	}
	u.mouse.y = y
	if err := u.t.SelectDrag(u.mouse.x, y, u.mouse.rect, u.Geometry()); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	u.updateAutoscroll()
	u.TerminalChanged()
	return true
}

// MouseMotion handles pointer motion: it extends a selection being
// dragged, or reports the motion to the program.
func (u *UI) MouseMotion(e Mouse) bool {
	if u.fonts == nil {
		return false
	}
	u.moved(e)
	x, y, m := e.X, e.Y, e.Mods
	if u.mouse.linkClick {
		if col, row, in := u.gridCell(x, y); !in || col != u.mouse.pressCol || row != u.mouse.pressRow {
			u.mouse.linkClick = false // a drag, not a click
		}
	}
	linkChanged := false
	if col, row, in := u.gridCell(x, y); !u.mouse.inside || in != u.mouse.lookIn || col != u.mouse.lookCol || row != u.mouse.lookRow {
		u.mouse.lookCol, u.mouse.lookRow, u.mouse.lookIn = col, row, in
		u.mouse.inside = true
		linkChanged = u.RefreshLink()
	}
	if u.mouse.selecting && !e.LeftHeld {
		// The release happened where dtty did not see it (over another
		// window): end the selection now.
		u.endSelection(x, y, nil)
		return true
	}
	if u.mouse.selecting {
		u.mouse.rawY = y
		y = u.edgeY(y)
		u.mouse.y = y
		if err := u.t.SelectDrag(x, y, u.mouse.rect, u.Geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		u.updateAutoscroll()
		u.TerminalChanged()
		return true
	}
	if u.reporting(m) {
		// The encoder drops motion the program did not ask for (all
		// motion, or only with a button held) and motion within a cell.
		u.sendMouse(vt.MouseEvent{Action: vt.MouseMotion, Button: e.Held,
			Mods: m, X: x, Y: y, AnyPressed: e.AnyHeld})
	}
	return linkChanged
}

// updateAutoscroll starts or stops scrolling while a selection is
// dragged past the top or bottom of the grid.
func (u *UI) updateAutoscroll() {
	if u.t.Autoscroll() == 0 {
		u.mouse.autoscrollAt = time.Time{}
		return
	}
	if u.mouse.autoscrollAt.IsZero() {
		u.mouse.autoscrollAt = time.Now().Add(autoscrollEvery)
	}
}

// autoscroll scrolls one step and extends the selection.
func (u *UI) autoscroll() {
	if !u.mouse.selecting {
		u.mouse.autoscrollAt = time.Time{}
		return
	}
	if err := u.t.AutoscrollTick(u.mouse.x, u.mouse.y, u.mouse.rect, u.Geometry(), u.autoscrollRows()); err != nil {
		fmt.Fprintln(os.Stderr, "dtty: select:", err)
	}
	u.mouse.autoscrollAt = time.Time{}
	u.updateAutoscroll()
	u.TerminalChanged()
	u.drawn = true
}

// MouseWheel scrolls: the program gets wheel events if it asked for
// mouse events; on the alternate screen the wheel sends arrow keys
// (less, man); otherwise it scrolls the scrollback, three rows a notch.
func (u *UI) MouseWheel(e Wheel) bool {
	if u.fonts == nil {
		return false
	}
	x, y, m := e.X, e.Y, e.Mods
	u.mouse.wheel += e.DY
	notches := int(u.mouse.wheel)
	u.mouse.wheel -= float64(notches)

	if u.mouse.selecting {
		// Dragging a selection: the wheel scrolls the scrollback and the
		// selection follows the pointer into what scrolled in, as in
		// Ghostty, whatever the program asked for.
		if notches == 0 {
			return false
		}
		u.t.Scroll(-notches * wheelRows)
		if err := u.t.SelectDrag(u.mouse.x, u.mouse.y, u.mouse.rect, u.Geometry()); err != nil {
			fmt.Fprintln(os.Stderr, "dtty: select:", err)
		}
		u.TerminalChanged()
		return true
	}
	if u.reporting(m) {
		btn := vt.WheelUp
		if notches < 0 {
			btn, notches = vt.WheelDown, -notches
		}
		for range notches {
			u.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: btn, Mods: m, X: x, Y: y})
		}
		u.mouse.wheelX += e.DX
		notches = int(u.mouse.wheelX)
		u.mouse.wheelX -= float64(notches)
		btn = vt.WheelRight
		if notches < 0 {
			btn, notches = vt.WheelLeft, -notches
		}
		for range notches {
			u.sendMouse(vt.MouseEvent{Action: vt.MousePress, Button: btn, Mods: m, X: x, Y: y})
		}
		return false
	}
	if notches == 0 {
		return false
	}
	if m&vt.ModShift == 0 && u.t.WheelSendsArrows() {
		// Wheel up (positive) moves up.
		if u.t.Arrows(-notches * wheelRows) {
			u.inputAt = time.Now()
		}
		return false
	}
	u.scrollBy(-notches * wheelRows)
	return true
}

// copyOnSelect copies a selection just made with the mouse, as the
// configuration says.
func (u *UI) copyOnSelect() {
	switch u.opt.CopyOnSelect {
	case CopyPrimary:
		u.copySelection(true, false)
	case CopyClipboard:
		u.copySelection(true, true)
	}
}

// copySelection copies the selected text to the primary selection and/or
// the clipboard. A copy to the clipboard shows a toast; one to the
// primary selection alone (which every drag makes) does not.
func (u *UI) copySelection(primary, clipboard bool) {
	u.t.SelectionText(func(text string, ok bool) {
		if !ok || text == "" {
			return
		}
		if primary {
			u.p.SetClipboard(text, true)
		}
		if clipboard && u.p.SetClipboard(text, false) {
			u.showToast(toastText)
		}
	})
}

// showToast shows a message over the window for toastTime.
func (u *UI) showToast(text string) {
	u.toast = text
	u.toastUntil = time.Now().Add(toastTime)
	u.drawn = true
}

// clearSelection removes the selection when the user types, as Ghostty
// does.
func (u *UI) clearSelection() {
	if u.mouse.selecting || !u.t.HasSelection() {
		return
	}
	u.t.ClearSelection()
}

// updatePointer shows the hand over a link, the I-beam over the grid,
// or the arrow while the program takes mouse events.
func (u *UI) updatePointer() {
	kind := PointerText
	switch {
	case u.mouse.onLink:
		kind = PointerLink
	case u.t.MouseTracking():
		kind = PointerArrow
	}
	if u.mouse.pointerSet && kind == u.mouse.pointer {
		return
	}
	u.mouse.pointer, u.mouse.pointerSet = kind, true
	u.p.SetPointer(kind)
}

// hidePointer hides the mouse pointer while the user types, if the
// configuration asks for it, as Ghostty's mouse-hide-while-typing does.
// The pointer comes back when the mouse moves, a button is pressed or
// released, the wheel turns or the focus changes. It is hidden also
// while the program takes mouse events, as in Ghostty.
func (u *UI) hidePointer() {
	if !u.opt.HidePointerWhileTyping || u.mouse.hidden {
		return
	}
	u.mouse.hidden = true
	u.p.ShowPointer(false)
	u.mouse.lookCol = -1 // the next motion looks for a link again
	if u.mouse.onLink {
		u.RefreshLink()
	}
}

// ShowPointer shows the mouse pointer hidden by hidePointer.
func (u *UI) ShowPointer() {
	if !u.mouse.hidden {
		return
	}
	u.mouse.hidden = false
	u.p.ShowPointer(true)
}
