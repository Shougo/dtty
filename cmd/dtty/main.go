// Command dtty is a simple terminal emulator for Linux, built on
// libghostty-vt and SDL3.
//
// Usage:
//
//	dtty [-version] [-config file] [-font spec] [-term name] [-geometry COLSxROWS] [-class app_id] [-e command [args...]]
//
// For measuring (see scripts/bench): -stats prints counts of the work
// done when dtty exits; -cpuprofile, -memprofile and -exectrace write
// pprof profiles and a runtime/trace execution trace.
//
// Settings come from $XDG_CONFIG_HOME/dtty/config.toml (see package
// config); -font and -term override the file.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/config"
	"github.com/Shougo/dtty/internal/gui"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
)

func main() {
	start := time.Now()
	configPath := flag.String("config", "", "configuration file (default $XDG_CONFIG_HOME/dtty/config.toml)")
	fontSpec := flag.String("font", "", `font list, as "Family One,Family Two:h11" (overrides [font] in the file)`)
	term := flag.String("term", "", "$TERM for the program (overrides term in the file)")
	class := flag.String("class", "", `app_id (Wayland) and WM_CLASS (X11) of the window (default "dtty")`)
	geometry := flag.String("geometry", "80x24", "initial size in cells, COLSxROWS")
	trace := flag.Bool("trace", false, "print startup steps to stderr")
	exec := flag.Bool("e", false, "run the remaining arguments as the command")
	showVersion := flag.Bool("version", false, "print the version and exit")
	stats := flag.Bool("stats", false, "print counts of the work done to stderr on exit")
	cpuProfile := flag.String("cpuprofile", "", "write a CPU profile (pprof) to this file")
	memProfile := flag.String("memprofile", "", "write a heap profile (pprof) to this file on exit")
	execTrace := flag.String("exectrace", "", "write an execution trace (go tool trace) to this file")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: dtty [options] [-e command [args...]]\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(versionLine())
		return
	}

	var cols, rows int
	if _, err := fmt.Sscanf(*geometry, "%dx%d", &cols, &rows); err != nil || cols < 1 || rows < 1 {
		fmt.Fprintf(os.Stderr, "dtty: bad -geometry %q\n", *geometry)
		os.Exit(2)
	}
	command := flag.Args()
	if !*exec && len(command) > 0 {
		flag.Usage()
		os.Exit(2)
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		// A broken file should not leave the user without a terminal:
		// say what is wrong and start with the defaults.
		fmt.Fprintln(os.Stderr, "dtty:", err)
		fmt.Fprintln(os.Stderr, "dtty: using the built-in settings")
	}
	if len(command) == 0 {
		command = cfg.Command
	}
	if len(command) == 0 {
		command = []string{loginShell()}
	}

	opt := gui.Options{Options: ui.Options{
		Cols: cols, Rows: rows,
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
		Command:                command,
		TermName:               cfg.Term,
		Scrollback:             cfg.Scrollback,
		Start:                  start,
	}}
	if *fontSpec != "" {
		opt.Font, opt.FontWide = *fontSpec, ""
	}
	if *term != "" {
		opt.TermName = *term
	}
	if *trace {
		opt.Trace = os.Stderr
	}
	if *stats {
		opt.Stats = os.Stderr
	}
	opt.AppID = *class
	stop, err := startProfiles(*cpuProfile, *execTrace)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		os.Exit(2)
	}
	err = gui.Run(opt)
	stop()
	if *memProfile != "" {
		if err := writeHeapProfile(*memProfile); err != nil {
			fmt.Fprintln(os.Stderr, "dtty:", err)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		os.Exit(1)
	}
}

// loadConfig reads the configuration file: path if given (it must
// exist), else the default path (which may be missing).
func loadConfig(path string) (config.Config, error) {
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

// loginShell returns the user's shell: $SHELL, or /bin/sh.
func loginShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}
