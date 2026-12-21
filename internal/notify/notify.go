// Package notify shows desktop notifications: it asks the desktop's
// notification server (org.freedesktop.Notifications on the D-Bus
// session bus: dunst, mako, or the desktop's own) to show them.
//
// The protocol: https://specifications.freedesktop.org/notification-spec/latest/
package notify

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/godbus/dbus/v5"
)

const (
	appName = "dtty"
	service = "org.freedesktop.Notifications"
	path    = "/org/freedesktop/Notifications"

	// timeout bounds one notification, with the start of a notification
	// server by the bus.
	timeout = 5 * time.Second

	// A notification is a line or two; what is longer is cut.
	maxSummary = 200
	maxBody    = 1000
)

type note struct{ summary, body string }

// Notifier sends notifications from its own goroutine, so that neither a
// slow bus nor a slow server holds up the caller. The zero value is ready
// to use: it starts and connects at the first notification.
type Notifier struct {
	queue chan note
	done  chan struct{}
}

// Send shows a notification. It does not wait, and there is no error:
// without a bus or a server nothing is shown. When many are waiting for a
// server that does not answer, further ones are dropped.
func (n *Notifier) Send(summary, body string) {
	if n.queue == nil {
		n.queue, n.done = make(chan note, 8), make(chan struct{})
		go run(n.queue, n.done)
	}
	select {
	case n.queue <- note{clean(summary, maxSummary), clean(body, maxBody)}:
	default:
	}
}

// Close waits, for at most wait, until the notifications sent before are
// handed to the server: a program's last act may be to say it is done.
func (n *Notifier) Close(wait time.Duration) {
	if n.queue == nil {
		return
	}
	close(n.queue)
	select {
	case <-n.done:
	case <-time.After(wait):
	}
	n.queue = nil
}

// run sends what comes from queue. The connection is kept: GNOME Shell
// removes the notifications of a program that leaves the bus.
func run(queue <-chan note, done chan<- struct{}) {
	defer close(done)
	var conn *dbus.Conn
	markup := false
	for nt := range queue {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		if conn == nil || !conn.Connected() {
			if conn = connect(ctx); conn != nil {
				markup = hasMarkup(ctx, conn)
			}
		}
		if conn != nil {
			body := nt.body
			if markup {
				body = escape.Replace(body)
			}
			conn.Object(service, path).CallWithContext(ctx, service+".Notify", 0,
				appName, uint32(0), "utilities-terminal", nt.summary, body,
				[]string{}, map[string]dbus.Variant{}, int32(-1))
		}
		cancel()
	}
	if conn != nil {
		conn.Close()
	}
}

// connect connects to the session bus, or returns nil. godbus would run
// dbus-launch when it finds no address; dtty starts no bus.
func connect(ctx context.Context) *dbus.Conn {
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return nil
		}
		addr = "unix:path=" + dbus.EscapeBusAddressValue(filepath.Join(dir, "bus"))
	}
	// The connection lives longer than ctx, which bounds the handshake.
	type result struct {
		conn *dbus.Conn
		err  error
	}
	c := make(chan result, 1)
	go func() {
		conn, err := dbus.Connect(addr)
		c <- result{conn, err}
	}()
	select {
	case r := <-c:
		if r.err != nil {
			return nil
		}
		return r.conn
	case <-ctx.Done():
		return nil
	}
}

// hasMarkup reports whether the server reads the body as markup, in which
// a "<" or "&" of the program's text must be escaped.
func hasMarkup(ctx context.Context, conn *dbus.Conn) bool {
	var caps []string
	err := conn.Object(service, path).CallWithContext(ctx, service+".GetCapabilities", 0).Store(&caps)
	return err == nil && slices.Contains(caps, "body-markup")
}

var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// clean makes s fit for D-Bus, which wants valid UTF-8 without NUL, drops
// the control characters, and cuts s to max characters.
func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}
