package notify

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// server is a notification server for tests.
type server struct {
	caps []string
	got  chan note
}

func (s *server) GetCapabilities() ([]string, *dbus.Error) { return s.caps, nil }

func (s *server) Notify(app string, replaces uint32, icon, summary, body string,
	actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	s.got <- note{summary, body}
	return 1, nil
}

// startBus runs a session bus and makes it the one of this process.
func startBus(t *testing.T) (addr string) {
	t.Helper()
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("no dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	addr, err = bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr = strings.TrimSpace(addr)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	return addr
}

func startServer(t *testing.T, addr string, caps ...string) *server {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s := &server{caps: caps, got: make(chan note, 8)}
	if err := conn.Export(s, path, service); err != nil {
		t.Fatal(err)
	}
	if r, err := conn.RequestName(service, 0); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(r, err)
	}
	return s
}

func TestSend(t *testing.T) {
	for _, c := range []struct {
		caps []string
		want string
	}{
		{[]string{"body", "body-markup"}, "1 &lt; 2 &amp; 3"},
		{[]string{"body"}, "1 < 2 & 3"},
	} {
		s := startServer(t, startBus(t), c.caps...)
		var n Notifier
		n.Send("a & b", "1 < 2 & 3")
		n.Send("bad", "\xff\x00\x1b[1m")
		n.Close(5 * time.Second)
		for _, want := range []note{{"a & b", c.want}, {"bad", "\uFFFD[1m"}} {
			select {
			case got := <-s.got:
				if got != want {
					t.Errorf("caps %v: got %q, want %q", c.caps, got, want)
				}
			default:
				t.Errorf("caps %v: %q did not arrive before Close returned", c.caps, want)
			}
		}
	}
}

// Without a bus, or without a server on it, nothing blocks.
func TestNoServer(t *testing.T) {
	try := func(what string) {
		var n Notifier
		start := time.Now()
		n.Send("a", "b")
		n.Close(5 * time.Second)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: took %v", what, d)
		}
	}
	startBus(t)
	try("no server")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	try("no bus")
}

func TestClean(t *testing.T) {
	if got := clean(strings.Repeat("あ", 10), 5); got != "ああああ…" {
		t.Errorf("got %q", got)
	}
	if got := clean("a\tb\nc\x07", 10); got != "a\tb\nc" {
		t.Errorf("got %q", got)
	}
}
