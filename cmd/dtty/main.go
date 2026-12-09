// Command dtty is a simple terminal emulator for Linux, built on
// libghostty-vt and SDL3.
//
// Usage:
//
//	dtty [-config file] [-font spec] [-term name] [-geometry COLSxROWS] [-e command [args...]]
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
	"github.com/Shougo/dtty/internal/vt"
)

func main() {
	start := time.Now()
	configPath := flag.String("config", "", "configuration file (default $XDG_CONFIG_HOME/dtty/config.toml)")
	fontSpec := flag.String("font", "", `font list, as "Family One,Family Two:h11" (overrides [font] in the file)`)
	term := flag.String("term", "", "$TERM for the program (overrides term in the file)")
	geometry := flag.String("geometry", "80x24", "initial size in cells, COLSxROWS")
	trace := flag.Bool("trace", false, "print startup steps to stderr")
	exec := flag.Bool("e", false, "run the remaining arguments as the command")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: dtty [options] [-e command [args...]]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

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
	if len(command) == 0 {
		command = []string{loginShell()}
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		// A broken file should not leave the user without a terminal:
		// say what is wrong and start with the defaults.
		fmt.Fprintln(os.Stderr, "dtty:", err)
		fmt.Fprintln(os.Stderr, "dtty: using the built-in settings")
	}

	opt := gui.Options{
		Cols: cols, Rows: rows,
		Font:       config.GUIFont(cfg.Font.Family, cfg.Font.Size),
		FontWide:   config.GUIFont(cfg.Font.WideFamily, cfg.Font.Size),
		Linespace:  cfg.Font.Linespace,
		Colors:     colors(cfg.Colors),
		Command:    command,
		TermName:   cfg.Term,
		Scrollback: cfg.Scrollback,
		Start:      start,
	}
	if *fontSpec != "" {
		opt.Font, opt.FontWide = *fontSpec, ""
	}
	if *term != "" {
		opt.TermName = *term
	}
	if *trace {
		opt.Trace = os.Stderr
	}
	if err := gui.Run(opt); err != nil {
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

// colors converts the [colors] table for package vt.
func colors(c config.Colors) vt.Colors {
	opt := func(o config.OptColor) *screen.Color {
		if !o.Set {
			return nil
		}
		v := screen.Color(o.Color)
		return &v
	}
	out := vt.Colors{
		Foreground: opt(c.Foreground),
		Background: opt(c.Background),
		Cursor:     opt(c.Cursor),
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
