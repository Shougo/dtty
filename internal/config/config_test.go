package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseColor(t *testing.T) {
	for in, want := range map[string]Color{
		"#1a1b26": 0x1a1b26,
		"1A1B26":  0x1a1b26,
		"#fff":    0xffffff,
		" #000 ":  0,
	} {
		got, err := ParseColor(in)
		if err != nil || got != want {
			t.Errorf("ParseColor(%q) = %06x, %v; want %06x", in, got, err, want)
		}
	}
	for _, in := range []string{"", "#12345", "#gggggg", "red"} {
		if _, err := ParseColor(in); err == nil {
			t.Errorf("ParseColor(%q): no error", in)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	got, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("Parse(empty) = %+v; want defaults %+v", got, Default())
	}
}

func TestParseFull(t *testing.T) {
	src := `
command = ["zsh", "-l"]
term = "xterm-256color"
scrollback = 500
copy_on_select = "clipboard"
mouse_hide_while_typing = false

[font]
family = ["JetBrains Mono", "Noto Sans Mono CJK JP"]
wide_family = "Noto Sans Mono CJK JP"
size = 12.5
linespace = 2

[colors]
foreground = "#c0caf5"
background = "#1a1b26"
cursor = "#fff"
cursor_text = "#2c2c2c"
selection_foreground = "#111111"
selection_background = "#eeeeee"
palette = ["#000000", "#ff0000"]

[cursor]
style = "bar"
blink = false
`
	got, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Command:      []string{"zsh", "-l"},
		Term:         "xterm-256color",
		Scrollback:   500,
		CopyOnSelect: CopyClipboard,
		Font: Font{
			Family:     []string{"JetBrains Mono", "Noto Sans Mono CJK JP"},
			WideFamily: []string{"Noto Sans Mono CJK JP"},
			Size:       12.5,
			Linespace:  2,
		},
		Colors: Colors{
			Foreground:          OptColor{0xc0caf5, true},
			Background:          OptColor{0x1a1b26, true},
			Cursor:              OptColor{0xffffff, true},
			CursorText:          OptColor{0x2c2c2c, true},
			SelectionForeground: OptColor{0x111111, true},
			SelectionBackground: OptColor{0xeeeeee, true},
			Palette:             []Color{0x000000, 0xff0000},
		},
		Cursor: Cursor{Style: CursorBar, Blink: false},
		Link:   Default().Link,
		KMS:    Default().KMS,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse = %+v\nwant    %+v", got, want)
	}
}

