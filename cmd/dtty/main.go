// Command dtty is a simple terminal emulator for Linux, built on
// libghostty-vt and SDL3.
//
// Usage:
//
//	dtty [-version] [-config file] [-font spec] [-term name] [-geometry COLSxROWS] [-class app_id] [-session name] [-e command [args...]]
//	dtty -sessions
//
// For measuring (see scripts/bench): -stats prints counts of the work
// done when dtty exits; -cpuprofile, -memprofile and -exectrace write
// pprof profiles and a runtime/trace execution trace.
//
// Settings come from $XDG_CONFIG_HOME/dtty/config.toml (see package
// config); -font and -term override the file.
//
// With -session NAME, the program runs in a daemon of its own, started
// on demand: closing the window detaches, and dtty-kms -session NAME on
// a VT shows the same program. -daemon NAME is how that daemon runs.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/cli"
	"github.com/Shougo/dtty/internal/gui"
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
	session := flag.String("session", "", "show session `NAME`, starting it if needed; the program outlives the window")
	daemonName := flag.String("daemon", "", "run the program of session `NAME` for its clients (started by -session)")
	sessions := flag.Bool("sessions", false, "list the running sessions and exit")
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
		fmt.Println(cli.VersionLine("dtty"))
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

	cfg, err := cli.LoadConfig(*configPath)
	if err != nil {
		// A broken file should not leave the user without a terminal:
		// say what is wrong and start with the defaults.
		fmt.Fprintln(os.Stderr, "dtty:", err)
		fmt.Fprintln(os.Stderr, "dtty: using the built-in settings")
	}
	if *sessions {
		if err := cli.ListSessions(); err != nil {
			fmt.Fprintln(os.Stderr, "dtty:", err)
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

	opt := gui.Options{Options: cli.UIOptions(cfg, start)}
	opt.Cols, opt.Rows, opt.Command = cols, rows, command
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
	if *daemonName != "" {
		if err := cli.RunDaemon(*daemonName, opt.Options); err != nil {
			fmt.Fprintln(os.Stderr, "dtty:", err)
			os.Exit(1)
		}
		return
	}
	if *session != "" {
		so, err := cli.ConnectSession(*session, sessionFlags)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dtty:", err)
			os.Exit(1)
		}
		opt.Conn, opt.Version = so.Conn, so.Version
	}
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
