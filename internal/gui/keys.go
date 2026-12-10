package gui

/*
#include "sdl.h"
*/
import "C"

import (
	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/vt"
)

// keys maps SDL scancodes (USB HID usages, the physical key) to
// libghostty's keys (W3C key codes, also physical). The Kitty keyboard
// protocol reports the physical key, so the scancode is used rather than
// the keycode, which follows the layout.
var keys = map[C.SDL_Scancode]ghostty.Key{
	C.SDL_SCANCODE_A: ghostty.KeyA, C.SDL_SCANCODE_B: ghostty.KeyB,
	C.SDL_SCANCODE_C: ghostty.KeyC, C.SDL_SCANCODE_D: ghostty.KeyD,
	C.SDL_SCANCODE_E: ghostty.KeyE, C.SDL_SCANCODE_F: ghostty.KeyF,
	C.SDL_SCANCODE_G: ghostty.KeyG, C.SDL_SCANCODE_H: ghostty.KeyH,
	C.SDL_SCANCODE_I: ghostty.KeyI, C.SDL_SCANCODE_J: ghostty.KeyJ,
	C.SDL_SCANCODE_K: ghostty.KeyK, C.SDL_SCANCODE_L: ghostty.KeyL,
	C.SDL_SCANCODE_M: ghostty.KeyM, C.SDL_SCANCODE_N: ghostty.KeyN,
	C.SDL_SCANCODE_O: ghostty.KeyO, C.SDL_SCANCODE_P: ghostty.KeyP,
	C.SDL_SCANCODE_Q: ghostty.KeyQ, C.SDL_SCANCODE_R: ghostty.KeyR,
	C.SDL_SCANCODE_S: ghostty.KeyS, C.SDL_SCANCODE_T: ghostty.KeyT,
	C.SDL_SCANCODE_U: ghostty.KeyU, C.SDL_SCANCODE_V: ghostty.KeyV,
	C.SDL_SCANCODE_W: ghostty.KeyW, C.SDL_SCANCODE_X: ghostty.KeyX,
	C.SDL_SCANCODE_Y: ghostty.KeyY, C.SDL_SCANCODE_Z: ghostty.KeyZ,

	C.SDL_SCANCODE_1: ghostty.KeyDigit1, C.SDL_SCANCODE_2: ghostty.KeyDigit2,
	C.SDL_SCANCODE_3: ghostty.KeyDigit3, C.SDL_SCANCODE_4: ghostty.KeyDigit4,
	C.SDL_SCANCODE_5: ghostty.KeyDigit5, C.SDL_SCANCODE_6: ghostty.KeyDigit6,
	C.SDL_SCANCODE_7: ghostty.KeyDigit7, C.SDL_SCANCODE_8: ghostty.KeyDigit8,
	C.SDL_SCANCODE_9: ghostty.KeyDigit9, C.SDL_SCANCODE_0: ghostty.KeyDigit0,

	C.SDL_SCANCODE_RETURN:         ghostty.KeyEnter,
	C.SDL_SCANCODE_ESCAPE:         ghostty.KeyEscape,
	C.SDL_SCANCODE_BACKSPACE:      ghostty.KeyBackspace,
	C.SDL_SCANCODE_TAB:            ghostty.KeyTab,
	C.SDL_SCANCODE_SPACE:          ghostty.KeySpace,
	C.SDL_SCANCODE_MINUS:          ghostty.KeyMinus,
	C.SDL_SCANCODE_EQUALS:         ghostty.KeyEqual,
	C.SDL_SCANCODE_LEFTBRACKET:    ghostty.KeyBracketLeft,
	C.SDL_SCANCODE_RIGHTBRACKET:   ghostty.KeyBracketRight,
	C.SDL_SCANCODE_BACKSLASH:      ghostty.KeyBackslash,
	C.SDL_SCANCODE_NONUSHASH:      ghostty.KeyBackslash,
	C.SDL_SCANCODE_SEMICOLON:      ghostty.KeySemicolon,
	C.SDL_SCANCODE_APOSTROPHE:     ghostty.KeyQuote,
	C.SDL_SCANCODE_GRAVE:          ghostty.KeyBackquote,
	C.SDL_SCANCODE_COMMA:          ghostty.KeyComma,
	C.SDL_SCANCODE_PERIOD:         ghostty.KeyPeriod,
	C.SDL_SCANCODE_SLASH:          ghostty.KeySlash,
	C.SDL_SCANCODE_CAPSLOCK:       ghostty.KeyCapsLock,
	C.SDL_SCANCODE_NONUSBACKSLASH: ghostty.KeyIntlBackslash,
	C.SDL_SCANCODE_INTERNATIONAL1: ghostty.KeyIntlRo,
	C.SDL_SCANCODE_INTERNATIONAL3: ghostty.KeyIntlYen,
	C.SDL_SCANCODE_INTERNATIONAL2: ghostty.KeyKanaMode,
	C.SDL_SCANCODE_INTERNATIONAL4: ghostty.KeyConvert,
	C.SDL_SCANCODE_INTERNATIONAL5: ghostty.KeyNonConvert,

	C.SDL_SCANCODE_F1: ghostty.KeyF1, C.SDL_SCANCODE_F2: ghostty.KeyF2,
	C.SDL_SCANCODE_F3: ghostty.KeyF3, C.SDL_SCANCODE_F4: ghostty.KeyF4,
	C.SDL_SCANCODE_F5: ghostty.KeyF5, C.SDL_SCANCODE_F6: ghostty.KeyF6,
	C.SDL_SCANCODE_F7: ghostty.KeyF7, C.SDL_SCANCODE_F8: ghostty.KeyF8,
	C.SDL_SCANCODE_F9: ghostty.KeyF9, C.SDL_SCANCODE_F10: ghostty.KeyF10,
	C.SDL_SCANCODE_F11: ghostty.KeyF11, C.SDL_SCANCODE_F12: ghostty.KeyF12,
	C.SDL_SCANCODE_F13: ghostty.KeyF13, C.SDL_SCANCODE_F14: ghostty.KeyF14,
	C.SDL_SCANCODE_F15: ghostty.KeyF15, C.SDL_SCANCODE_F16: ghostty.KeyF16,
	C.SDL_SCANCODE_F17: ghostty.KeyF17, C.SDL_SCANCODE_F18: ghostty.KeyF18,
	C.SDL_SCANCODE_F19: ghostty.KeyF19, C.SDL_SCANCODE_F20: ghostty.KeyF20,
	C.SDL_SCANCODE_F21: ghostty.KeyF21, C.SDL_SCANCODE_F22: ghostty.KeyF22,
	C.SDL_SCANCODE_F23: ghostty.KeyF23, C.SDL_SCANCODE_F24: ghostty.KeyF24,

	C.SDL_SCANCODE_PRINTSCREEN: ghostty.KeyPrintScreen,
	C.SDL_SCANCODE_SCROLLLOCK:  ghostty.KeyScrollLock,
	C.SDL_SCANCODE_PAUSE:       ghostty.KeyPause,
	C.SDL_SCANCODE_INSERT:      ghostty.KeyInsert,
	C.SDL_SCANCODE_HOME:        ghostty.KeyHome,
	C.SDL_SCANCODE_PAGEUP:      ghostty.KeyPageUp,
	C.SDL_SCANCODE_DELETE:      ghostty.KeyDelete,
	C.SDL_SCANCODE_END:         ghostty.KeyEnd,
	C.SDL_SCANCODE_PAGEDOWN:    ghostty.KeyPageDown,
	C.SDL_SCANCODE_RIGHT:       ghostty.KeyArrowRight,
	C.SDL_SCANCODE_LEFT:        ghostty.KeyArrowLeft,
	C.SDL_SCANCODE_DOWN:        ghostty.KeyArrowDown,
	C.SDL_SCANCODE_UP:          ghostty.KeyArrowUp,
	C.SDL_SCANCODE_APPLICATION: ghostty.KeyContextMenu,

	C.SDL_SCANCODE_NUMLOCKCLEAR: ghostty.KeyNumLock,
	C.SDL_SCANCODE_KP_DIVIDE:    ghostty.KeyNumpadDivide,
	C.SDL_SCANCODE_KP_MULTIPLY:  ghostty.KeyNumpadMultiply,
	C.SDL_SCANCODE_KP_MINUS:     ghostty.KeyNumpadSubtract,
	C.SDL_SCANCODE_KP_PLUS:      ghostty.KeyNumpadAdd,
	C.SDL_SCANCODE_KP_ENTER:     ghostty.KeyNumpadEnter,
	C.SDL_SCANCODE_KP_1:         ghostty.KeyNumpad1,
	C.SDL_SCANCODE_KP_2:         ghostty.KeyNumpad2,
	C.SDL_SCANCODE_KP_3:         ghostty.KeyNumpad3,
	C.SDL_SCANCODE_KP_4:         ghostty.KeyNumpad4,
	C.SDL_SCANCODE_KP_5:         ghostty.KeyNumpad5,
	C.SDL_SCANCODE_KP_6:         ghostty.KeyNumpad6,
	C.SDL_SCANCODE_KP_7:         ghostty.KeyNumpad7,
	C.SDL_SCANCODE_KP_8:         ghostty.KeyNumpad8,
	C.SDL_SCANCODE_KP_9:         ghostty.KeyNumpad9,
	C.SDL_SCANCODE_KP_0:         ghostty.KeyNumpad0,
	C.SDL_SCANCODE_KP_PERIOD:    ghostty.KeyNumpadDecimal,
	C.SDL_SCANCODE_KP_EQUALS:    ghostty.KeyNumpadEqual,
	C.SDL_SCANCODE_KP_COMMA:     ghostty.KeyNumpadComma,

	C.SDL_SCANCODE_LCTRL:  ghostty.KeyControlLeft,
	C.SDL_SCANCODE_LSHIFT: ghostty.KeyShiftLeft,
	C.SDL_SCANCODE_LALT:   ghostty.KeyAltLeft,
	C.SDL_SCANCODE_LGUI:   ghostty.KeyMetaLeft,
	C.SDL_SCANCODE_RCTRL:  ghostty.KeyControlRight,
	C.SDL_SCANCODE_RSHIFT: ghostty.KeyShiftRight,
	C.SDL_SCANCODE_RALT:   ghostty.KeyAltRight,
	C.SDL_SCANCODE_RGUI:   ghostty.KeyMetaRight,
}

