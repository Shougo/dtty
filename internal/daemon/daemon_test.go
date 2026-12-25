package daemon

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/session"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/wire"
)

const version = "test"

// start runs a daemon for a command on a socket in a temporary
// directory. It returns the socket's path and a channel that gets Run's
// result.
func start(t testing.TB, command ...string) (string, chan error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(ln, Options{
		Session: session.Options{
			Command: command, Env: os.Environ(), TermName: "xterm-256color",
			Cols: 80, Rows: 24,
			Terminal: vt.Options{TermName: "xterm-256color", Scrollback: 100},
		},
		Version: version,
		Log:     testLog{t},
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	ran := make(chan struct{})
	go func() {
		done <- d.Run()
		close(ran)
	}()
	t.Cleanup(func() {
		d.Stop()
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
		}
	})
	return path, done
}

type testLog struct{ t testing.TB }

func (l testLog) Write(p []byte) (int, error) {
	l.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

// tclient is a client as a front end would be: it applies frames to its
// screen and acknowledges them, unless it is holding back.
type tclient struct {
	t           testing.TB
	conn        net.Conn
	r           *wire.Reader
	msgs        chan wire.Msg
	scr         *screen.Screen
	bitmaps     map[uint64]*screen.Bitmap
	frames      int
	last        *wire.Frame
	title       string
	clip        string
	clipPrimary bool
	exited      bool
	replies     []wire.Msg
	// hold stops acknowledging frames.
	hold    bool
	pending bool // a frame was not acknowledged
}

func dial(t testing.TB, path, ver string, size wire.Size) *tclient {
	t.Helper()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &tclient{t: t, conn: conn, r: wire.NewReader(bufio.NewReader(conn)),
		msgs: make(chan wire.Msg, 1024), scr: screen.New(1, 1), bitmaps: map[uint64]*screen.Bitmap{}}
	go func() {
		defer close(c.msgs)
		for {
			m, err := c.r.Read()
			if err != nil {
				return
			}
			c.msgs <- m
		}
	}()
	c.send(&wire.Hello{Protocol: wire.Protocol, Version: ver})
	if size.Cols > 0 {
		c.send(&size)
	}
	return c
}

func (c *tclient) send(m wire.Msg) {
	if err := wire.Write(c.conn, m); err != nil {
		c.t.Fatal(err)
	}
}

// handle applies one message.
func (c *tclient) handle(m wire.Msg) {
	switch m := m.(type) {
	case *wire.Hello:
	case *wire.Bitmap:
		b := &screen.Bitmap{W: m.W, H: m.H, Pix: m.Pix}
		c.bitmaps[m.ID] = b
	case *wire.Frame:
		if err := wire.Apply(c.scr, m, c.bitmaps); err != nil {
			c.t.Fatal(err)
		}
		c.frames++
		c.last = m
		if m.HasTitle {
			c.title = m.Title
		}
		if c.hold {
			c.pending = true
		} else {
			// The daemon may have closed the connection after this
			// frame (the program exited).
			wire.Write(c.conn, &wire.Ack{})
		}
	case *wire.Clipboard:
		c.clip, c.clipPrimary = m.Text, m.Primary
	case *wire.Exited:
		c.exited = true
	default:
		c.replies = append(c.replies, m)
	}
}

// until handles messages until cond holds; it fails after 5 s, or if
// the connection ends first.
func (c *tclient) until(what string, cond func() bool) {
	c.t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				if cond() {
					return
				}
				c.t.Fatalf("connection closed waiting for %s; screen:\n%s", what, c.text())
			}
			c.handle(m)
		case <-deadline:
			c.t.Fatalf("timed out waiting for %s; screen:\n%s", what, c.text())
		}
	}
}

// release acknowledges the frame held back.
func (c *tclient) release() {
	c.hold = false
	if c.pending {
		c.pending = false
		c.send(&wire.Ack{})
	}
}

func (c *tclient) text() string {
	var b strings.Builder
	for r := range c.scr.Height {
		b.WriteString(c.scr.Text(r))
		b.WriteByte('\n')
	}
	return b.String()
}

func (c *tclient) shows(s string) func() bool {
	return func() bool { return strings.Contains(c.text(), s) }
}

