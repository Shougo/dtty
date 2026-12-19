// Package config reads dtty's configuration file,
// $XDG_CONFIG_HOME/dtty/config.toml (~/.config/dtty/config.toml when
// XDG_CONFIG_HOME is not set).
//
// A missing file is not an error: every setting has a built-in default.
// Unknown keys are errors, so that a misspelled key is reported instead
// of being silently ignored.
//
// Example:
//
//	command = "zsh"
//	term = "xterm-ghostty"
//	scrollback = 10000
//	copy_on_select = true
//	mouse_hide_while_typing = true
//
//	[font]
//	family = ["JetBrains Mono", "Noto Sans Mono CJK JP"]
//	size = 11.5
//
//	[colors]
//	foreground = "#c0caf5"
//	background = "#1a1b26"
//	cursor = "#c0caf5"
//	cursor_text = "#1a1b26"
//	selection_foreground = "#c0caf5"
//	selection_background = "#33467c"
//	palette = ["#15161e", "#f7768e", "#9ece6a", "#e0af68",
//	           "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6"]
//
//	[cursor]
//	style = "block"
//	blink = false
//
//	[link]
//	url = true
//	osc8 = true
//	modifiers = ""
//	command = "xdg-open"
//
// The package has no dependency on libghostty or SDL.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Color is a 24-bit RGB value, 0xRRGGBB.
type Color uint32

// RGB returns the components of c.
func (c Color) RGB() (r, g, b uint8) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c)
}

// ParseColor parses "#rrggbb" or "#rgb" (the "#" may be left out).
func ParseColor(s string) (Color, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return 0, fmt.Errorf("bad color %q: want #rrggbb or #rgb", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("bad color %q: want #rrggbb or #rgb", s)
	}
	return Color(v), nil
}

// OptColor is a color that may be unset.
type OptColor struct {
	Color Color
	Set   bool
}

// Font is the [font] table.
type Font struct {
	// Family lists the font families, first match first. Characters
	// missing from all of them come from fontconfig's fallback.
	Family []string
	// WideFamily lists families used for double-width characters
	// before Family (as 'guifontwide' in ng). Empty: use Family.
	WideFamily []string
	// Size is the size in points.
	Size float64
	// Linespace is extra pixels between rows.
	Linespace int
}

// Colors is the [colors] table. An unset color keeps libghostty's
// default.
type Colors struct {
	Foreground OptColor
	Background OptColor
	// Cursor is the cursor color; unset draws the cursor in the text
	// color of the cell under it.
	Cursor OptColor
	// CursorText is the color of the text under a block cursor; unset
	// uses the background color of the cell.
	CursorText OptColor
	// SelectionForeground and SelectionBackground are the colors of
	// selected text; unset swaps the text and background colors.
	SelectionForeground OptColor
	SelectionBackground OptColor
	// Palette replaces palette entries from index 0: 16 entries give the
	// ANSI colors, up to 256 are accepted.
	Palette []Color
}

// CursorStyle is the cursor shape the terminal starts with, and returns
// to when a program resets it (DECSCUSR 0).
type CursorStyle string

// The cursor styles; "" keeps libghostty's default (block).
const (
	CursorDefault     CursorStyle = ""
	CursorBlock       CursorStyle = "block"
	CursorBar         CursorStyle = "bar"
	CursorUnderline   CursorStyle = "underline"
	CursorBlockHollow CursorStyle = "block_hollow"
)

// Cursor is the [cursor] table.
type Cursor struct {
	Style CursorStyle
	// Blink is whether the cursor may blink. True: it blinks unless a
	// program asks for a steady one (DECSCUSR). False (the default): it
	// never blinks, even when a program asks.
	Blink bool
}

// Mods are modifier keys.
type Mods uint8

const (
	ModCtrl Mods = 1 << iota
	ModShift
	ModAlt
	ModSuper
)

// Link is the [link] table: links under the mouse pointer are
// underlined and open on a click, as with Alacritty's default URL hint.
type Link struct {
	// URL finds URLs in the text (Alacritty's default hint regex).
	URL bool
	// OSC8 finds hyperlinks made with OSC 8.
	OSC8 bool
	// Modifiers must be held for a link to be underlined and opened.
	// None by default, as in Alacritty; Ghostty asks for Ctrl. While
	// the program takes mouse events, Shift is needed as well.
	Modifiers Mods
	// Command opens a link; the link is its last argument.
	Command []string
	// CommandSet is true when the file sets Command. dtty-kms opens
	// links only then: xdg-open, the default, needs a desktop.
	CommandSet bool
}

