package vt

import (
	ghostty "go.mitchellh.com/libghostty"
)

// Key is a physical key, named after W3C key codes (ghostty.KeyA...).
type Key = ghostty.Key

// Mods are the modifier keys held.
type Mods = ghostty.Mods

const (
	ModShift = ghostty.ModShift
	ModCtrl  = ghostty.ModCtrl
	ModAlt   = ghostty.ModAlt
	ModSuper = ghostty.ModSuper
)

// KeyEvent is one key press, repeat or release.
type KeyEvent struct {
	Key     Key
	Mods    Mods
	Release bool
	Repeat  bool
	// Text is what the key types with the current layout and modifiers
	// (empty for keys that type nothing, and with Ctrl or Alt held).
	Text string
	// Unshifted is the character the key types without modifiers, or 0.
	Unshifted rune
}

// EncodeKey returns the bytes to send to the program for a key, following
// the modes it has set (application cursor keys, the Kitty keyboard
// protocol and so on). It returns nil when the key sends nothing.
func (vt *Terminal) EncodeKey(e KeyEvent) ([]byte, error) {
	if err := vt.enc.SetFromTerminal(vt.t); err != nil {
		return nil, err
	}
	action := ghostty.KeyActionPress
	switch {
	case e.Release:
		action = ghostty.KeyActionRelease
	case e.Repeat:
		action = ghostty.KeyActionRepeat
	}
	ev := vt.kev
	if err := ev.SetAction(action); err != nil {
		return nil, err
	}
	if err := ev.SetKey(e.Key); err != nil {
		return nil, err
	}
	if err := ev.SetMods(e.Mods); err != nil {
		return nil, err
	}
	// Shift is consumed when it changed the text ('A' for Shift+a).
	var consumed Mods
	if e.Text != "" && e.Mods&ModShift != 0 {
		consumed = ModShift
	}
	if err := ev.SetConsumedMods(consumed); err != nil {
		return nil, err
	}
	if err := ev.SetComposing(false); err != nil {
		return nil, err
	}
	if err := ev.SetUTF8(e.Text); err != nil {
		return nil, err
	}
	if err := ev.SetUnshiftedCodepoint(e.Unshifted); err != nil {
		return nil, err
	}
	return vt.enc.Encode(ev)
}

// EncodePaste returns the bytes for pasting text: bracketed if the
// program asked for bracketed paste.
func (vt *Terminal) EncodePaste(text []byte) ([]byte, error) {
	bracketed, err := vt.t.Mode(ghostty.ModeBracketedPaste)
	if err != nil {
		return nil, err
	}
	return ghostty.PasteEncode(text, bracketed)
}

// EncodeFocus returns the focus report for the program, or nil if it did
// not ask for focus events.
func (vt *Terminal) EncodeFocus(focused bool) ([]byte, error) {
	on, err := vt.t.Mode(ghostty.ModeFocusEvent)
	if err != nil || !on {
		return nil, err
	}
	ev := ghostty.FocusLost
	if focused {
		ev = ghostty.FocusGained
	}
	return ghostty.FocusEncode(ev)
}
