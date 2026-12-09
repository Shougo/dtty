// Command dtty is a simple terminal emulator for Linux, built on
// libghostty-vt and SDL3.
//
// Usage:
//
//	dtty [-font spec] [-term name] [-geometry COLSxROWS] [-e command [args...]]
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/gui"
)

func main() {
	start := time.Now()
	fontSpec := flag.String("font", "monospace:h11", `font list, as "Family One,Family Two:h11"`)
	term := flag.String("term", "xterm-ghostty", "$TERM for the program")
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

	opt := gui.Options{
		Cols: cols, Rows: rows,
		Font:       *fontSpec,
		Command:    command,
		TermName:   *term,
		Scrollback: 10000,
		Start:      start,
	}
	if *trace {
		opt.Trace = os.Stderr
	}
	if err := gui.Run(opt); err != nil {
		fmt.Fprintln(os.Stderr, "dtty:", err)
		os.Exit(1)
	}
}

// loginShell returns the user's shell: $SHELL, or /bin/sh.
func loginShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}