// KMS is the [kms] table: settings of dtty-kms, the VT front end, that
// the window does not need.
type KMS struct {
	// Output is the connector to use, as HDMI-A-1; "" for the first
	// connected one. With Displays "each", the display that has the
	// keyboard focus at start.
	Output string
	// Displays is "one": a terminal on one display; or "each": a
	// terminal of its own on each display.
	Displays string
	// DPI overrides the display's pixel density, computed from its
	// physical size; 0 to compute it.
	DPI float64
	// Display holds the [kms.display."NAME"] tables: settings of one
	// display, by connector name. A table for a connector that is not
	// connected is not an error.
	Display map[string]Display
	// XKB names the keyboard layout (as setxkbmap does); empty names
	// take xkbcommon's defaults (XKB_DEFAULT_LAYOUT and so on).
	XKBRules, XKBModel, XKBLayout, XKBVariant, XKBOptions string
	// RepeatDelay is the time in milliseconds before a held key repeats;
	// RepeatRate the repeats per second (0: keys do not repeat).
	RepeatDelay int
	RepeatRate  int
	// Touchpad is the [kms.touchpad] table.
	Touchpad Touchpad
	// Mouse is the [kms.mouse] table.
	Mouse Mouse
}

// Display is a [kms.display."NAME"] table.
type Display struct {
	// DPI overrides the pixel density of this display, before
	// [kms] dpi; 0 leaves it to [kms] dpi.
	DPI float64
}

// Touchpad configures touchpads under dtty-kms (under a display
// server, the compositor does). A nil field keeps libinput's default.
type Touchpad struct {
	// Accel is the pointer speed, from -1 to 1.
	Accel *float64
	// Tap makes a tap a click; DWT disables the touchpad while typing;
	// NaturalScroll scrolls the content with the fingers.
	Tap, DWT, NaturalScroll *bool
}

// Mouse configures the pointer devices other than touchpads (mice,
// trackballs, pointing sticks) under dtty-kms. A nil or empty field
// keeps libinput's default.
type Mouse struct {
	// Accel is the pointer speed, from -1 to 1.
	Accel *float64
	// AccelProfile is "flat" or "adaptive".
	AccelProfile string
	// NaturalScroll turns the wheel the other way; LeftHanded swaps
	// the left and right buttons.
	NaturalScroll, LeftHanded *bool
}

// CopyOnSelect is where a selection made with the mouse is copied.
type CopyOnSelect string

const (
	// CopyNone copies only with Ctrl+Shift+C.
	CopyNone CopyOnSelect = "false"
	// CopyPrimary copies to the primary selection (pasted with the
	// middle button), as X11 terminals and Ghostty do by default.
	CopyPrimary CopyOnSelect = "true"
	// CopyClipboard copies to the primary selection and the clipboard.
	CopyClipboard CopyOnSelect = "clipboard"
)

// Config is the whole configuration.
type Config struct {
	// Command is the program to run, with its arguments; empty runs
	// $SHELL. The -e option overrides it.
	Command []string
	// Term is $TERM for the program.
	Term string
	// Scrollback is the maximum number of scrollback lines.
	Scrollback uint
	// CopyOnSelect is where a mouse selection is copied.
	CopyOnSelect CopyOnSelect
	// MouseHideWhileTyping hides the mouse pointer when a key is typed
	// in the window, until the mouse is used again (Ghostty's
	// mouse-hide-while-typing).
	MouseHideWhileTyping bool
	Font                 Font
	Colors               Colors
	Cursor               Cursor
	Link                 Link
	KMS                  KMS
}

// Default sizes and names, used when the file does not set them.
const (
	DefaultTerm       = "xterm-ghostty"
	DefaultScrollback = 10000
	DefaultFontSize   = 11.0
)

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Term:         DefaultTerm,
		Scrollback:   DefaultScrollback,
		CopyOnSelect: CopyPrimary,
		// Unlike Ghostty, whose default is false.
		MouseHideWhileTyping: true,
		Font: Font{
			Family: []string{"monospace"},
			Size:   DefaultFontSize,
		},
		// Unlike Ghostty, whose cursor blinks by default.
		Cursor: Cursor{Blink: false},
		Link: Link{
			URL:     true,
			OSC8:    true,
			Command: []string{"xdg-open"},
		},
		// xkb's defaults, as X and most Wayland compositors use.
		KMS: KMS{Displays: "one", RepeatDelay: 600, RepeatRate: 25},
	}
}