func TestAttachInputOutput(t *testing.T) {
	path, _ := start(t, "sh", "-c", `printf '\033]2;the title\007hello\r\n'; exec cat`)
	c := dial(t, path, version, wire.Size{Cols: 40, Rows: 10, CellW: 8, CellH: 16})
	c.until("hello", c.shows("hello"))
	c.until("size", func() bool { return c.scr.Width == 40 && c.scr.Height == 10 })
	c.until("title", func() bool { return c.title == "the title" })
	c.send(&wire.Text{Text: "typed\r"})
	c.until("echo", c.shows("typed"))
	if !c.last.Cursor.Visible {
		t.Error("cursor not visible")
	}
}

func TestTwoClients(t *testing.T) {
	path, _ := start(t, "sh", "-c", `printf 'ready\r\n'; exec cat`)
	a := dial(t, path, version, wire.Size{Cols: 40, Rows: 10, CellW: 8, CellH: 16})
	a.until("ready in a", a.shows("ready"))
	b := dial(t, path, version, wire.Size{Cols: 60, Rows: 20, CellW: 10, CellH: 20})
	// b attaches to the running program: its snapshot has the output
	// that came before, at the size a set (a is active).
	b.until("snapshot in b", func() bool { return b.shows("ready")() && b.scr.Width == 40 })
	if !b.last.Full {
		t.Error("first frame of b is not a snapshot")
	}

	// b stops acknowledging; a keeps getting frames.
	b.hold = true
	for i := range 5 {
		word := "line" + string(rune('0'+i))
		a.send(&wire.Text{Text: word + "\r"})
		a.until(word, a.shows(word))
	}
	before := b.frames
	time.Sleep(50 * time.Millisecond)
	for len(b.msgs) > 0 {
		b.handle(<-b.msgs)
	}
	if b.frames > before+1 {
		t.Errorf("b got %d frames while holding one", b.frames-before)
	}
	b.release()
	b.until("all lines in b", b.shows("line4"))

	// b types: it becomes active and the terminal takes its size.
	b.send(&wire.Text{Text: "from b\r"})
	a.until("a sees b's size", func() bool { return a.scr.Width == 60 && a.scr.Height == 20 })
	a.until("a sees b's text", a.shows("from b"))
	a.send(&wire.Key{Key: int(ghostty.KeyA), Text: "a"})
	b.until("b sees a's size", func() bool { return b.scr.Width == 40 })

	// A copy in one client reaches the other.
	a.send(&wire.Clipboard{Text: "copied in a"})
	b.until("clipboard", func() bool { return b.clip == "copied in a" })
}

func TestSelectionAndLink(t *testing.T) {
	path, _ := start(t, "sh", "-c", `printf 'see https://example.com/x now'; exec cat`)
	c := dial(t, path, version, wire.Size{Cols: 40, Rows: 10, CellW: 8, CellH: 16})
	c.until("text", c.shows("now"))

	c.send(&wire.SelectPress{Pos: wire.Pos{X: 0.1, Y: 0.5}})
	c.send(&wire.SelectDrag{Pos: wire.Pos{X: 2.9, Y: 0.5}})
	c.send(&wire.SelectRelease{ID: 7, Pos: wire.Pos{X: 2.9, Y: 0.5}})
	c.send(&wire.SelectionText{ID: 8})
	c.send(&wire.LinkAt{ID: 9, Col: 6, Row: 0, URL: true})
	c.until("replies", func() bool { return len(c.replies) == 3 })
	if m, ok := c.replies[0].(*wire.Selected); !ok || m.ID != 7 || !m.Selected {
		t.Errorf("release: %#v", c.replies[0])
	}
	if m, ok := c.replies[1].(*wire.Selection); !ok || m.ID != 8 || !m.OK || m.Text != "see" {
		t.Errorf("selection: %#v", c.replies[1])
	}
	if m, ok := c.replies[2].(*wire.Link); !ok || m.ID != 9 || !m.OK || m.Link.URL != "https://example.com/x" {
		t.Errorf("link: %#v", c.replies[2])
	}
	c.until("selection flag", func() bool { return c.last.HasSelection })
}

func TestVersionMismatch(t *testing.T) {
	path, _ := start(t, "sleep", "30")
	c := dial(t, path, "other", wire.Size{})
	m, ok := <-c.msgs
	if h, isHello := m.(*wire.Hello); !ok || !isHello || h.Version != version {
		t.Fatalf("first message %#v", m)
	}
	if m, ok := <-c.msgs; ok {
		t.Fatalf("connection still open: %#v", m)
	}
}

