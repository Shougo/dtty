package xkb

import (
	"testing"

	ghostty "go.mitchellh.com/libghostty"
)

// Evdev key codes used below (linux/input-event-codes.h).
const (
	keyA          = 30
	keyC          = 46
	keyE          = 18
	keyF3         = 61
	keyLeftBrace  = 26
	keyApostrophe = 40
	keyCapsLock   = 58
	keyLeftShift  = 42
	keyRightShift = 54
	keyLeftCtrl   = 29
	keyLeftAlt    = 56
	keyLeftMeta   = 125
	keyEnter      = 28
	key1          = 2
	keyO          = 24
	keyComma      = 51
)

func keyboard(t *testing.T, n Names) *Keyboard {
	t.Helper()
	k, err := New(n, "en_US.UTF-8")
	if err != nil {
		t.Skipf("no keymap: %v", err)
	}
	t.Cleanup(k.Close)
	return k
}

func TestText(t *testing.T) {
	k := keyboard(t, Names{Layout: "us"})
	if got := k.Press(keyA); got.Text != "a" || got.Unshifted != 'a' || got.Key != ghostty.KeyA || !got.Known || !got.Repeats {
		t.Fatalf("a: %+v", got)
	}
	k.Release(keyA)

	k.Press(keyRightShift)
	got := k.Press(keyA)
	if got.Text != "A" || got.Unshifted != 'a' || got.Mods != ghostty.ModShift|ghostty.ModShiftSide {
		t.Fatalf("right Shift+a: %+v", got)
	}
	k.Release(keyA)
	if got := k.Release(keyRightShift); got.Mods != 0 {
		t.Fatalf("mods after Shift released: %v", got.Mods)
	}

	// Ctrl+c types no text: the encoder makes ^C from the key.
	k.Press(keyLeftCtrl)
	if got := k.Press(keyC); got.Text != "" || got.Unshifted != 'c' || got.Mods != ghostty.ModCtrl {
		t.Fatalf("Ctrl+c: %+v", got)
	}
	k.Release(keyC)
	k.Release(keyLeftCtrl)

	// Enter types a control character: no text.
	if got := k.Press(keyEnter); got.Text != "" || got.Key != ghostty.KeyEnter {
		t.Fatalf("Enter: %+v", got)
	}
	k.Release(keyEnter)

	// A modifier key reports its own modifier, and does not repeat.
	if got := k.Press(keyLeftShift); got.Mods != ghostty.ModShift || got.Repeats {
		t.Fatalf("Shift: %+v", got)
	}
}

func TestLayout(t *testing.T) {
	us := keyboard(t, Names{Layout: "us"})
	jp := keyboard(t, Names{Layout: "jp"})
	if got := us.Press(keyLeftBrace); got.Text != "[" {
		t.Fatalf("us: %+v", got)
	}
	// The same physical key types @ on a Japanese keyboard, and the key
	// stays the physical one.
	if got := jp.Press(keyLeftBrace); got.Text != "@" || got.Unshifted != '@' || got.Key != ghostty.KeyBracketLeft {
		t.Fatalf("jp: %+v", got)
	}
}

func TestCapsLockSurvivesReset(t *testing.T) {
	k := keyboard(t, Names{Layout: "us"})
	k.Press(keyCapsLock)
	k.Release(keyCapsLock)
	k.Press(keyLeftShift) // released on another VT
	k.Reset()
	got := k.Press(keyA)
	if got.Text != "A" || got.Mods != ghostty.ModCapsLock {
		t.Fatalf("after Reset: %+v", got)
	}
}

func TestCompose(t *testing.T) {
	// us(intl) has dead keys: ' then e is é.
	k := keyboard(t, Names{Layout: "us", Variant: "intl"})
	if k.compose == nil {
		t.Skip("no Compose table for en_US.UTF-8")
	}
	if got := k.Press(keyApostrophe); !got.Composing || got.Text != "" {
		t.Fatalf("dead key: %+v", got)
	}
	k.Release(keyApostrophe)
	if got := k.Press(keyE); got.Composing || got.Text != "é" {
		t.Fatalf("composed: %+v", got)
	}
	k.Release(keyE)
	if got := k.Press(keyE); got.Text != "e" {
		t.Fatalf("after composing: %+v", got)
	}
}

func TestSwitchVT(t *testing.T) {
	k := keyboard(t, Names{Layout: "us"})
	k.Press(keyLeftCtrl)
	k.Press(keyLeftAlt)
	got := k.Press(keyF3)
	if n := SwitchVT(got.Sym); n != 3 {
		t.Fatalf("Ctrl+Alt+F3: sym %#x, VT %d", got.Sym, n)
	}
	if name := SymName(got.Sym); name != "XF86Switch_VT_3" {
		t.Fatalf("SymName = %q", name)
	}
	if n := SwitchVT(SymInsert); n != 0 {
		t.Fatalf("Insert switches to VT %d", n)
	}
}

func TestPhysicalKeys(t *testing.T) {
	// Every key in gui's SDL table has an evdev code here: 124 keys
	// (SDL has two scancodes for Backslash).
	if len(evdev) != 124 {
		t.Fatalf("%d evdev keys", len(evdev))
	}
	seen := map[ghostty.Key]bool{}
	for _, k := range evdev {
		if seen[k] {
			t.Fatalf("key %v twice", k)
		}
		seen[k] = true
	}
}

// With Alt and Shift, and no other chord modifier, the key keeps its
// text: the encoder would lose Shift without it.
func TestAltShiftText(t *testing.T) {
	tests := []struct {
		name      string
		held      []uint32
		code      uint32
		text      string
		unshifted rune
	}{
		{"alt+shift+o", []uint32{keyLeftAlt, keyLeftShift}, keyO, "O", 'o'},
		{"shift+alt+1", []uint32{keyLeftShift, keyLeftAlt}, key1, "!", '1'},
		{"alt+shift+comma", []uint32{keyLeftAlt, keyLeftShift}, keyComma, "<", ','},
		{"alt+shift+enter", []uint32{keyLeftAlt, keyLeftShift}, keyEnter, "", 0},
		{"alt+o", []uint32{keyLeftAlt}, keyO, "", 'o'},
		{"ctrl+alt+shift+o", []uint32{keyLeftCtrl, keyLeftAlt, keyLeftShift}, keyO, "", 'o'},
		{"alt+shift+super+o", []uint32{keyLeftAlt, keyLeftShift, keyLeftMeta}, keyO, "", 'o'},
		{"super+shift+o", []uint32{keyLeftMeta, keyLeftShift}, keyO, "", 'o'},
	}
	for _, tt := range tests {
		k := keyboard(t, Names{Layout: "us"})
		for _, code := range tt.held {
			k.Press(code)
		}
		if got := k.Press(tt.code); got.Text != tt.text || got.Unshifted != tt.unshifted {
			t.Errorf("%s: %+v, want text %q", tt.name, got, tt.text)
		}
		if got := k.Repeat(tt.code); got.Text != tt.text {
			t.Errorf("%s repeated: %+v, want text %q", tt.name, got, tt.text)
		}
		if got := k.Release(tt.code); got.Text != "" {
			t.Errorf("%s released: %+v", tt.name, got)
		}
	}
}