// Path returns the configuration file path:
// $XDG_CONFIG_HOME/dtty/config.toml, or ~/.config/dtty/config.toml.
func Path() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "dtty", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "dtty", "config.toml"), nil
}

// Load reads the file at path. A missing file gives Default(); a file
// that cannot be parsed is an error that names the file.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	cfg, err := Parse(data)
	if err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// file mirrors the TOML layout. Font families accept a string or a list
// of strings, so they are decoded as any.
type file struct {
	Command      any     `toml:"command"`
	Term         *string `toml:"term"`
	Scrollback   *int64  `toml:"scrollback"`
	CopyOnSelect any     `toml:"copy_on_select"`
	MouseHide    *bool   `toml:"mouse_hide_while_typing"`
	Font         struct {
		Family     any      `toml:"family"`
		WideFamily any      `toml:"wide_family"`
		Size       *float64 `toml:"size"`
		Linespace  *int     `toml:"linespace"`
	} `toml:"font"`
	Colors struct {
		Foreground *string  `toml:"foreground"`
		Background *string  `toml:"background"`
		Cursor     *string  `toml:"cursor"`
		CursorText *string  `toml:"cursor_text"`
		SelFG      *string  `toml:"selection_foreground"`
		SelBG      *string  `toml:"selection_background"`
		Palette    []string `toml:"palette"`
	} `toml:"colors"`
	Cursor struct {
		Style *string `toml:"style"`
		Blink *bool   `toml:"blink"`
	} `toml:"cursor"`
	Link struct {
		URL       *bool   `toml:"url"`
		OSC8      *bool   `toml:"osc8"`
		Modifiers *string `toml:"modifiers"`
		Command   any     `toml:"command"`
	} `toml:"link"`
	KMS struct {
		Output      *string  `toml:"output"`
		Displays    *string  `toml:"displays"`
		DPI         *float64 `toml:"dpi"`
		XKBRules    *string  `toml:"xkb_rules"`
		XKBModel    *string  `toml:"xkb_model"`
		XKBLayout   *string  `toml:"xkb_layout"`
		XKBVariant  *string  `toml:"xkb_variant"`
		XKBOptions  *string  `toml:"xkb_options"`
		RepeatDelay *int     `toml:"repeat_delay"`
		RepeatRate  *int     `toml:"repeat_rate"`
		Display     map[string]struct {
			DPI *float64 `toml:"dpi"`
		} `toml:"display"`
		Touchpad struct {
			Accel         *float64 `toml:"accel"`
			Tap           *bool    `toml:"tap"`
			DWT           *bool    `toml:"dwt"`
			NaturalScroll *bool    `toml:"natural_scroll"`
		} `toml:"touchpad"`
		Mouse struct {
			Accel         *float64 `toml:"accel"`
			AccelProfile  *string  `toml:"accel_profile"`
			NaturalScroll *bool    `toml:"natural_scroll"`
			LeftHanded    *bool    `toml:"left_handed"`
		} `toml:"mouse"`
	} `toml:"kms"`
}