func TestExit(t *testing.T) {
	path, done := start(t, "sh", "-c", `read x; printf bye`)
	a := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	b := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	a.until("a attached", func() bool { return a.frames > 0 })
	b.until("b attached", func() bool { return b.frames > 0 })
	a.send(&wire.Text{Text: "\r"})
	a.until("exit in a", func() bool { return a.exited })
	b.until("exit in b", func() bool { return b.exited })
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	if _, err := os.Stat(path); err == nil {
		// The socket file is removed by whoever made it (step 4); the
		// listener is closed, so a dial fails.
		if conn, err := net.Dial("unix", path); err == nil {
			conn.Close()
			t.Error("daemon still listening")
		}
	}
}

// TestDetach: a client that goes away leaves the program running.
func TestDetach(t *testing.T) {
	path, done := start(t, "sh", "-c", `printf 'one\r\n'; exec cat`)
	a := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	a.until("one", a.shows("one"))
	a.send(&wire.Text{Text: "two\r"})
	a.until("two", a.shows("two"))
	a.conn.Close()
	b := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	b.until("two in b", b.shows("two"))
	select {
	case err := <-done:
		t.Fatalf("daemon exited: %v", err)
	default:
	}
}

// TestImages: a bitmap is sent once per client, before the frame that
// places it, and placements follow the program.
func TestImages(t *testing.T) {
	dir := t.TempDir()
	show := filepath.Join(dir, "show")
	del := filepath.Join(dir, "del")
	// A 2x1 RGB image, red then green, at row 1, column 3.
	pix := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 0, 255, 0})
	os.WriteFile(show, []byte("\x1b[2;4H\x1b_Ga=T,q=2,f=24,s=2,v=1,i=7;"+pix+"\x1b\\"), 0o600)
	os.WriteFile(del, []byte("\x1b_Ga=d,d=A,q=2\x1b\\"), 0o600)
	path, _ := start(t, "sh", "-c", `cat "$1"; read x; cat "$2"; exec cat`, "sh", show, del)
	a := dial(t, path, version, wire.Size{Cols: 20, Rows: 4, CellW: 10, CellH: 20})
	a.until("image", func() bool { return len(a.scr.Images) == 1 })
	im := a.scr.Images[0]
	if im.X != 30 || im.Y != 20 || im.Bitmap.W != 2 ||
		!bytes.Equal(im.Bitmap.Pix, []byte{255, 0, 0, 255, 0, 255, 0, 255}) {
		t.Errorf("image %+v, bitmap %+v", im, im.Bitmap)
	}
	b := dial(t, path, version, wire.Size{Cols: 20, Rows: 4, CellW: 10, CellH: 20})
	b.until("image in b", func() bool { return len(b.scr.Images) == 1 })
	if len(a.bitmaps) != 1 || len(b.bitmaps) != 1 {
		t.Errorf("bitmaps sent: a %d, b %d", len(a.bitmaps), len(b.bitmaps))
	}
	a.send(&wire.Text{Text: "\r"})
	a.until("no image", func() bool { return len(a.scr.Images) == 0 })
}

// BenchmarkCat measures `cat` of 20 MB of text through the daemon to
// one client that applies and acknowledges every frame.
func BenchmarkCat(b *testing.B) {
	file := filepath.Join(b.TempDir(), "text")
	var buf bytes.Buffer
	for i := 0; buf.Len() < 20<<20; i++ {
		fmt.Fprintf(&buf, "%08d \x1b[3%dmthe quick brown fox\x1b[m jumps over the lazy dog %s\r\n", i, i%8, strings.Repeat("x", i%50))
	}
	os.WriteFile(file, buf.Bytes(), 0o600)
	frames := 0
	for b.Loop() {
		path, done := start(b, "cat", file)
		c := dial(b, path, version, wire.Size{Cols: 213, Rows: 60, CellW: 9, CellH: 18})
		for m := range c.msgs {
			c.handle(m)
			if c.exited {
				break
			}
		}
		<-done
		frames += c.frames
	}
	b.ReportMetric(float64(frames)/float64(b.N), "frames")
	b.ReportMetric(float64(buf.Len())/(1<<20)/(b.Elapsed().Seconds()/float64(b.N)), "MiB/s")
}

