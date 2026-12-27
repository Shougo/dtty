package gui

import (
	"testing"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/vt"
)

// SDL's values used below (SDL_scancode.h, SDL_keycode.h): test files
// cannot use cgo.
const (
	scanO     = 18
	scan1     = 30
	scanEnter = 40
	modLShift = 0x0001
	modLCtrl  = 0x0040
	modLAlt   = 0x0100
	modLGUI   = 0x0400
)

// Only a key pressed with Alt and Shift, and no other chord modifier,
// carries its text: SDL delivers that of the others, or they need none.
func TestPressEventText(t *testing.T) {
	const altShift = modLAlt | modLShift
	tests := []struct {
		name             string
		scan             int
		mod              uint16
		typed, unshifted uint32
		want             vt.KeyEvent
	}{
		{"alt+shift+o", scanO, altShift, 'O', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModAlt | vt.ModShift, Text: "O", Unshifted: 'o'}},
		{"alt+shift+1", scan1, altShift, '!', '1',
			vt.KeyEvent{Key: ghostty.KeyDigit1, Mods: vt.ModAlt | vt.ModShift, Text: "!", Unshifted: '1'}},
		{"alt+shift+enter", scanEnter, altShift, '\r', '\r',
			vt.KeyEvent{Key: ghostty.KeyEnter, Mods: vt.ModAlt | vt.ModShift}},
		{"o", scanO, 0, 'o', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Unshifted: 'o'}},
		{"shift+o", scanO, modLShift, 'O', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModShift, Unshifted: 'o'}},
		{"alt+o", scanO, modLAlt, 'o', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModAlt, Unshifted: 'o'}},
		{"ctrl+alt+shift+o", scanO, altShift | modLCtrl, 'O', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModCtrl | vt.ModAlt | vt.ModShift, Unshifted: 'o'}},
		{"alt+shift+super+o", scanO, altShift | modLGUI, 'O', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModAlt | vt.ModShift | vt.ModSuper, Unshifted: 'o'}},
		{"super+shift+o", scanO, modLShift | modLGUI, 'O', 'o',
			vt.KeyEvent{Key: ghostty.KeyO, Mods: vt.ModShift | vt.ModSuper, Unshifted: 'o'}},
	}
	for _, tt := range tests {
		e := event{scan: tt.scan, mod: tt.mod, typed: tt.typed, unshifted: tt.unshifted}
		if got, ok := pressEvent(e); !ok || got != tt.want {
			t.Errorf("%s pressed: %+v, %v, want %+v", tt.name, got, ok, tt.want)
		}
		// A release has no text.
		if got, ok := keyEvent(e); !ok || got.Text != "" {
			t.Errorf("%s released: %+v, %v", tt.name, got, ok)
		}
	}
}
