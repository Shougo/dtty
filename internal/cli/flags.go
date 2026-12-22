package cli

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/config"
	"github.com/Shougo/dtty/internal/ui"
)

// Flags are the command-line flags that dtty and dtty-kms share, and
// what both do with them. A command uses it in this order: NewFlags, its
// own flags, Parse, Options, Session.
type Flags struct {
	name  string // of the command
	start time.Time

	config, font, term   *string
	session, daemon      *string
	trace, exec, version *bool
	sessions, stats      *bool
}

// NewFlags defines the shared flags for the command name, which started
// at start. shownIn is what it shows a session in, for the help.
func NewFlags(name, shownIn string, start time.Time) *Flags {
	f := &Flags{
		name: name, start: start,
		config:   flag.String("config", "", "configuration file (default $XDG_CONFIG_HOME/dtty/config.toml)"),
		font:     flag.String("font", "", `font list, as "Family One,Family Two:h11" (overrides [font] in the file)`),
		term:     flag.String("term", "", "$TERM for the program (overrides term in the file)"),
		trace:    flag.Bool("trace", false, "print startup steps to stderr"),
		exec:     flag.Bool("e", false, "run the remaining arguments as the command"),
		version:  flag.Bool("version", false, "print the version and exit"),
		session:  flag.String("session", "", "show session `NAME`, starting it if needed; the program outlives the "+shownIn),
		daemon:   flag.String("daemon", "", "run the program of session `NAME` for its clients (started by -session)"),
		sessions: flag.Bool("sessions", false, "list the running sessions and exit"),
		stats:    flag.Bool("stats", false, "print counts of the work done to stderr on exit"),
	}
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [options] [-e command [args...]]\n", name)
		flag.PrintDefaults()
	}
	return f
}

// Parse parses the command line. It exits after -version and after
// arguments without -e.
func (f *Flags) Parse() {
	flag.Parse()
	if *f.version {
		fmt.Println(VersionLine(f.name))
		os.Exit(0)
	}
	if !*f.exec && flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
}

// Error prints err to stderr after the command's name.
func (f *Flags) Error(err error) { fmt.Fprintf(os.Stderr, "%s: %v\n", f.name, err) }

// Fail prints err and exits with status code.
func (f *Flags) Fail(code int, err error) {
	f.Error(err)
	os.Exit(code)
}

// Options reads the configuration file and returns it, and the UI's
// options with the flags applied over it. The caller sets the size. It
// exits after -sessions.
func (f *Flags) Options() (config.Config, ui.Options) {
	cfg, err := LoadConfig(*f.config)
	if err != nil {
		// A broken file should not leave the user without a terminal:
		// say what is wrong and start with the defaults.
		f.Error(err)
		fmt.Fprintf(os.Stderr, "%s: using the built-in settings\n", f.name)
	}
	if *f.sessions {
		if err := ListSessions(); err != nil {
			f.Fail(1, err)
		}
		os.Exit(0)
	}
	opt := UIOptions(cfg, f.start)
	if flag.NArg() > 0 {
		opt.Command = flag.Args()
	}
	if len(opt.Command) == 0 {
		opt.Command = []string{LoginShell()}
	}
	if *f.font != "" {
		opt.Font, opt.FontWide = *f.font, ""
	}
	if *f.term != "" {
		opt.TermName = *f.term
	}
	if *f.trace {
		opt.Trace = os.Stderr
	}
	if *f.stats {
		opt.Stats = os.Stderr
	}
	return cfg, opt
}

// Session does what -daemon and -session ask, once opt is complete: it
// runs the daemon and exits, or connects opt to the session.
func (f *Flags) Session(opt *ui.Options) {
	if *f.daemon != "" {
		if err := RunDaemon(*f.daemon, *opt); err != nil {
			f.Fail(1, err)
		}
		os.Exit(0)
	}
	if *f.session != "" {
		conn, err := ConnectSession(*f.session, SessionFlags{
			Config: *f.config, Term: *f.term, Command: flag.Args(),
		})
		if err != nil {
			f.Fail(1, err)
		}
		opt.Conn, opt.Version = conn, BuildVersion()
	}
}
