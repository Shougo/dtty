package ui

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/daemon"
	"github.com/Shougo/dtty/internal/font"
	"github.com/Shougo/dtty/internal/vt"
)

// Stage 2, step 6: clients of one session daemon, each a UI on a fake
// platform, as dtty in a window and dtty-kms on a VT would be.

const testVersion = "test"

// startDaemon runs a session daemon for command on a socket in a
// temporary directory.
func startDaemon(t *testing.T, command ...string) (path string, done chan error) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Cols: 80, Rows: 24, Command: command, TermName: "xterm-256color", Scrollback: 100}
	d, err := daemon.New(ln, daemon.Options{
		Session: SessionOptions(opt, os.Environ()),
		Version: testVersion,
	})
	if err != nil {
		t.Fatal(err)
	}
	done = make(chan error, 1)
	ran := make(chan struct{})
	go func() {
		done <- d.Run()
		close(ran)
	}()
	t.Cleanup(func() {
		d.Stop()
		<-ran
	})
	return path, done
}

// client is a UI attached to a session, running on its own goroutine.
type client struct {
	t    *testing.T
	u    *UI
	f    *fake
	done chan error
	ran  chan struct{} // closed when Run has returned
}

// attach runs a UI of cols x rows cells on the session at path.
func attach(t *testing.T, path string, cols, rows int) *client {
	t.Helper()
	fonts, err := font.NewSet("monospace:h11", "", 96, 0)
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake()
	u, err := New(Options{Cols: cols, Rows: rows, Conn: conn, Version: testVersion},
		Hooks{Wake: f.wake, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	f.u = u
	u.Attach(f)
	u.SetFonts(fonts)
	u.Resize(cols*fonts.CellW, rows*fonts.CellH)
	c := &client{t: t, u: u, f: f, done: make(chan error, 1), ran: make(chan struct{})}
	go func() {
		err := u.Run()
		u.Close()
		c.done <- err
		close(c.ran)
	}()
	t.Cleanup(func() {
		select {
		case f.events <- quitEvent{}:
		default:
		}
		select {
		case <-c.ran:
		case <-time.After(5 * time.Second):
		}
	})
	return c
}

// do runs fn on the UI's goroutine and waits for it.
func (c *client) do(fn func(u *UI)) {
	ran := make(chan struct{})
	c.f.events <- func(u *UI) bool {
		fn(u)
		close(ran)
		return false
	}
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		c.t.Fatal("the UI did not run an event")
	}
}

func (c *client) text() (s string) {
	c.do(func(u *UI) { s = screenText(u) })
	return s
}

// until waits for cond, checked on the UI's goroutine.
func (c *client) until(what string, cond func(u *UI) bool) {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ok := false
		c.do(func(u *UI) { ok = cond(u) })
		if ok {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("timed out waiting for %s; screen:\n%s", what, c.text())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func shows(s string) func(u *UI) bool {
	return func(u *UI) bool { return strings.Contains(screenText(u), s) }
}

var ctrlShiftQ = KeyPress{Mods: vt.ModCtrl | vt.ModShift, Unshifted: 'q', Known: true,
	Event: vt.KeyEvent{Key: ghostty.KeyQ, Mods: vt.ModCtrl | vt.ModShift, Unshifted: 'q'}}

// typeText types text key by key, as the platforms deliver it.
func (c *client) typeText(text string) {
	for _, r := range text {
		key(c.f, r)
	}
	c.f.events <- func(u *UI) bool {
		return u.KeyDown(KeyPress{Event: vt.KeyEvent{Key: ghostty.KeyEnter}, Known: true})
	}
}

func TestSessionTwoClients(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", `printf 'ready\r\n'; exec cat`)
	a := attach(t, path, 40, 10)
	a.until("ready in a", shows("ready"))
	b := attach(t, path, 30, 6)
	b.until("ready in b", shows("ready"))

	// What a types shows in both.
	a.typeText("abc")
	a.until("abc in a", shows("abc"))
	b.until("abc in b", shows("abc"))

	// b types: the terminal takes b's size, and a shows the 30x6 grid
	// on its 40x10 screen with the rest blank.
	b.typeText("xyz")
	b.until("xyz in b", shows("xyz"))
	a.until("a letterboxed", func(u *UI) bool {
		s := u.Screen()
		return strings.Contains(screenText(u), "xyz") && s.Width == 40 && s.Height == 10 &&
			s.Cell(0, 35).BG == s.DefaultBG && s.Text(8) == ""
	})
	// a types again and gets its size back.
	a.typeText("again")
	b.until("b cropped", func(u *UI) bool {
		s := u.Screen()
		return strings.Contains(screenText(u), "again") && s.Width == 30 && s.Height == 6 &&
			s.Cursor.Visible
	})
}

func TestSessionCopyReachesTheOtherClient(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", `printf 'copy me\r\n'; exec cat`)
	a := attach(t, path, 40, 10)
	b := attach(t, path, 40, 10)
	a.until("text in a", shows("copy me"))
	b.until("text in b", shows("copy me"))

	// a drags over "copy" with the left button: copy_on_select puts it
	// in a's primary selection, and the daemon hands it to b.
	var cw, ch float64
	a.do(func(u *UI) { cw, ch = float64(u.Fonts().CellW), float64(u.Fonts().CellH) })
	y := ch / 2
	a.f.events <- func(u *UI) bool {
		return u.MouseDown(Mouse{X: cw * 0.1, Y: y, Button: vt.MouseLeft})
	}
	a.f.events <- func(u *UI) bool {
		return u.MouseMotion(Mouse{X: cw * 3.9, Y: y, LeftHeld: true, AnyHeld: true, Held: vt.MouseLeft})
	}
	a.f.events <- func(u *UI) bool {
		return u.MouseUp(Mouse{X: cw * 3.9, Y: y, Button: vt.MouseLeft})
	}
	a.until("primary selection in a", func(u *UI) bool { return a.f.clipboard[true] == "copy" })
	b.until("clipboard in b", func(u *UI) bool { return b.f.clipboard[false] == "copy" })
}

func TestSessionDetachAndExit(t *testing.T) {
	path, done := startDaemon(t, "sh", "-c", `printf 'one\r\n'; read x; printf 'bye'; sleep 0.2`)
	a := attach(t, path, 40, 10)
	a.until("one in a", shows("one"))
	// a detaches with Ctrl+Shift+Q: the program does not notice.
	a.f.events <- func(u *UI) bool { return u.KeyDown(ctrlShiftQ) }
	if err := <-a.done; err != nil {
		t.Fatal(err)
	}
	b := attach(t, path, 40, 10)
	b.until("one in b", shows("one"))
	c := attach(t, path, 40, 10)
	c.until("one in c", shows("one"))
	// The program exits: both clients end, after showing its last
	// output, and so does the daemon.
	b.typeText("")
	for _, cl := range []*client{b, c} {
		select {
		case err := <-cl.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a client did not end with the program")
		}
		if text := screenText(cl.u); !strings.Contains(text, "bye") {
			t.Errorf("last output not shown:\n%s", text)
		}
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon did not end")
	}
}

func TestSessionVersionMismatch(t *testing.T) {
	path, _ := startDaemon(t, "sleep", "30")
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(Options{Cols: 10, Rows: 5, Conn: conn, Version: "other"}, Hooks{Wake: func() {}})
	if err == nil || !strings.Contains(err.Error(), "another build") {
		t.Errorf("New: %v", err)
	}
}

// notifyPause is longer than the shortest time between two notifications.
const notifyPause = 1100 * time.Millisecond

// Every client that is not focused gets the program's notification, also
// one that is its last output.
func TestSessionNotification(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", `printf ready; read x; printf '\033]9;hello\007'; read x; printf '\033]777;notify;a;b\007'`)
	a := attach(t, path, 40, 10)
	b := attach(t, path, 40, 10)
	b.do(func(u *UI) { u.Focus(false) })
	a.until("ready in a", shows("ready"))
	b.until("ready in b", shows("ready"))
	a.typeText("")
	hello := vt.Notification{Title: "dtty", Body: "hello"}
	b.until("the notification in b", func(*UI) bool { return slices.Equal(b.f.notes, []vt.Notification{hello}) })
	time.Sleep(notifyPause)
	a.typeText("")
	for _, c := range []*client{a, b} {
		select {
		case <-c.ran:
		case <-time.After(5 * time.Second):
			t.Fatal("a client did not end with the program")
		}
	}
	if want := []vt.Notification{hello, {Title: "a", Body: "b"}}; !slices.Equal(b.f.notes, want) {
		t.Errorf("b got %q", b.f.notes)
	}
	if len(a.f.notes) != 0 {
		t.Errorf("a, which has the focus, got %q", a.f.notes)
	}
}

// Ctrl+Shift+Up and Down move between prompts, for every client of a
// session as the scrollback position is shared.
func TestSessionPromptKeys(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", promptScript+`exec cat`)
	a := attach(t, path, 40, 10)
	b := attach(t, path, 40, 10)
	a.until("the last prompt", shows("$ ready"))
	press := func(k KeyPress) { a.f.events <- func(u *UI) bool { return u.KeyDown(k) } }
	top := func(s string) func(u *UI) bool {
		return func(u *UI) bool { return u.Screen().Text(0) == s }
	}
	press(promptUp)
	a.until("two at the top", top("$ two"))
	b.until("two at the top in b", top("$ two"))
	press(promptUp)
	a.until("one at the top", top("$ one"))
	press(promptDown)
	a.until("two at the top again", top("$ two"))
	press(promptDown)
	a.until("the last prompt again", shows("$ ready"))
}

// On the alternate screen the keys go to the program.
func TestSessionPromptKeysOnAltScreen(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", `stty raw -echo; printf '\033[?1049hfull'; exec cat -v`)
	a := attach(t, path, 40, 10)
	a.until("the program", func(u *UI) bool { return shows("full")(u) && u.t.AltScreen() })
	a.f.events <- func(u *UI) bool { return u.KeyDown(promptUp) }
	a.until("the key in the program", shows("^[[1;6A"))
}

// The text of Alt+Shift+O reaches the program through the daemon too.
func TestSessionAltShiftKey(t *testing.T) {
	path, _ := startDaemon(t, "sh", "-c", `stty -echo; printf 'ready\r\n'; read -r line; printf 'got:%s.' "$line" | cat -v; sleep 5`)
	c := attach(t, path, 40, 10)
	c.until("ready", shows("ready"))
	c.do(func(u *UI) {
		u.KeyDown(altShiftO)
		u.Commit("O") // dropped
		u.Commit("\n")
	})
	c.until("ESC O", shows("got:^[O."))
}
