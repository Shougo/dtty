package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/Shougo/dtty/internal/daemon"
	"github.com/Shougo/dtty/internal/ui"
	"github.com/Shougo/dtty/internal/vt"
)

// BuildVersion identifies the build for a session daemon and its
// clients, which must match: the version without the program's name,
// as dtty and dtty-kms of one build are each other's clients.
func BuildVersion() string {
	bi, _ := debug.ReadBuildInfo()
	return versionString(Version, bi) + " libghostty-vt " + vt.LibraryVersion()
}

// SessionFlags are what -session and -daemon need from the command
// line.
type SessionFlags struct {
	// Config, Term and Command (from -e) are passed to a daemon that
	// is started, so that it runs what this client would.
	Config  string
	Term    string
	Command []string
}

// args are the daemon's flags besides -daemon NAME.
func (f SessionFlags) args() []string {
	var a []string
	if f.Config != "" {
		a = append(a, "-config", f.Config)
	}
	if f.Term != "" {
		a = append(a, "-term", f.Term)
	}
	if len(f.Command) > 0 {
		a = append(a, "-e")
		a = append(a, f.Command...)
	}
	return a
}

// ConnectSession connects to session name, starting this executable as
// its daemon (-daemon name) if it has none. The daemon is started in a
// session of its own, with its output in daemon.LogPath(name), and
// outlives this process.
func ConnectSession(name string, f SessionFlags) (*ui.Options, error) {
	conn, err := daemon.Connect(name, func() error { return spawnDaemon(name, f.args()) })
	if err != nil {
		return nil, err
	}
	return &ui.Options{Conn: conn, Version: BuildVersion()}, nil
}

func spawnDaemon(name string, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(daemon.LogPath(name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer null.Close()
	cmd := exec.Command(exe, append([]string{"-daemon", name}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = null, logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the session daemon: %w", err)
	}
	return cmd.Process.Release()
}

// RunDaemon runs the daemon of session name until its program exits:
// the program and terminal are those opt describes, the environment
// this process's. A daemon already running for the name is not an
// error: it was started by another client at the same moment.
func RunDaemon(name string, opt ui.Options) error {
	ln, err := daemon.Listen(name)
	if errors.Is(err, daemon.ErrRunning) {
		return nil
	}
	if err != nil {
		return err
	}
	d, err := daemon.New(ln, daemon.Options{
		Session: ui.SessionOptions(opt, os.Environ()),
		Version: BuildVersion(),
		Log:     os.Stderr,
	})
	if err != nil {
		ln.Close()
		return err
	}
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sig
		d.Stop()
	}()
	return d.Run()
}

// ListSessions prints the running sessions, one per line.
func ListSessions() error {
	names, err := daemon.List()
	if err != nil {
		return err
	}
	for _, n := range names {
		fmt.Println(n)
	}
	return nil
}
