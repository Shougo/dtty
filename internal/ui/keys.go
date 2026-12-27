package ui

import (
	"time"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/paint"
	"github.com/Shougo/dtty/internal/vt"
)

// SpecialKey names the keys that dtty's own shortcuts use, by what they
// type in the current layout.
type SpecialKey int

const (
	KeyOther SpecialKey = iota
	KeyInsert
	KeyPageUp
	KeyPageDown
	KeyUp
	KeyDown
)

// KeyPress is a key pressed or repeated.
type KeyPress struct {
	// Event is the key for the terminal, if Known. Its Text is empty
	// when the text follows (TextFollows), and in most chords (see
	// vt.KeyEvent).
	Event vt.KeyEvent
	Known bool
	// Mods are the modifiers held.
	Mods vt.Mods
	// Unshifted is the character the key types without modifiers, or 0.
	Unshifted rune
	// Special is the key for the shortcuts.
	Special SpecialKey
	// TextFollows says that the key types a character, which the
	// platform delivers after the key (Commit), so that both are encoded
	// together. When false, the key is sent at once with Event.Text.
	TextFollows bool
}

// ModifierKey reports whether k is a modifier key: pressed alone, it
// does not hide the pointer.
func ModifierKey(k vt.Key) bool { return modifierKey[k] }

var modifierKey = map[ghostty.Key]bool{
	ghostty.KeyControlLeft:  true,
	ghostty.KeyShiftLeft:    true,
	ghostty.KeyAltLeft:      true,
	ghostty.KeyMetaLeft:     true,
	ghostty.KeyControlRight: true,
	ghostty.KeyShiftRight:   true,
	ghostty.KeyAltRight:     true,
	ghostty.KeyMetaRight:    true,
}

// typed is called before input the user typed or pasted is sent: the
// selection goes away and the cursor stops blinking for a moment, as in
// Ghostty, and the pty's mode is watched for password input.
func (u *UI) typed() {
	u.clearSelection()
	u.resetBlink()
	u.watchPassword()
}

// KeyDown handles a key press. A key that types text is held until its
// text arrives (Commit), so that both are encoded together; other keys
// are sent at once. It reports whether the window needs to be presented
// again.
func (u *UI) KeyDown(k KeyPress) bool {
	if u.preedit.Text != "" {
		// The input method is composing: Enter, Escape, arrows and so on
		// belong to it.
		return false
	}
	// Typing in the window means the user has seen what finished or
	// failed while it had the focus.
	u.t.StatusSeen()
	u.updateTitle()
	u.suppressText = false
	u.pending = nil
	m := k.Mods
	chord := m&(vt.ModCtrl|vt.ModAlt|vt.ModSuper) != 0
	shift := m&vt.ModShift != 0
	ctrlShift := m&vt.ModCtrl != 0 && shift && m&(vt.ModAlt|vt.ModSuper) == 0

	switch {
	case ctrlShift && k.Unshifted == 'v', shift && !chord && k.Special == KeyInsert:
		if text, ok := u.p.ClipboardText(false); ok {
			u.paste(text)
		}
		u.suppressText = true
		return false
	case ctrlShift && k.Unshifted == 'c':
		// Copy the selection to the clipboard. Without a selection the
		// key does nothing: it must not reach the program as ^C.
		u.copySelection(false, true)
		u.suppressText = true
		return u.toast != ""
	case ctrlShift && k.Unshifted == 'q' && u.session:
		// Detach from the session: the program goes on in the daemon.
		// Without a session the key reaches the program as usual.
		u.detach = true
		u.suppressText = true
		return false
	case shift && !chord && k.Special == KeyPageUp:
		u.scrollBy(-u.scr.Height / 2)
		return true
	case shift && !chord && k.Special == KeyPageDown:
		u.scrollBy(u.scr.Height / 2)
		return true
	case ctrlShift && k.Special == KeyUp && !u.t.AltScreen():
		u.scrollPrompt(-1)
		return true
	case ctrlShift && k.Special == KeyDown && !u.t.AltScreen():
		u.scrollPrompt(1)
		return true
	}

	if !k.Known {
		return false
	}
	ev := k.Event
	if !chord && k.TextFollows {
		u.pending = &ev
		return false
	}
	// A key without text (Enter, arrows...) or a chord: Ctrl+C is sent
	// as ^C from the key and its modifiers, not from text. The platform
	// may still deliver text for it; it is dropped.
	u.sendKey(ev)
	u.suppressText = chord
	return false
}

// KeyUp sends a key release, which only the Kitty keyboard protocol with
// release events reports.
func (u *UI) KeyUp(ev vt.KeyEvent) {
	// The text of a chord comes before its release: what comes after is
	// the input method's.
	u.suppressText = false
	ev.Release = true
	if u.t.Key(ev) {
		u.inputAt = time.Now()
	}
}

func (u *UI) sendKey(ev vt.KeyEvent) {
	if !u.t.Key(ev) {
		return
	}
	u.inputAt = time.Now()
	u.typed()
	if !ev.Repeat && !modifierKey[ev.Key] {
		// As Ghostty, only on a press: a repeat does not hide the
		// pointer again after the mouse moved. A modifier alone (sent
		// by the Kitty keyboard protocol) does not hide it.
		u.hidePointer()
	}
	u.TerminalChanged()
}

// Editing takes the input method's preedit text: drawn by dtty at the
// cursor, not sent to the program until committed.
func (u *UI) Editing(p paint.Preedit) {
	u.preedit = p
	u.pending = nil
}

// Commit sends text typed, or committed by the input method, and reports
// whether the window needs to be presented (a preedit went away).
func (u *UI) Commit(text string) bool {
	wasComposing := u.preedit.Text != ""
	u.preedit = paint.Preedit{}
	pending := u.pending
	u.pending = nil
	if u.suppressText && !wasComposing {
		u.suppressText = false
		return false
	}
	u.suppressText = false
	if pending != nil && !wasComposing {
		// The text of the key just pressed.
		pending.Text = text
		u.sendKey(*pending)
		return false
	}
	// Text from the input method: sent as typed text.
	if text != "" {
		u.t.Text(text)
		u.inputAt = time.Now()
	}
	u.typed()
	u.hidePointer()
	u.TerminalChanged()
	return wasComposing
}

// paste sends text to the program, bracketed if it asked for that.
func (u *UI) paste(text string) {
	if !u.t.Paste(text) {
		return
	}
	u.inputAt = time.Now()
	u.typed()
	u.TerminalChanged()
}

func (u *UI) scrollBy(rows int) {
	u.t.Scroll(rows)
	u.TerminalChanged()
}

// scrollPrompt moves the view to the previous (-1) or next (1) shell
// prompt.
func (u *UI) scrollPrompt(n int) {
	u.t.ScrollPrompt(n)
	u.TerminalChanged()
}
