package gui

/*
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/vt"
)

// handle processes one SDL event and reports whether the window needs to
// be presented again.
func (a *App) handle(e event) bool {
	switch e.typ {
	case C.SDL_EVENT_WINDOW_PIXEL_SIZE_CHANGED:
		a.updatePixelSize()
		a.terminalChanged()
		a.refreshAfterResize()
		return true
	case C.SDL_EVENT_WINDOW_DISPLAY_SCALE_CHANGED:
		if err := a.loadFonts(); err == nil {
			a.updatePixelSize()
			a.terminalChanged()
		}
		return true
	case C.SDL_EVENT_RENDER_TARGETS_RESET, C.SDL_EVENT_RENDER_DEVICE_RESET:
		if a.screenTex != nil {
			C.SDL_DestroyTexture(a.screenTex)
			a.screenTex = nil
		}
		if a.textTex != nil {
			C.SDL_DestroyTexture(a.textTex)
			a.textTex = nil
		}
		a.forgetImageTextures()
		a.resetAtlas()
		a.paintDirty()
		return true
	case C.SDL_EVENT_WINDOW_EXPOSED:
		return true
	case C.SDL_EVENT_WINDOW_FOCUS_GAINED, C.SDL_EVENT_WINDOW_FOCUS_LOST:
		// As Ghostty: a focus change shows the pointer; typing hides it
		// again.
		a.showPointer()
		a.focused = e.typ == C.SDL_EVENT_WINDOW_FOCUS_GAINED
		if !a.focused {
			a.preedit = paint.Preedit{} // the input method resets on focus loss
			a.pending = nil
		}
		if b, err := a.term.EncodeFocus(a.focused); err == nil {
			a.send(b)
		}
		if a.focused {
			// The user has seen what finished or failed.
			a.term.StatusSeen()
			a.updateTitle()
		}
		a.updateBlink()
		return true
	case C.SDL_EVENT_KEY_DOWN:
		present := a.keyDown(e)
		if modifierKey[keys[C.SDL_Scancode(e.scan)]] && a.refreshLink() {
			// The modifiers that links need (link.modifiers, or Shift
			// while the program takes mouse events) changed.
			present = true
		}
		return present
	case C.SDL_EVENT_KEY_UP:
		a.keyUp(e)
		if modifierKey[keys[C.SDL_Scancode(e.scan)]] {
			return a.refreshLink()
		}
	case C.SDL_EVENT_TEXT_EDITING:
		a.editing(e)
		return true
	case C.SDL_EVENT_TEXT_INPUT:
		return a.commit(e)
	case C.SDL_EVENT_MOUSE_WHEEL:
		a.showPointer()
		return a.wheel(e)
	case C.SDL_EVENT_MOUSE_BUTTON_DOWN:
		a.showPointer()
		return a.mouseDown(e)
	case C.SDL_EVENT_MOUSE_BUTTON_UP:
		a.showPointer()
		return a.mouseUp(e)
	case C.SDL_EVENT_MOUSE_MOTION:
		return a.mouseMotion(e)
	case C.SDL_EVENT_WINDOW_MOUSE_LEAVE:
		return a.mouseLeft()
	}
	return false
}

// send writes input for the program to the pty.
func (a *App) send(b []byte) {
	if len(b) > 0 {
		a.inputAt = time.Now()
		a.master.Write(b)
	}
}

// typed is called before input the user typed or pasted is sent: the
// selection goes away and the cursor stops blinking for a moment, as in
// Ghostty, and the pty's mode is watched for password input.
func (a *App) typed() {
	a.clearSelection()
	a.resetBlink()
	a.watchPassword()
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

// keyDown handles a key press. A key that types text is held until its
// text arrives (SDL_EVENT_TEXT_INPUT, after the key event), so that both
// are encoded together; other keys are sent at once. It reports whether
// the window needs to be presented again.
func (a *App) keyDown(e event) bool {
	if e.repeat && bool(C.dtty_key_up_queued(C.int(e.scan))) {
		// The key was already released. With Fcitx 5 under Wayland, SDL
		// sends, on release, the repeats it thinks are due since the
		// press (seen in ng). No repeat comes after a release.
		return false
	}
	if a.preedit.Text != "" {
		// The input method is composing: Enter, Escape, arrows and so on
		// belong to it.
		return false
	}
	// Typing in the window means the user has seen what finished or
	// failed while it had the focus.
	a.term.StatusSeen()
	a.updateTitle()
	a.suppressText = false
	a.pending = nil
	m := mods(e.mod)
	chord := m&(vt.ModCtrl|vt.ModAlt|vt.ModSuper) != 0
	shift := m&vt.ModShift != 0
	ctrlShift := m&vt.ModCtrl != 0 && shift && m&(vt.ModAlt|vt.ModSuper) == 0

	switch {
	case ctrlShift && e.unshifted == 'v', shift && !chord && e.key == C.SDLK_INSERT:
		a.paste(C.dtty_clipboard_text())
		a.suppressText = true
		return false
	case ctrlShift && e.unshifted == 'c':
		// Copy the selection to the clipboard. Without a selection the
		// key does nothing: it must not reach the program as ^C.
		a.copySelection(false, true)
		a.suppressText = true
		return a.toast != ""
	case shift && !chord && e.key == C.SDLK_PAGEUP:
		a.scrollBy(-a.scr.Height / 2)
		return true
	case shift && !chord && e.key == C.SDLK_PAGEDOWN:
		a.scrollBy(a.scr.Height / 2)
		return true
	}

	ev, ok := keyEvent(e)
	if !ok {
		return false
	}
	if !chord && printable(e.typed) {
		// Text follows as SDL_EVENT_TEXT_INPUT.
		a.pending = &ev
		return false
	}
	// A key without text (Enter, arrows...) or a chord: Ctrl+C is sent
	// as ^C from the key and its modifiers, not from text. SDL may still
	// send a text event for it; it is dropped.
	a.sendKey(ev)
	a.suppressText = chord
	return false
}

// keyUp sends a key release, which only the Kitty keyboard protocol with
// release events reports.
func (a *App) keyUp(e event) {
	ev, ok := keyEvent(e)
	if !ok {
		return
	}
	ev.Release = true
	if b, err := a.term.EncodeKey(ev); err == nil {
		a.send(b)
	}
}

func (a *App) sendKey(ev vt.KeyEvent) {
	b, err := a.term.EncodeKey(ev)
	if err != nil || len(b) == 0 {
		return
	}
	a.typed()
	if !ev.Repeat && !modifierKey[ev.Key] {
		// As Ghostty, only on a press: a repeat does not hide the
		// pointer again after the mouse moved. A modifier alone (sent
		// by the Kitty keyboard protocol) does not hide it.
		a.hidePointer()
	}
	a.term.ScrollToBottom()
	a.send(b)
	a.terminalChanged()
}

// editing takes the input method's preedit text: drawn by dtty at the
// cursor, not sent to the program until committed.
func (a *App) editing(e event) {
	cursor := e.editStart
	if cursor < 0 {
		cursor = utf8.RuneCountInString(e.text)
	}
	a.preedit = paint.Preedit{Text: e.text, Cursor: cursor, SelLen: e.editLength}
	a.pending = nil
}

// commit sends text typed, or committed by the input method, and reports
// whether the window needs to be presented (a preedit went away).
func (a *App) commit(e event) bool {
	wasComposing := a.preedit.Text != ""
	a.preedit = paint.Preedit{}
	pending := a.pending
	a.pending = nil
	if a.suppressText && !wasComposing {
		a.suppressText = false
		return false
	}
	a.suppressText = false
	if pending != nil && !wasComposing {
		// The text of the key just pressed.
		pending.Text = e.text
		a.sendKey(*pending)
		return false
	}
	// Text from the input method: sent as typed text.
	a.typed()
	a.hidePointer()
	a.term.ScrollToBottom()
	a.send([]byte(e.text))
	a.terminalChanged()
	return wasComposing
}

// paste sends clipboard text (from C, freed here) to the program,
// bracketed if it asked for that.
func (a *App) paste(p *C.char) {
	if p == nil {
		return
	}
	text := C.GoString(p)
	C.SDL_free(unsafe.Pointer(p))
	b, err := a.term.EncodePaste([]byte(text))
	if err != nil {
		return
	}
	a.typed()
	a.term.ScrollToBottom()
	a.send(b)
	a.terminalChanged()
}

func (a *App) scrollBy(rows int) {
	a.term.Scroll(rows)
	a.terminalChanged()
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
