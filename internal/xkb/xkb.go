// Package xkb turns Linux key codes into what dtty's front ends need
// (the physical key, the text it types, the modifiers held) with
// xkbcommon, for the VT front end, where no window system does it. It
// also composes characters (xkb_compose, as with dead keys and the
// Compose key) and times key repeats, which libinput does not report.
package xkb

/*
#cgo pkg-config: xkbcommon
#include <stdlib.h>
#include <xkbcommon/xkbcommon.h>
#include <xkbcommon/xkbcommon-compose.h>
#include <linux/input-event-codes.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/vt"
)

// Names are the RMLVO names of a keymap (rules, model, layout, variant
// and options, as in setxkbmap). Empty names take xkbcommon's defaults,
// which follow the XKB_DEFAULT_* environment variables.
type Names struct {
	Rules, Model, Layout, Variant, Options string
}

// Keyboard is the state of one keyboard: its keymap, the modifiers and
// locks held, and a Compose sequence in progress.
type Keyboard struct {
	ctx     *C.struct_xkb_context
	keymap  *C.struct_xkb_keymap
	state   *C.struct_xkb_state
	compose *C.struct_xkb_compose_state // nil without a Compose table

	// held are the modifier keys held, by evdev code, for the left and
	// right sides that the Kitty keyboard protocol reports.
	held map[uint32]bool
}

// Key is what a key press, repeat or release means.
type Key struct {
	// Key is the physical key, if Known.
	Key   vt.Key
	Known bool
	// Sym is the keysym the key produces, before Compose.
	Sym uint32
	// Mods are the modifiers held, the key's own change included.
	Mods vt.Mods
	// Text is what the key types, after Compose, or "": for keys that
	// type nothing, control characters and chords with Ctrl, Alt or
	// Super (which the key encoder builds from Key and Mods), except
	// those of vt.TextWithAlt.
	Text string
	// Unshifted is the character the key types in the current layout
	// without modifiers, or 0.
	Unshifted rune
	// Composing is true while a Compose sequence takes the key (or the
	// key cancelled one): the key must not reach the program.
	Composing bool
	// Repeats says whether the key repeats when held.
	Repeats bool
}

// evdevOffset is the difference between evdev and XKB key codes.
const evdevOffset = 8

// New compiles the keymap named by n and loads the Compose table for
// locale (as LC_CTYPE names it; "" for "C"). A missing Compose table is
// not an error: keys are then not composed.
func New(n Names, locale string) (*Keyboard, error) {
	ctx := C.xkb_context_new(C.XKB_CONTEXT_NO_FLAGS)
	if ctx == nil {
		return nil, errors.New("xkb: cannot create a context")
	}
	var cs []*C.char
	str := func(s string) *C.char {
		if s == "" {
			return nil
		}
		c := C.CString(s)
		cs = append(cs, c)
		return c
	}
	names := C.struct_xkb_rule_names{
		rules:   str(n.Rules),
		model:   str(n.Model),
		layout:  str(n.Layout),
		variant: str(n.Variant),
		options: str(n.Options),
	}
	keymap := C.xkb_keymap_new_from_names(ctx, &names, C.XKB_KEYMAP_COMPILE_NO_FLAGS)
	for _, c := range cs {
		C.free(unsafe.Pointer(c))
	}
	if keymap == nil {
		C.xkb_context_unref(ctx)
		return nil, errors.New("xkb: cannot compile the keymap")
	}
	k := &Keyboard{ctx: ctx, keymap: keymap, state: C.xkb_state_new(keymap), held: map[uint32]bool{}}
	if locale == "" {
		locale = "C"
	}
	cl := C.CString(locale)
	defer C.free(unsafe.Pointer(cl))
	if table := C.xkb_compose_table_new_from_locale(ctx, cl, C.XKB_COMPOSE_COMPILE_NO_FLAGS); table != nil {
		k.compose = C.xkb_compose_state_new(table, C.XKB_COMPOSE_STATE_NO_FLAGS)
		C.xkb_compose_table_unref(table)
	}
	return k, nil
}

// Close frees the keyboard.
func (k *Keyboard) Close() {
	if k.compose != nil {
		C.xkb_compose_state_unref(k.compose)
	}
	C.xkb_state_unref(k.state)
	C.xkb_keymap_unref(k.keymap)
	C.xkb_context_unref(k.ctx)
}

// Reset forgets the keys held and a Compose sequence in progress, as
// when dtty gets its VT back: the releases went elsewhere. Locks (Caps
// Lock, Num Lock) are kept.
func (k *Keyboard) Reset() {
	locked := C.xkb_state_serialize_mods(k.state, C.XKB_STATE_MODS_LOCKED)
	group := C.xkb_state_serialize_layout(k.state, C.XKB_STATE_LAYOUT_LOCKED)
	C.xkb_state_unref(k.state)
	k.state = C.xkb_state_new(k.keymap)
	C.xkb_state_update_mask(k.state, 0, 0, locked, 0, 0, group)
	if k.compose != nil {
		C.xkb_compose_state_reset(k.compose)
	}
	clear(k.held)
}

// Press updates the state for a key pressed and returns what it means.
func (k *Keyboard) Press(code uint32) Key {
	key := k.describe(code)
	if k.compose != nil && key.Sym != 0 && C.xkb_compose_state_feed(k.compose, C.xkb_keysym_t(key.Sym)) == C.XKB_COMPOSE_FEED_ACCEPTED {
		switch C.xkb_compose_state_get_status(k.compose) {
		case C.XKB_COMPOSE_COMPOSING:
			key.Composing, key.Text = true, ""
		case C.XKB_COMPOSE_COMPOSED:
			n := C.xkb_compose_state_get_utf8(k.compose, nil, 0)
			buf := make([]byte, n+1)
			C.xkb_compose_state_get_utf8(k.compose, (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)))
			key.Text = string(buf[:n])
			C.xkb_compose_state_reset(k.compose)
		case C.XKB_COMPOSE_CANCELLED:
			key.Composing, key.Text = true, ""
			C.xkb_compose_state_reset(k.compose)
		}
	}
	C.xkb_state_update_key(k.state, C.xkb_keycode_t(code+evdevOffset), C.XKB_KEY_DOWN)
	if sideKeys[code] {
		k.held[code] = true
	}
	key.Mods = k.Mods()
	return key
}

// Repeat returns what a repeat of a held key means, with the modifiers
// held now. Compose takes no repeats.
func (k *Keyboard) Repeat(code uint32) Key {
	key := k.describe(code)
	key.Mods = k.Mods()
	return key
}

// Release updates the state for a key released and returns what it
// means.
func (k *Keyboard) Release(code uint32) Key {
	key := k.describe(code)
	key.Text = ""
	C.xkb_state_update_key(k.state, C.xkb_keycode_t(code+evdevOffset), C.XKB_KEY_UP)
	delete(k.held, code)
	key.Mods = k.Mods()
	return key
}

// describe returns what the key means in the current state, before the
// state changes for it: the text a key types depends on the modifiers
// held before it.
func (k *Keyboard) describe(code uint32) Key {
	kc := C.xkb_keycode_t(code + evdevOffset)
	key := Key{Repeats: C.xkb_keymap_key_repeats(k.keymap, kc) != 0}
	key.Key, key.Known = evdev[code]
	key.Sym = uint32(C.xkb_state_key_get_one_sym(k.state, kc))

	var syms *C.xkb_keysym_t
	layout := C.xkb_state_key_get_layout(k.state, kc)
	if C.xkb_keymap_key_get_syms_by_level(k.keymap, kc, layout, 0, &syms) == 1 {
		if r := rune(C.xkb_keysym_to_utf32(*syms)); printable(r) {
			key.Unshifted = r
		}
	}

	m := k.Mods()
	if m&(ghostty.ModCtrl|ghostty.ModAlt|ghostty.ModSuper) != 0 && !vt.TextWithAlt(m) {
		return key
	}
	var buf [64]C.char
	n := C.xkb_state_key_get_utf8(k.state, kc, &buf[0], C.size_t(len(buf)))
	if n > 0 && int(n) < len(buf) {
		text := C.GoStringN(&buf[0], n)
		for _, r := range text {
			if !printable(r) {
				return key
			}
		}
		key.Text = text
	}
	return key
}

// printable reports whether r is a character to type, not a control
// character.
func printable(r rune) bool { return r >= 0x20 && r != 0x7f && (r < 0x80 || r >= 0xa0) }

// sideKeys are the modifier keys whose side the Kitty keyboard protocol
// reports.
var sideKeys = map[uint32]bool{
	C.KEY_LEFTSHIFT: true, C.KEY_RIGHTSHIFT: true,
	C.KEY_LEFTCTRL: true, C.KEY_RIGHTCTRL: true,
	C.KEY_LEFTALT: true, C.KEY_RIGHTALT: true,
	C.KEY_LEFTMETA: true, C.KEY_RIGHTMETA: true,
}

// modNames are the XKB modifier names for dtty's modifiers. Mod1 is Alt
// and Mod4 Super in the usual keymaps; Mod2 is Num Lock.
var modNames = []struct {
	name        *C.char
	mod         vt.Mods
	left, right uint32
	side        vt.Mods
}{
	{C.CString(C.XKB_MOD_NAME_SHIFT), ghostty.ModShift, C.KEY_LEFTSHIFT, C.KEY_RIGHTSHIFT, ghostty.ModShiftSide},
	{C.CString(C.XKB_MOD_NAME_CTRL), ghostty.ModCtrl, C.KEY_LEFTCTRL, C.KEY_RIGHTCTRL, ghostty.ModCtrlSide},
	{C.CString(C.XKB_MOD_NAME_ALT), ghostty.ModAlt, C.KEY_LEFTALT, C.KEY_RIGHTALT, ghostty.ModAltSide},
	{C.CString(C.XKB_MOD_NAME_LOGO), ghostty.ModSuper, C.KEY_LEFTMETA, C.KEY_RIGHTMETA, ghostty.ModSuperSide},
	{C.CString(C.XKB_MOD_NAME_CAPS), ghostty.ModCapsLock, 0, 0, 0},
	{C.CString(C.XKB_MOD_NAME_NUM), ghostty.ModNumLock, 0, 0, 0},
}

// Mods returns the modifiers held now, with the right side marked when
// only a right-hand key holds a modifier, as gui does.
func (k *Keyboard) Mods() vt.Mods {
	var m vt.Mods
	for _, n := range modNames {
		if C.xkb_state_mod_name_is_active(k.state, n.name, C.XKB_STATE_MODS_EFFECTIVE) <= 0 {
			continue
		}
		m |= n.mod
		if n.side != 0 && k.held[n.right] && !k.held[n.left] {
			m |= n.side
		}
	}
	return m
}

// Keysyms used by the VT front end.
const (
	SymInsert   = C.XKB_KEY_Insert
	SymPageUp   = C.XKB_KEY_Prior
	SymPageDown = C.XKB_KEY_Next
	SymLeft     = C.XKB_KEY_Left
	SymRight    = C.XKB_KEY_Right
	SymUp       = C.XKB_KEY_Up
	SymDown     = C.XKB_KEY_Down
)

// SymName returns the name of a keysym, as "XF86Switch_VT_2", for
// traces.
func SymName(sym uint32) string {
	var buf [64]C.char
	n := C.xkb_keysym_get_name(C.xkb_keysym_t(sym), &buf[0], C.size_t(len(buf)))
	if n < 0 {
		return fmt.Sprintf("%#x", sym)
	}
	return C.GoString(&buf[0])
}

// SwitchVT returns the VT that a keysym switches to (XF86Switch_VT_1 to
// XF86Switch_VT_12, which the default keymap puts on Ctrl+Alt+F1..F12),
// or 0.
func SwitchVT(sym uint32) int {
	if sym >= C.XKB_KEY_XF86Switch_VT_1 && sym <= C.XKB_KEY_XF86Switch_VT_12 {
		return int(sym-C.XKB_KEY_XF86Switch_VT_1) + 1
	}
	return 0
}