// Parse parses the contents of a configuration file. Settings it does
// not contain keep their defaults.
func Parse(data []byte) (Config, error) {
	cfg := Default()
	var f file
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		var se *toml.StrictMissingError
		if errors.As(err, &se) {
			return cfg, errors.New(strings.TrimSpace(se.String()))
		}
		var de *toml.DecodeError
		if errors.As(err, &de) {
			row, col := de.Position()
			return cfg, fmt.Errorf("line %d, column %d: %s", row, col, de.Error())
		}
		return cfg, err
	}

	if f.Command != nil {
		cmd, err := command(f.Command)
		if err != nil {
			return cfg, err
		}
		cfg.Command = cmd
	}
	if f.Term != nil {
		if *f.Term == "" {
			return cfg, errors.New("term: must not be empty")
		}
		cfg.Term = *f.Term
	}
	if f.Scrollback != nil {
		if *f.Scrollback < 0 {
			return cfg, errors.New("scrollback: must not be negative")
		}
		cfg.Scrollback = uint(*f.Scrollback)
	}
	if f.CopyOnSelect != nil {
		switch v := f.CopyOnSelect.(type) {
		case bool:
			cfg.CopyOnSelect = CopyNone
			if v {
				cfg.CopyOnSelect = CopyPrimary
			}
		case string:
			if v != string(CopyClipboard) {
				return cfg, fmt.Errorf("copy_on_select: %q, want true, false or \"clipboard\"", v)
			}
			cfg.CopyOnSelect = CopyClipboard
		default:
			return cfg, errors.New(`copy_on_select: want true, false or "clipboard"`)
		}
	}
	if f.MouseHide != nil {
		cfg.MouseHideWhileTyping = *f.MouseHide
	}

	if f.Font.Family != nil {
		fam, err := families("font.family", f.Font.Family)
		if err != nil {
			return cfg, err
		}
		if len(fam) > 0 {
			cfg.Font.Family = fam
		}
	}
	if f.Font.WideFamily != nil {
		fam, err := families("font.wide_family", f.Font.WideFamily)
		if err != nil {
			return cfg, err
		}
		cfg.Font.WideFamily = fam
	}
	if f.Font.Size != nil {
		if *f.Font.Size <= 0 {
			return cfg, errors.New("font.size: must be positive")
		}
		cfg.Font.Size = *f.Font.Size
	}
	if f.Font.Linespace != nil {
		cfg.Font.Linespace = *f.Font.Linespace
	}

	for _, c := range []struct {
		name string
		in   *string
		out  *OptColor
	}{
		{"colors.foreground", f.Colors.Foreground, &cfg.Colors.Foreground},
		{"colors.background", f.Colors.Background, &cfg.Colors.Background},
		{"colors.cursor", f.Colors.Cursor, &cfg.Colors.Cursor},
		{"colors.cursor_text", f.Colors.CursorText, &cfg.Colors.CursorText},
		{"colors.selection_foreground", f.Colors.SelFG, &cfg.Colors.SelectionForeground},
		{"colors.selection_background", f.Colors.SelBG, &cfg.Colors.SelectionBackground},
	} {
		if c.in == nil {
			continue
		}
		v, err := ParseColor(*c.in)
		if err != nil {
			return cfg, fmt.Errorf("%s: %w", c.name, err)
		}
		*c.out = OptColor{Color: v, Set: true}
	}
	if len(f.Colors.Palette) > 256 {
		return cfg, fmt.Errorf("colors.palette: %d entries, at most 256", len(f.Colors.Palette))
	}
	for i, s := range f.Colors.Palette {
		v, err := ParseColor(s)
		if err != nil {
			return cfg, fmt.Errorf("colors.palette[%d]: %w", i, err)
		}
		cfg.Colors.Palette = append(cfg.Colors.Palette, v)
	}
	if f.Cursor.Style != nil {
		switch st := CursorStyle(*f.Cursor.Style); st {
		case CursorBlock, CursorBar, CursorUnderline, CursorBlockHollow:
			cfg.Cursor.Style = st
		default:
			return cfg, fmt.Errorf("cursor.style: %q, want block, bar, underline or block_hollow", *f.Cursor.Style)
		}
	}
	if f.Cursor.Blink != nil {
		cfg.Cursor.Blink = *f.Cursor.Blink
	}
	if f.Link.URL != nil {
		cfg.Link.URL = *f.Link.URL
	}
	if f.Link.OSC8 != nil {
		cfg.Link.OSC8 = *f.Link.OSC8
	}
	if f.Link.Modifiers != nil {
		m, err := ParseMods(*f.Link.Modifiers)
		if err != nil {
			return cfg, fmt.Errorf("link.modifiers: %w", err)
		}
		cfg.Link.Modifiers = m
	}
	if f.Link.Command != nil {
		cmd, err := command(f.Link.Command)
		if err != nil {
			return cfg, fmt.Errorf("link.%w", err)
		}
		cfg.Link.Command, cfg.Link.CommandSet = cmd, true
	}
	return cfg, parseKMS(&cfg.KMS, &f)
}