// modifierKey holds the keys that are modifiers: pressed alone, they do
// not hide the pointer.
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

// mods converts SDL's modifier state.
func mods(m uint16) vt.Mods {
	var r vt.Mods
	if m&C.SDL_KMOD_SHIFT != 0 {
		r |= ghostty.ModShift
	}
	if m&C.SDL_KMOD_CTRL != 0 {
		r |= ghostty.ModCtrl
	}
	if m&C.SDL_KMOD_ALT != 0 {
		r |= ghostty.ModAlt
	}
	if m&C.SDL_KMOD_GUI != 0 {
		r |= ghostty.ModSuper
	}
	if m&C.SDL_KMOD_CAPS != 0 {
		r |= ghostty.ModCapsLock
	}
	if m&C.SDL_KMOD_NUM != 0 {
		r |= ghostty.ModNumLock
	}
	if m&(C.SDL_KMOD_RSHIFT) != 0 && m&C.SDL_KMOD_LSHIFT == 0 {
		r |= ghostty.ModShiftSide
	}
	if m&(C.SDL_KMOD_RCTRL) != 0 && m&C.SDL_KMOD_LCTRL == 0 {
		r |= ghostty.ModCtrlSide
	}
	if m&(C.SDL_KMOD_RALT) != 0 && m&C.SDL_KMOD_LALT == 0 {
		r |= ghostty.ModAltSide
	}
	if m&(C.SDL_KMOD_RGUI) != 0 && m&C.SDL_KMOD_LGUI == 0 {
		r |= ghostty.ModSuperSide
	}
	return r
}

// printable reports whether an SDL keycode is a character (not a
// scancode-derived code for a key without one).
func printable(k uint32) bool {
	return k >= 0x20 && k != 0x7f && k&C.SDLK_SCANCODE_MASK == 0
}
