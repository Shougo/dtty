// Package cli is what dtty and dtty-kms share on their command line: the
// configuration file, turned into the UI's options, the shell to run and
// the version to report.
package cli

import (
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Shougo/dtty/internal/config"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
)

// UIOptions turns the configuration into the UI's options, for a
// process that started at start. The caller sets the size and the
// command.
func UIOptions(cfg config.Config, start time.Time) ui.Options {
	return ui.Options{
		Font:        config.GUIFont(cfg.Font.Family, cfg.Font.Size),
		FontWide:    config.GUIFont(cfg.Font.WideFamily, cfg.Font.Size),
		Linespace:   cfg.Font.Linespace,
		Colors:      colors(cfg.Colors),
		CursorText:  optColor(cfg.Colors.CursorText),
		CursorStyle: cursorStyle(cfg.Cursor.Style),
		CursorBlink: cfg.Cursor.Blink,
		Selection: vt.SelectionColors{
			Foreground: optColor(cfg.Colors.SelectionForeground),
			Background: optColor(cfg.Colors.SelectionBackground),
		},
		CopyOnSelect:           copyOnSelect(cfg.CopyOnSelect),
		HidePointerWhileTyping: cfg.MouseHideWhileTyping,
		Link:                   linkOptions(cfg.Link),
		Command:                cfg.Command,
		TermName:               cfg.Term,
		Scrollback:             cfg.Scrollback,
		Start:                  start,
	}
}

// LoadConfig reads the configuration file: path if given (it must
// exist), else the default path (which may be missing).
func LoadConfig(path string) (config.Config, error) {
	if path != "" {
		if _, err := os.Stat(path); err != nil {
			return config.Default(), err
		}
		return config.Load(path)
	}
	path, err := config.Path()
	if err != nil {
		return config.Default(), err
	}
	return config.Load(path)
}

// optColor converts a color that may be unset.
func optColor(o config.OptColor) *screen.Color {
	if !o.Set {
		return nil
	}
	v := screen.Color(o.Color)
	return &v
}

// cursorStyle converts cursor.style; nil keeps the default.
func cursorStyle(s config.CursorStyle) *screen.CursorShape {
	var shape screen.CursorShape
	switch s {
	case config.CursorBlock:
		shape = screen.CursorBlock
	case config.CursorBar:
		shape = screen.CursorBar
	case config.CursorUnderline:
		shape = screen.CursorUnderline
	case config.CursorBlockHollow:
		shape = screen.CursorBlockHollow
	default:
		return nil
	}
	return &shape
}

// copyOnSelect converts copy_on_select.
func copyOnSelect(c config.CopyOnSelect) ui.CopyOnSelect {
	switch c {
	case config.CopyNone:
		return ui.CopyNone
	case config.CopyClipboard:
		return ui.CopyClipboard
	}
	return ui.CopyPrimary
}

// linkOptions converts the [link] table.
func linkOptions(l config.Link) ui.LinkOptions {
	var m vt.Mods
	for _, p := range []struct {
		c config.Mods
		v vt.Mods
	}{
		{config.ModCtrl, vt.ModCtrl},
		{config.ModShift, vt.ModShift},
		{config.ModAlt, vt.ModAlt},
		{config.ModSuper, vt.ModSuper},
	} {
		if l.Modifiers&p.c != 0 {
			m |= p.v
		}
	}
	return ui.LinkOptions{URL: l.URL, OSC8: l.OSC8, Mods: m, Command: l.Command}
}

// colors converts the [colors] table for package vt.
func colors(c config.Colors) vt.Colors {
	out := vt.Colors{
		Foreground: optColor(c.Foreground),
		Background: optColor(c.Background),
		Cursor:     optColor(c.Cursor),
	}
	for _, p := range c.Palette {
		out.Palette = append(out.Palette, screen.Color(p))
	}
	return out
}

// LoginShell returns the user's shell: $SHELL, or /bin/sh.
func LoginShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}

// Version may be set by packagers with -ldflags
// "-X github.com/Shougo/dtty/internal/cli.Version=..."; otherwise it
// comes from Go's build information.
var Version = "dev"

// versionString picks the version to report, as ng does: the one given
// at link time, then the module version ("go install ...@v1.2.3"), then
// the VCS revision of a source checkout.
func versionString(override string, bi *debug.BuildInfo) string {
	if override != "" && override != "dev" {
		return override
	}
	if bi == nil {
		return "devel"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev string
	dirty := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "devel"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	v := "devel-" + rev
	if dirty {
		v += "-dirty"
	}
	return v
}

// VersionLine is what -version prints for the program name, for
// example "dtty v0.1.0 (go1.26.0, libghostty-vt 1.1.0)".
func VersionLine(name string) string {
	bi, _ := debug.ReadBuildInfo()
	extra := []string{}
	if bi != nil {
		extra = append(extra, strings.TrimSpace(bi.GoVersion))
	}
	extra = append(extra, "libghostty-vt "+vt.LibraryVersion())
	return name + " " + versionString(Version, bi) + " (" + strings.Join(extra, ", ") + ")"
}