// parseKMS reads the [kms] table.
func parseKMS(k *KMS, f *file) error {
	for _, s := range []struct {
		in  *string
		out *string
	}{
		{f.KMS.Output, &k.Output},
		{f.KMS.XKBRules, &k.XKBRules},
		{f.KMS.XKBModel, &k.XKBModel},
		{f.KMS.XKBLayout, &k.XKBLayout},
		{f.KMS.XKBVariant, &k.XKBVariant},
		{f.KMS.XKBOptions, &k.XKBOptions},
	} {
		if s.in != nil {
			*s.out = *s.in
		}
	}
	if f.KMS.Displays != nil {
		switch *f.KMS.Displays {
		case "one", "each":
			k.Displays = *f.KMS.Displays
		default:
			return errors.New(`kms.displays: must be "one" or "each"`)
		}
	}
	if f.KMS.DPI != nil {
		if *f.KMS.DPI < 0 {
			return errors.New("kms.dpi: must not be negative")
		}
		k.DPI = *f.KMS.DPI
	}
	for name, d := range f.KMS.Display {
		if d.DPI == nil {
			continue
		}
		if *d.DPI < 0 {
			return fmt.Errorf("kms.display.%q.dpi: must not be negative", name)
		}
		if k.Display == nil {
			k.Display = map[string]Display{}
		}
		k.Display[name] = Display{DPI: *d.DPI}
	}
	if f.KMS.RepeatDelay != nil {
		if *f.KMS.RepeatDelay < 0 {
			return errors.New("kms.repeat_delay: must not be negative")
		}
		k.RepeatDelay = *f.KMS.RepeatDelay
	}
	if f.KMS.RepeatRate != nil {
		if *f.KMS.RepeatRate < 0 {
			return errors.New("kms.repeat_rate: must not be negative")
		}
		k.RepeatRate = *f.KMS.RepeatRate
	}
	t := f.KMS.Touchpad
	if t.Accel != nil && (*t.Accel < -1 || *t.Accel > 1) {
		return errors.New("kms.touchpad.accel: must be from -1 to 1")
	}
	k.Touchpad = Touchpad{Accel: t.Accel, Tap: t.Tap, DWT: t.DWT, NaturalScroll: t.NaturalScroll}
	m := f.KMS.Mouse
	if m.Accel != nil && (*m.Accel < -1 || *m.Accel > 1) {
		return errors.New("kms.mouse.accel: must be from -1 to 1")
	}
	k.Mouse = Mouse{Accel: m.Accel, NaturalScroll: m.NaturalScroll, LeftHanded: m.LeftHanded}
	if m.AccelProfile != nil {
		switch *m.AccelProfile {
		case "flat", "adaptive":
			k.Mouse.AccelProfile = *m.AccelProfile
		default:
			return errors.New(`kms.mouse.accel_profile: must be "flat" or "adaptive"`)
		}
	}
	return nil
}

// ParseMods parses modifier names joined by "+": "ctrl", "shift", "alt",
// "super" (case ignored). "" and "none" are no modifiers.
func ParseMods(s string) (Mods, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "none" {
		return 0, nil
	}
	var m Mods
	for _, name := range strings.Split(s, "+") {
		switch strings.TrimSpace(name) {
		case "ctrl", "control":
			m |= ModCtrl
		case "shift":
			m |= ModShift
		case "alt":
			m |= ModAlt
		case "super":
			m |= ModSuper
		default:
			return 0, fmt.Errorf("%q: want ctrl, shift, alt or super, joined by +", name)
		}
	}
	return m, nil
}

// command accepts "prog arg ..." (split at spaces, no quoting) or
// ["prog", "arg", ...].
func command(v any) ([]string, error) {
	var out []string
	switch v := v.(type) {
	case string:
		out = strings.Fields(v)
	case []any:
		for i, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("command[%d]: want a string", i)
			}
			out = append(out, s)
		}
	default:
		return nil, errors.New("command: want a string or a list of strings")
	}
	if len(out) == 0 || out[0] == "" {
		return nil, errors.New("command: must not be empty")
	}
	return out, nil
}

// families accepts "Name" or ["Name", ...].
func families(key string, v any) ([]string, error) {
	var out []string
	switch v := v.(type) {
	case string:
		out = []string{v}
	case []any:
		for i, e := range v {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("%s[%d]: want a string", key, i)
			}
			out = append(out, s)
		}
	default:
		return nil, fmt.Errorf("%s: want a string or a list of strings", key)
	}
	var kept []string
	for _, s := range out {
		if s = strings.TrimSpace(s); s != "" {
			kept = append(kept, s)
		}
	}
	return kept, nil
}

// GUIFont returns families and size in the 'guifont' form that package
// font parses: "Family One:h11,Family Two:h11". Commas and colons in names
// are escaped. It returns "" for no families.
func GUIFont(families []string, size float64) string {
	if len(families) == 0 {
		return ""
	}
	// Every entry gets the :h option: without one, package font reads a
	// trailing number as GVim's size ("Courier 10" would lose its "10").
	esc := strings.NewReplacer(",", `\,`, ":", `\:`)
	h := ":h" + strconv.FormatFloat(size, 'f', -1, 64)
	parts := make([]string, len(families))
	for i, f := range families {
		parts[i] = esc.Replace(f) + h
	}
	return strings.Join(parts, ",")
}
