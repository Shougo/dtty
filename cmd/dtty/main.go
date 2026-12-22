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
	"time"

	"github.com/Shougo/dtty/internal/cli"
	"github.com/Shougo/dtty/internal/gui"
)

func main() {
	f := cli.NewFlags("dtty", "window", time.Now())
	class := flag.String("class", "", `app_id (Wayland) and WM_CLASS (X11) of the window (default "dtty")`)
	geometry := flag.String("geometry", "80x24", "initial size in cells, COLSxROWS")
	cpuProfile := flag.String("cpuprofile", "", "write a CPU profile (pprof) to this file")
	memProfile := flag.String("memprofile", "", "write a heap profile (pprof) to this file on exit")
	execTrace := flag.String("exectrace", "", "write an execution trace (go tool trace) to this file")
	f.Parse()
	var cols, rows int
	if _, err := fmt.Sscanf(*geometry, "%dx%d", &cols, &rows); err != nil || cols < 1 || rows < 1 {
		f.Fail(2, fmt.Errorf("bad -geometry %q", *geometry))
	}

	_, base := f.Options()
	opt := gui.Options{Options: base, AppID: *class}
	opt.Cols, opt.Rows = cols, rows
	f.Session(&opt.Options)

	stop, err := startProfiles(*cpuProfile, *execTrace)
	if err != nil {
		f.Fail(2, err)
	}
	err = gui.Run(opt)
	stop()
	if *memProfile != "" {
		if err := writeHeapProfile(*memProfile); err != nil {
			f.Error(err)
		}
	}
	if err != nil {
		f.Fail(1, err)
	}
}
