package daemon

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Dir is the directory of the sessions' sockets (4.11):
// $XDG_RUNTIME_DIR/dtty, which logind keeps while any session of the
// user lives, so that a window and a VT login see the same one. Without
// it, a directory of the user's in /tmp.
func Dir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "dtty")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("dtty-%d", os.Getuid()))
}

// CheckName refuses names that are not one path element.
func CheckName(name string) error {
	if name == "" || strings.ContainsAny(name, "/\x00") || strings.HasPrefix(name, ".") || len(name) > 64 {
		return fmt.Errorf("bad session name %q", name)
	}
	return nil
}

// SocketPath is the socket of a session.
func SocketPath(name string) string { return filepath.Join(Dir(), name+".sock") }

// LogPath is where a session's daemon writes its errors.
func LogPath(name string) string { return filepath.Join(Dir(), name+".log") }

// mkdir makes the directory, private to the user, and checks that an
// existing one is.
func mkdir() (string, error) {
	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	st, err := os.Lstat(dir) // not where a link of another user leads
	if err != nil {
		return "", err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.IsDir() || int(sys.Uid) != os.Getuid() || st.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is not private to this user", dir)
	}
	return dir, nil
}

// ErrRunning is returned by Listen when the session has a daemon.
var ErrRunning = errors.New("the session is running")

// Listener is a session's socket, held with its lock file.
type Listener struct {
	net.Listener
	path string
	lock *os.File
}

// Close closes the socket, removes it and releases the lock.
func (l *Listener) Close() error {
	err := l.Listener.Close()
	os.Remove(l.path)
	l.lock.Close()
	return err
}

// Listen makes the socket of a session for its daemon. Two daemons of
// one name racing to start: the second fails to take the lock and gets
// ErrRunning. A socket left by a daemon that was killed is removed.
func Listen(name string) (*Listener, error) {
	if err := CheckName(name); err != nil {
		return nil, err
	}
	dir, err := mkdir()
	if err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	path := SocketPath(name)
	// Under the lock, a socket that is there belongs to a daemon that
	// is gone (or that predates locking): if it answers, keep it.
	if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
		conn.Close()
		lock.Close()
		return nil, ErrRunning
	}
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		lock.Close()
		return nil, err
	}
	// The listener's own Close must not remove the socket a second
	// time: Listener.Close does it.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	return &Listener{Listener: ln, path: path, lock: lock}, nil
}

// Dial connects to a session's daemon.
func Dial(name string) (net.Conn, error) {
	if err := CheckName(name); err != nil {
		return nil, err
	}
	return dialPath(SocketPath(name))
}

// dialPath connects to the socket of a daemon of this user.
func dialPath(path string) (net.Conn, error) {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return nil, err
	}
	if err := checkPeer(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("%s belongs to another user: %w", path, err)
	}
	return conn, nil
}

// Connect connects to a session, starting its daemon with start if it
// has none, and waiting for the daemon's socket.
func Connect(name string, start func() error) (net.Conn, error) {
	conn, err := Dial(name)
	if err == nil {
		return conn, nil
	}
	if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ECONNREFUSED) {
		return nil, err
	}
	if _, err := mkdir(); err != nil {
		return nil, err
	}
	if err := start(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := Dial(name)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("session %s did not start (see %s): %w", name, LogPath(name), err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// List returns the names of the sessions whose daemon answers.
func List() ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(Dir(), "*.sock"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range paths {
		conn, err := dialPath(p)
		if err != nil {
			continue
		}
		conn.Close()
		names = append(names, strings.TrimSuffix(filepath.Base(p), ".sock"))
	}
	sort.Strings(names)
	return names, nil
}