func TestParsePartial(t *testing.T) {
	got, err := Parse([]byte("command = \"zsh  -i\"\n[font]\nfamily = \"Hack\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Font.Family, []string{"Hack"}) || got.Font.Size != DefaultFontSize ||
		got.Term != DefaultTerm || got.Colors.Foreground.Set ||
		!reflect.DeepEqual(got.Command, []string{"zsh", "-i"}) || got.Cursor.Style != CursorDefault ||
		got.Cursor.Blink || got.CopyOnSelect != CopyPrimary || !got.MouseHideWhileTyping {
		t.Errorf("Parse = %+v", got)
	}
}

func TestParseErrors(t *testing.T) {
	for src, want := range map[string]string{
		`termm = "x"`:                            "termm",
		"[colors]\nforground = \"#000\"":         "forground",
		"[colors]\nforeground = \"blue\"":        "colors.foreground",
		"[colors]\npalette = [\"#000\", 1]":      "",
		"[font]\nsize = 0":                       "font.size",
		"[font]\nfamily = 3":                     "font.family",
		"[font]\nfamily = [\"a\", 3]":            "font.family[1]",
		`term = ""`:                              "term",
		"scrollback = -1":                        "scrollback",
		"term = ":                                "line 1",
		`command = "  "`:                         "command",
		"command = [1]":                          "command[0]",
		"[cursor]\nstyle = \"beam\"":             "cursor.style",
		"[colors]\ncursor_text = \"x\"":          "colors.cursor_text",
		"copy_on_select = \"primary\"":           "copy_on_select",
		"copy_on_select = 1":                     "copy_on_select",
		"mouse_hide_while_typing = \"yes\"":      "line 1",
		"[colors]\nselection_background = \"x\"": "colors.selection_background",
		"[cursor]\nblink = \"yes\"":              "blink",
	} {
		_, err := Parse([]byte(src))
		if err == nil {
			t.Errorf("Parse(%q): no error", src)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) = %v; want it to mention %q", src, err, want)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	got, err := Load(filepath.Join(dir, "missing.toml"))
	if err != nil || !reflect.DeepEqual(got, Default()) {
		t.Errorf("Load(missing) = %+v, %v; want defaults", got, err)
	}
	bad := filepath.Join(dir, "bad.toml")
	os.WriteFile(bad, []byte("[colors]\nforeground = \"nope\"\n"), 0o644)
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), bad) {
		t.Errorf("Load(bad) = %v; want an error naming the file", err)
	}
}

func TestPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	if p, _ := Path(); p != "/x/cfg/dtty/config.toml" {
		t.Errorf("Path = %q", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "relative") // ignored, as the spec says
	t.Setenv("HOME", "/home/u")
	if p, _ := Path(); p != "/home/u/.config/dtty/config.toml" {
		t.Errorf("Path = %q", p)
	}
}

func TestGUIFont(t *testing.T) {
	for _, c := range []struct {
		fam  []string
		size float64
		want string
	}{
		{nil, 11, ""},
		{[]string{"monospace"}, 11, "monospace:h11"},
		{[]string{"A B", "C"}, 10.5, "A B:h10.5,C:h10.5"},
		{[]string{"Courier 10", "Noto"}, 15, "Courier 10:h15,Noto:h15"},
		{[]string{"Odd,Name:x"}, 9, `Odd\,Name\:x:h9`},
	} {
		if got := GUIFont(c.fam, c.size); got != c.want {
			t.Errorf("GUIFont(%q, %v) = %q; want %q", c.fam, c.size, got, c.want)
		}
	}
}

func TestCopyOnSelect(t *testing.T) {
	for src, want := range map[string]CopyOnSelect{
		"copy_on_select = true":        CopyPrimary,
		"copy_on_select = false":       CopyNone,
		`copy_on_select = "clipboard"`: CopyClipboard,
	} {
		got, err := Parse([]byte(src))
		if err != nil || got.CopyOnSelect != want {
			t.Errorf("Parse(%q).CopyOnSelect = %q, %v; want %q", src, got.CopyOnSelect, err, want)
		}
	}
}

func TestParseLink(t *testing.T) {
	d := Default().Link
	if !d.URL || !d.OSC8 || d.Modifiers != 0 || !reflect.DeepEqual(d.Command, []string{"xdg-open"}) {
		t.Errorf("default link = %+v", d)
	}
	cfg, err := Parse([]byte(`
[link]
url = false
osc8 = false
modifiers = "Ctrl+shift"
command = ["firefox", "--new-tab"]
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Link{Modifiers: ModCtrl | ModShift, Command: []string{"firefox", "--new-tab"}, CommandSet: true}
	if !reflect.DeepEqual(cfg.Link, want) {
		t.Errorf("link = %+v, want %+v", cfg.Link, want)
	}
	for src, msg := range map[string]string{
		"[link]\nmodifiers = \"hyper\"": "link.modifiers",
		"[link]\ncommand = \"\"":        "link.command",
		"[link]\ncommand = [1]":         "link.command[0]",
		"[link]\nopen = true":           "open",
	} {
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("Parse(%q) = %v, want an error about %s", src, err, msg)
		}
	}
}

func TestParseMods(t *testing.T) {
	for in, want := range map[string]Mods{
		"":              0,
		"none":          0,
		"ctrl":          ModCtrl,
		"control + alt": ModCtrl | ModAlt,
		"SUPER+shift":   ModSuper | ModShift,
	} {
		if got, err := ParseMods(in); err != nil || got != want {
			t.Errorf("ParseMods(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

func TestParseKMS(t *testing.T) {
	d := Default().KMS
	if !reflect.DeepEqual(d, KMS{Displays: "one", RepeatDelay: 600, RepeatRate: 25}) {
		t.Errorf("default kms = %+v", d)
	}
	cfg, err := Parse([]byte(`
[kms]
output = "HDMI-A-1"
displays = "each"
dpi = 140.5
xkb_layout = "jp"
xkb_options = "ctrl:nocaps"
repeat_delay = 250
repeat_rate = 40

[kms.display."HDMI-A-1"]
dpi = 96

[kms.display.eDP-1]

[kms.touchpad]
accel = 0.5
tap = true
dwt = true
natural_scroll = false

[kms.mouse]
accel = -0.25
accel_profile = "flat"
natural_scroll = true
left_handed = true
`))
	if err != nil {
		t.Fatal(err)
	}
	tp := cfg.KMS.Touchpad
	if tp.Accel == nil || *tp.Accel != 0.5 || tp.Tap == nil || !*tp.Tap || tp.DWT == nil || !*tp.DWT || tp.NaturalScroll == nil || *tp.NaturalScroll {
		t.Errorf("touchpad = %+v", tp)
	}
	cfg.KMS.Touchpad = Touchpad{}
	m := cfg.KMS.Mouse
	if m.Accel == nil || *m.Accel != -0.25 || m.AccelProfile != "flat" || m.NaturalScroll == nil || !*m.NaturalScroll || m.LeftHanded == nil || !*m.LeftHanded {
		t.Errorf("mouse = %+v", m)
	}
	cfg.KMS.Mouse = Mouse{}
	want := KMS{Output: "HDMI-A-1", Displays: "each", DPI: 140.5, XKBLayout: "jp", XKBOptions: "ctrl:nocaps", RepeatDelay: 250, RepeatRate: 40,
		Display: map[string]Display{"HDMI-A-1": {DPI: 96}}}
	if !reflect.DeepEqual(cfg.KMS, want) {
		t.Errorf("kms = %+v, want %+v", cfg.KMS, want)
	}
	for src, msg := range map[string]string{
		"[kms]\ndpi = -1":                         "kms.dpi",
		"[kms]\ndisplays = \"all\"":               "kms.displays",
		"[kms.display.DP-1]\ndpi = -1":            `kms.display."DP-1".dpi`,
		"[kms]\nrepeat_rate = -1":                 "kms.repeat_rate",
		"[kms]\nrepeat_delay = -5":                "kms.repeat_delay",
		"[kms.touchpad]\naccel = 2":               "kms.touchpad.accel",
		"[kms.mouse]\naccel = -1.5":               "kms.mouse.accel",
		"[kms.mouse]\naccel_profile = \"custom\"": "kms.mouse.accel_profile",
		"[kms]\nseat = \"seat1\"":                 "seat",
	} {
		if _, err := Parse([]byte(src)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("Parse(%q) = %v, want an error about %s", src, err, msg)
		}
	}
}
