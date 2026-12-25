package session

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Shougo/dtty/internal/vt"
)

// start runs a shell command in a session; the lock is held, as a front
// end holds it.
func start(t testing.TB, script string) (*Session, chan struct{}) {
	t.Helper()
	wake := make(chan struct{}, 1)
	s, err := Start(Options{
		Command: []string{"sh", "-c", script}, Env: os.Environ(),
		TermName: "xterm-256color", Cols: 80, Rows: 24,
		Terminal: vt.Options{Scrollback: 100},
		Wake: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, wake
}

// within fails the test when f does not return in time.
func within(t testing.TB, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

// waitTitle waits, as a front end does, until the program sets the title.
func waitTitle(t testing.TB, s *Session, wake chan struct{}, want string) {
	t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		if title, ok := s.TakeTitle(); ok && title == want {
			return
		}
		s.Unlock()
		select {
		case <-wake:
			s.Lock()
			s.TakeOutput()
		case <-timeout:
			s.Lock()
			t.Fatalf("no title %q", want)
		}
	}
}

func title(s string) string { return `printf '\033]2;` + s + `\007'; ` }

// A paste to a program that does not read must not stop the front end,
// nor closing the window then.
func TestPasteNotRead(t *testing.T) {
	s, wake := start(t, "stty raw -echo; "+title("ready")+"exec sleep 1000")
	waitTitle(t, s, wake, "ready")
	within(t, "Paste", func() { s.Paste(strings.Repeat("a", 1<<20)) })
	within(t, "Close", func() { s.Close() })
	s.Unlock()
}

// A program that writes what it reads gets all of a large paste, in
// order, with the keys after it: its output needs the lock that the
// front end holds while it pastes.
func TestPasteEcho(t *testing.T) {
	const line = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde"
	const lines = 32 << 10 // 2 MiB
	sum := "$(tee /dev/tty | sha256sum | cut -c1-64)"
	s, wake := start(t, title("ready")+"stty -echo; "+
		`want=$(yes `+line+` | head -n 32768 | sha256sum | cut -c1-64); `+
		title("go")+`got=`+sum+`; if [ "$got" = "$want" ]; then `+title("same")+"else "+title("differs")+"fi; read x")
	waitTitle(t, s, wake, "go")
	within(t, "Send", func() { s.Send([]byte(strings.Repeat(line+"\n", lines))) })
	s.Text("\x04") // ends tee
	waitTitle(t, s, wake, "same")
	within(t, "Close", func() { s.Close() })
	s.Unlock()
}

// Answers nobody reads do not fill memory; what the user types is kept.
func TestRepliesBounded(t *testing.T) {
	in := newInput()
	reply := []byte("\x1b[1;1R")
	for range maxReplies {
		in.Write(reply)
	}
	in.send([]byte("key"))
	if n := len(in.buf); n > maxReplies+3 || n < maxReplies-len(reply) {
		t.Errorf("%d bytes wait", n)
	}
	if !strings.HasSuffix(string(in.buf), "Rkey") {
		t.Errorf("ends in %q", in.buf[len(in.buf)-8:])
	}
}

// BenchmarkEcho measures a key's way to the program and back.
func BenchmarkEcho(b *testing.B) {
	s, wake := start(b, "stty raw -echo; "+title("ready")+"exec cat")
	waitTitle(b, s, wake, "ready")
	for b.Loop() {
		s.Send([]byte("x"))
		s.Unlock()
		<-wake
		s.Lock()
		s.TakeOutput()
	}
	s.Close()
	s.Unlock()
}

// Closing the window does not wait for a program that ignores the
// hangup, or that let go of the terminal and runs on.
func TestCloseProgramStays(t *testing.T) {
	for name, script := range map[string]string{
		"ignores SIGHUP":   "trap '' HUP; " + title("ready") + "sleep 20; sleep 20",
		"closed the pty":   title("ready") + "exec sleep 20 >/dev/null 2>&1 </dev/null",
		"hung up children": "trap 'sleep 20' HUP; " + title("ready") + "while :; do sleep 0.1; done",
	} {
		t.Run(name, func(t *testing.T) {
			s, wake := start(t, script)
			t.Cleanup(func() { syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL) })
			waitTitle(t, s, wake, "ready")
			within(t, "Close", func() { s.Close() })
			s.Unlock()
		})
	}
}

// waitExit waits, as a front end does, until the program has exited,
// and reports whether it did within d.
func waitExit(s *Session, wake chan struct{}, d time.Duration) bool {
	timeout := time.After(d)
	for {
		if fed, exited := s.TakeOutput(); exited {
			return true
		} else if fed {
			continue
		}
		s.Unlock()
		select {
		case <-wake:
			s.Lock()
		case <-timeout:
			s.Lock()
			return false
		}
	}
}

// The session ends with its program, also when the program leaves
// something behind that keeps the terminal open, as a shell does that
// started a program with & and exits.
func TestExitWithBackground(t *testing.T) {
	s, wake := start(t, "trap '' HUP; sleep 20 & "+title("last"))
	pid := s.cmd.Process.Pid
	defer syscall.Kill(-pid, syscall.SIGKILL)
	if !waitExit(s, wake, 5*time.Second) {
		t.Error("still running after its program exited")
	}
	if got, _ := s.TakeTitle(); got != "last" {
		t.Errorf("title %q: the last output is lost", got)
	}
	within(t, "Close", func() { s.Close() })
	s.Unlock()
}

// The end of a long output is not lost when the program exits right
// after it and the front end is slow to let the reader go on.
func TestExitAfterFlood(t *testing.T) {
	s, wake := start(t, "trap '' HUP; sleep 20 & yes abcdefgh | head -c 3000000; "+title("last"))
	defer syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	for !waitExit(s, wake, 10*time.Millisecond) {
		time.Sleep(20 * time.Millisecond) // with the lock held
		if t.Context().Err() != nil {
			t.Fatal("no exit")
		}
	}
	if got, _ := s.TakeTitle(); got != "last" {
		t.Errorf("title %q: the last output is lost", got)
	}
	s.Close()
	s.Unlock()
}
