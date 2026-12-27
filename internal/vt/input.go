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
	// Text is what the key types with the current layout and modifiers.
	// It is empty for keys that type nothing, for releases, and for
	// chords with Ctrl, Alt or Super, which are encoded from Key, Mods
	// and Unshifted. The exception is a chord that TextWithAlt reports.
	Text string
	// Unshifted is the character the key types without modifiers, or 0.
	Unshifted rune
}

// TextWithAlt reports whether a key pressed with m needs its Text although
// Alt is held: with Alt and Shift, and neither Ctrl nor Super. Without the
// text libghostty takes Unshifted in the legacy encoding, and Shift is
// lost: Alt+Shift+O sent ESC o. With Ctrl or Super held the text must stay
// empty: Super+Shift+O would type "O", and Ctrl+Alt+Shift+O would be sent
// as CSI 111;8u instead of ESC o.
func TextWithAlt(m Mods) bool {
	return m&(ModShift|ModCtrl|ModAlt|ModSuper) == ModShift|ModAlt
}

// EncodeKey returns the bytes to send to the program for a key, following
// the modes it has set (application cursor keys, the Kitty keyboard
// protocol and so on). It returns nil when the key sends nothing.
func (vt *Terminal) EncodeKey(e KeyEvent) ([]byte, error) {
	if err := vt.enc.SetFromTerminal(vt.t); err != nil {
		return nil, err
	}
	if m, ok := legacyMods(e); ok {
		legacy, err := vt.legacyKeys()
		if err != nil {
			return nil, err
		}
		if legacy {
			e.Mods = m
		}
	}
	return vt.encode(e)
}

// legacyMods returns the modifiers that Enter and Tab are sent with when
// the program asked for no extended keys, and whether e is such a key.
//
// libghostty, like Ghostty, sends Ctrl, Shift or Super with Enter and
// Ctrl or Super with Tab as CSI 27;mods;13~ (or ;9~) even then. xterm
// sends them so only with modifyOtherKeys, and plain CR or TAB without
// it. A shell that did not ask for them reads the start of the sequence
// as an unknown key and types the rest: Ctrl+Enter put ";5;13~" on the
// zsh command line. (Ghostty itself binds Ctrl+Enter to fullscreen by
// default, so its shell never sees it.) Alt still prefixes ESC, and
// Shift+Tab stays CSI Z, as in xterm.
func legacyMods(e KeyEvent) (Mods, bool) {
	const extra = ModCtrl | ModShift | ModSuper
	if e.Release || e.Mods&extra == 0 {
		return 0, false
	}
	keep := ModAlt
	switch e.Key {
	case ghostty.KeyEnter:
	case ghostty.KeyTab:
		if e.Mods&ModShift != 0 {
			keep = ModShift
		}
	default:
		return 0, false
	}
	// Lock keys and the sides of the kept modifiers stay as they were.
	return e.Mods&^(extra|ModAlt) | e.Mods&keep, true
}

// legacyKeys reports whether keys are sent in the legacy encoding: the
// program turned on neither the Kitty keyboard protocol nor xterm's
// modifyOtherKeys mode 2.
func (vt *Terminal) legacyKeys() (bool, error) {
	flags, err := vt.t.KittyKeyboardFlags()
	if err != nil || flags != ghostty.KittyKeyDisabled {
		return false, err
	}
	state2, err := vt.t.ModifyOtherKeysState2()
	return !state2, err
}

// encode encodes e with the encoder's current options.
func (vt *Terminal) encode(e KeyEvent) ([]byte, error) {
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
