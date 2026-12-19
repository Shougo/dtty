// Command dtty-kms is dtty on the Linux VT: it draws with KMS and reads
// the keyboard and mouse with libinput, without a display server. Run it
// after logging in on a VT (Ctrl+Alt+F3); logind or seatd lends it the
// display and input devices.
//
// Usage:
//
//	dtty-kms [-version] [-config file] [-font spec] [-term name] [-output connector] [-dpi n] [-session name] [-e command [args...]]
//	dtty-kms -sessions
//
// With -session, the program runs in a session daemon that dtty in a
// window can attach to as well (docs/vt-design.md, stage 2).
//
// It reads the same config.toml as dtty; the [kms] table holds what only
// the VT needs.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/cli"
	"github.com/Shougo/dtty/internal/input"
	"github.com/Shougo/dtty/internal/kms"
	"github.com/Shougo/dtty/internal/xkb"
)

func main() {
	start := time.Now()
	configPath := flag.String("config", "", "configuration file (default $XDG_CONFIG_HOME/dtty/config.toml)")
	fontSpec := flag.String("font", "", `font list, as "Family One,Family Two:h11" (overrides [font] in the file)`)
	term := flag.String("term", "", "$TERM for the program (overrides term in the file)")
	output := flag.String("output", "", "connector to use, as HDMI-A-1 (overrides kms.output in the file)")
	dpi := flag.Float64("dpi", 0, "pixel density of every display (overrides kms.dpi and kms.display in the file)")
	trace := flag.Bool("trace", false, "print startup steps to stderr")
	exec := flag.Bool("e", false, "run the remaining arguments as the command")
	showVersion := flag.Bool("version", false, "print the version and exit")
	session := flag.String("session", "", "show session `NAME`, starting it if needed; the program outlives the console")
	daemonName := flag.String("daemon", "", "run the program of session `NAME` for its clients (started by -session)")
	sessions := flag.Bool("sessions", false, "list the running sessions and exit")
	stats := flag.Bool("stats", false, "print counts of the work done to stderr on exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: dtty-kms [options] [-e command [args...]]\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(cli.VersionLine("dtty-kms"))
		return
	}
	command := flag.Args()
	if !*exec && len(command) > 0 {
		flag.Usage()
		os.Exit(2)
	}

	cfg, err := cli.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		fmt.Fprintln(os.Stderr, "dtty-kms: using the built-in settings")
	}
	if *sessions {
		if err := cli.ListSessions(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
			os.Exit(1)
		}
		return
	}
	sessionFlags := cli.SessionFlags{Config: *configPath, Term: *term, Command: command}
	if len(command) == 0 {
		command = cfg.Command
	}
	if len(command) == 0 {
		command = []string{cli.LoginShell()}
	}

	opt := kms.Options{
		Options:  cli.UIOptions(cfg, start),
		Output:   cfg.KMS.Output,
		Displays: cfg.KMS.Displays,
		DPI:      cfg.KMS.DPI,
		Keymap: xkb.Names{
			Rules: cfg.KMS.XKBRules, Model: cfg.KMS.XKBModel,
			Layout: cfg.KMS.XKBLayout, Variant: cfg.KMS.XKBVariant,
			Options: cfg.KMS.XKBOptions,
		},
		RepeatDelay: time.Duration(cfg.KMS.RepeatDelay) * time.Millisecond,
		Touchpad: input.Touchpad{
			Accel: cfg.KMS.Touchpad.Accel, Tap: cfg.KMS.Touchpad.Tap,
			DWT: cfg.KMS.Touchpad.DWT, NaturalScroll: cfg.KMS.Touchpad.NaturalScroll,
		},
		Mouse: input.Mouse{
			Accel: cfg.KMS.Mouse.Accel, AccelProfile: cfg.KMS.Mouse.AccelProfile,
			NaturalScroll: cfg.KMS.Mouse.NaturalScroll, LeftHanded: cfg.KMS.Mouse.LeftHanded,
		},
	}
	for name, d := range cfg.KMS.Display {
		if d.DPI > 0 {
			if opt.DisplayDPI == nil {
				opt.DisplayDPI = map[string]float64{}
			}
			opt.DisplayDPI[name] = d.DPI
		}
	}
	if cfg.KMS.RepeatRate > 0 {
		opt.RepeatInterval = time.Second / time.Duration(cfg.KMS.RepeatRate)
	}
	// The grid gets its size from the display; this is only the size
	// the program starts with.
	opt.Cols, opt.Rows = 80, 24
	opt.Command = command
	// No desktop to open links with, unless a command was chosen.
	if !cfg.Link.CommandSet {
		opt.Link.Command = nil
	}
	if *fontSpec != "" {
		opt.Font, opt.FontWide = *fontSpec, ""
	}
	if *term != "" {
		opt.TermName = *term
	}
	if *output != "" {
		opt.Output = *output
	}
	if *dpi > 0 {
		// The flag is for every display, over the config file.
		opt.DPI, opt.DisplayDPI = *dpi, nil
	}
	if *trace {
		opt.Trace = os.Stderr
	}
	if *stats {
		opt.Stats = os.Stderr
	}
	if *daemonName != "" {
		if err := cli.RunDaemon(*daemonName, opt.Options); err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
			os.Exit(1)
		}
		return
	}
	if *session != "" {
		so, err := cli.ConnectSession(*session, sessionFlags)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dtty-kms:", err)
			os.Exit(1)
		}
		opt.Conn, opt.Version = so.Conn, so.Version
	}
	if err := kms.Run(opt); err != nil {
		fmt.Fprintln(os.Stderr, "dtty-kms:", err)
		os.Exit(1)
	}
}
