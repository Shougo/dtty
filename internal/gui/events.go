package gui

/*
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"unicode/utf8"

	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
)

// handle processes one SDL event and reports whether the window needs to
// be presented again.
func (a *App) handle(e event) bool {
	u := a.u
	switch e.typ {
	case C.SDL_EVENT_WINDOW_PIXEL_SIZE_CHANGED:
		a.updatePixelSize()
		u.TerminalChanged()
		u.RefreshAfterResize()
		return true
	case C.SDL_EVENT_WINDOW_DISPLAY_SCALE_CHANGED:
		if err := a.loadFonts(); err == nil {
			a.updatePixelSize()
			u.TerminalChanged()
		}
		return true
	case C.SDL_EVENT_WINDOW_EXPOSED:
		return true
	case C.SDL_EVENT_WINDOW_FOCUS_GAINED, C.SDL_EVENT_WINDOW_FOCUS_LOST:
		u.Focus(e.typ == C.SDL_EVENT_WINDOW_FOCUS_GAINED)
		return true
	case C.SDL_EVENT_KEY_DOWN:
		present := a.keyDown(e)
		if ui.ModifierKey(keys[C.SDL_Scancode(e.scan)]) && u.RefreshLink() {
			// The modifiers that links need (link.modifiers, or Shift
			// while the program takes mouse events) changed.
			present = true
		}
		return present
	case C.SDL_EVENT_KEY_UP:
		if ev, ok := keyEvent(e); ok {
			u.KeyUp(ev)
		}
		if ui.ModifierKey(keys[C.SDL_Scancode(e.scan)]) {
			return u.RefreshLink()
		}
	case C.SDL_EVENT_TEXT_EDITING:
		cursor := e.editStart
		if cursor < 0 {
			cursor = utf8.RuneCountInString(e.text)
		}
		u.Editing(paint.Preedit{Text: e.text, Cursor: cursor, SelLen: e.editLength})
		return true
	case C.SDL_EVENT_TEXT_INPUT:
		return u.Commit(e.text)
	case C.SDL_EVENT_MOUSE_WHEEL:
		u.ShowPointer()
		x, y := a.toPixels(e.mouseX, e.mouseY)
		return u.MouseWheel(ui.Wheel{X: x, Y: y, DX: float64(e.x), DY: float64(e.y), Mods: mods(e.mod)})
	case C.SDL_EVENT_MOUSE_BUTTON_DOWN:
		u.ShowPointer()
		return u.MouseDown(a.mouseEvent(e))
	case C.SDL_EVENT_MOUSE_BUTTON_UP:
		u.ShowPointer()
		return u.MouseUp(a.mouseEvent(e))
	case C.SDL_EVENT_MOUSE_MOTION:
		return u.MouseMotion(a.mouseEvent(e))
	case C.SDL_EVENT_WINDOW_MOUSE_LEAVE:
		return u.MouseLeft()
	}
	return false
}

// keyEvent builds the vt key event for an SDL key event, without text.
func keyEvent(e event) (vt.KeyEvent, bool) {
	k, ok := keys[C.SDL_Scancode(e.scan)]
	if !ok {
		return vt.KeyEvent{}, false
	}
	ev := vt.KeyEvent{Key: k, Mods: mods(e.mod), Repeat: e.repeat}
	if printable(e.unshifted) {
		ev.Unshifted = rune(e.unshifted)
	}
	return ev, true
}

// pressEvent is keyEvent for a key press or repeat, with the text for the
// chords that need it: SDL sends no text event for a key with Alt.
func pressEvent(e event) (vt.KeyEvent, bool) {
	ev, ok := keyEvent(e)
	if ok && vt.TextWithAlt(ev.Mods) && printable(e.typed) {
		ev.Text = string(rune(e.typed))
	}
	return ev, ok
}

// keyDown handles a key press. A key that types text is held by the UI
// until its text arrives (SDL_EVENT_TEXT_INPUT, after the key event), so
// that both are encoded together.
func (a *App) keyDown(e event) bool {
	if e.repeat && bool(C.dtty_key_up_queued(C.int(e.scan))) {
		// The key was already released. With Fcitx 5 under Wayland, SDL
		// sends, on release, the repeats it thinks are due since the
		// press (seen in ng). No repeat comes after a release.
		return false
	}
	ev, known := pressEvent(e)
	special := ui.KeyOther
	switch e.key {
	case C.SDLK_INSERT:
		special = ui.KeyInsert
	case C.SDLK_PAGEUP:
		special = ui.KeyPageUp
	case C.SDLK_PAGEDOWN:
		special = ui.KeyPageDown
	case C.SDLK_UP:
		special = ui.KeyUp
	case C.SDLK_DOWN:
		special = ui.KeyDown
	}
	return a.u.KeyDown(ui.KeyPress{
		Event: ev, Known: known, Mods: mods(e.mod),
		Unshifted: rune(e.unshifted), Special: special,
		TextFollows: printable(e.typed),
	})
}

// toPixels converts window coordinates (points) to pixels.
func (a *App) toPixels(x, y float32) (float64, float64) {
	d := float64(C.dtty_pixel_density(a.win))
	return float64(x) * d, float64(y) * d
}

// mouseEvent converts an SDL button or motion event.
func (a *App) mouseEvent(e event) ui.Mouse {
	x, y := a.toPixels(e.x, e.y)
	return ui.Mouse{
		X: x, Y: y,
		Button:   sdlButton(e.button),
		Mods:     mods(e.mod),
		Held:     heldButton(e.state),
		LeftHeld: e.state&(1<<(C.SDL_BUTTON_LEFT-1)) != 0,
		AnyHeld:  e.state != 0,
		Time:     e.timestamp,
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

// setIMEArea tells the input method where the cursor (or the text being
// composed) is, so that its candidate window appears there. Only changes
// are sent.
func (a *App) setIMEArea(r paint.Rect, cursorX int) {
	d := float64(C.dtty_pixel_density(a.win))
	pt := func(v int) int { return int(float64(v) / d) }
	v := [5]int{pt(r.X), pt(r.Y), max(1, pt(r.W)), max(1, pt(r.H)), pt(cursorX)}
	if v == a.imeArea {
		return
	}
	a.imeArea = v
	C.dtty_set_text_input_area(a.win, C.int(v[0]), C.int(v[1]), C.int(v[2]), C.int(v[3]), C.int(v[4]))
}