// BenchmarkEcho measures from typing a character in a client to the
// frame that shows its echo (cat on a pty), through the daemon.
func BenchmarkEcho(b *testing.B) {
	path, _ := start(b, "cat")
	c := dial(b, path, version, wire.Size{Cols: 80, Rows: 24, CellW: 9, CellH: 18})
	c.until("attached", func() bool { return c.frames > 0 })
	time.Sleep(50 * time.Millisecond)
	for len(c.msgs) > 0 {
		c.handle(<-c.msgs)
	}
	for b.Loop() {
		before := c.frames
		c.send(&wire.Text{Text: "x"})
		c.until("echo", func() bool { return c.frames > before })
	}
}

// BenchmarkEchoLocal is BenchmarkEcho in one process, as standalone
// dtty runs: from writing to the pty to the wake after the echo was
// parsed.
func BenchmarkEchoLocal(b *testing.B) {
	wake := make(chan struct{}, 1)
	s, err := session.Start(session.Options{
		Command: []string{"cat"}, Env: os.Environ(), TermName: "xterm-256color",
		Cols: 80, Rows: 24, Terminal: vt.Options{TermName: "xterm-256color"},
		Wake: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	s.Unlock()
	defer func() {
		s.Lock()
		s.Close()
		s.Unlock()
	}()
	for b.Loop() {
		s.Lock()
		s.Text("x")
		s.Unlock()
		<-wake
		s.TakeOutput()
	}
}

// TestOSC52 sends what the program copies to every client.
func TestOSC52(t *testing.T) {
	path, _ := start(t, "sh", "-c", `read x; printf '\033]52;p;c2Vs\007'; exec cat`)
	a := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	b := dial(t, path, version, wire.Size{Cols: 20, Rows: 5, CellW: 8, CellH: 16})
	a.until("a attached", func() bool { return a.frames > 0 })
	b.until("b attached", func() bool { return b.frames > 0 })
	a.send(&wire.Text{Text: "\r"})
	for _, c := range []*tclient{a, b} {
		c.until("clipboard", func() bool { return c.clip == "sel" && c.clipPrimary })
	}
}

// The program has the focus while a client has it, in whatever order
// the clients report, and also loses it when that client goes.
func TestFocus(t *testing.T) {
	path, _ := start(t, "sh", "-c", `stty raw -echo; printf '\033[?1004hready '; exec cat -v`)
	size := wire.Size{Cols: 40, Rows: 4, CellW: 8, CellH: 16}
	a := dial(t, path, version, size)
	a.until("ready", a.shows("ready"))
	b := dial(t, path, version, size)
	b.until("ready", b.shows("ready"))
	a.send(&wire.Focus{Focused: true})
	a.until("focus", a.shows("^[[I"))
	b.send(&wire.Focus{Focused: true})
	b.send(&wire.Text{Text: "1"})
	a.until("1", a.shows("1"))
	a.send(&wire.Focus{Focused: false})
	a.send(&wire.Text{Text: "2"})
	a.until("2", a.shows("2"))
	b.conn.Close()
	a.until("focus lost", a.shows("^[[O"))
	if got := strings.TrimSpace(a.scr.Text(0)); got != "ready ^[[I12^[[O" {
		t.Errorf("the program got %q", got)
	}
}

// A client that stopped reading does not make the daemon keep all that
// the program copies meanwhile.
func TestClipboardNotRead(t *testing.T) {
	path, _ := start(t, "sh", "-c", `read x; text=$(head -c 300000 /dev/zero | base64 -w0)
for i in $(seq 50); do printf '\033]52;c;%s\007\033]2;%d\007' "$text" $i; read x; done`)
	size := wire.Size{Cols: 40, Rows: 4, CellW: 8, CellH: 16}
	stuck, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer stuck.Close()
	wire.Write(stuck, &wire.Hello{Protocol: wire.Protocol, Version: version})
	wire.Write(stuck, &size)
	c := dial(t, path, version, size)
	c.send(&wire.Text{Text: "\r"})
	for i := range 50 {
		c.until("copy", func() bool { return c.title == fmt.Sprint(i+1) })
		c.send(&wire.Text{Text: "\r"})
	}
	c.until("exit", func() bool { return c.exited })
	// What waits is sent once the client reads again.
	stuck.SetReadDeadline(time.Now().Add(5 * time.Second))
	r, clips := wire.NewReader(bufio.NewReader(stuck)), 0
	for {
		m, err := r.Read()
		if err != nil {
			break
		}
		if _, ok := m.(*wire.Clipboard); ok {
			clips++
		}
	}
	if clips == 0 || clips > 5 {
		t.Errorf("%d of 50 copies waited", clips)
	}
}
