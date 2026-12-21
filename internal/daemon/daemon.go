// Package daemon runs a program and its terminal for clients that
// connect over a socket (docs/vt-design.md, stage 2): `dtty -session
// NAME` in a window and `dtty-kms -session NAME` on a VT show the same
// program. The daemon owns the pty, the terminal and one screen copy of
// it; clients send input as commands and get frames of the rows that
// changed (package wire).
//
// The daemon never calls SDL, GL, libseat or libinput.
package daemon

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/session"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/wire"
)

// Options configure a daemon.
type Options struct {
	// Session starts the program. Its Wake is set by New; Cols and
	// Rows are the size until a client sends its own.
	Session session.Options
	// Version is the build's version line; clients of another build are
	// refused (wire.Hello).
	Version string
	// Log receives errors and connections, or nil.
	Log io.Writer
}

// Frame coalescing, as the UI does it standalone (ui.quietMs and so
// on): after output, wait until the program has been quiet for quiet,
// but no longer than maxDelay; output soon after input is sent at once.
const (
	quiet     = 4 * time.Millisecond
	maxDelay  = 16 * time.Millisecond
	inputEcho = 50 * time.Millisecond
)

// The pty's mode is read for password input on output and input, and
// then every passwordPoll for passwordWatch (as ui does).
const (
	passwordPoll  = 200 * time.Millisecond
	passwordWatch = 2 * time.Second
)

// minFrameInterval is the shortest time between two animation frames.
const minFrameInterval = 8 * time.Millisecond

// defaultCell is the cell size in pixels until a client sends its own.
var defaultCell = [2]int{8, 16}

// Daemon is a program, its terminal and its clients. Everything but the
// listener and the clients' readers and writers runs on Run's
// goroutine.
type Daemon struct {
	opt  Options
	ln   net.Listener
	sess *session.Session
	scr  *screen.Screen
	// cols, rows, cellW and cellH are the terminal's size, which the
	// active client sets (4.10).
	cols, rows, cellW, cellH int

	wake   chan struct{}
	events chan event
	done   chan struct{}
	stop   chan struct{}
	stopMu sync.Once

	clients map[*client]bool
	active  *client

	// state is the terminal's state after the last sync, as sent in
	// frames.
	state state
	// The title, bells and attention requests are counted, so that each
	// client gets each one once.
	title                      string
	titleSeq, bellSeq, attnSeq uint64
	// imageGen is scr.ImageGen when bitmapIDs was last updated.
	imageGen  uint64
	bitmapIDs map[*screen.Bitmap]uint64
	nextID    uint64
	clipboard *wire.Clipboard

	start                   time.Time
	termDirty               bool
	dirtyAt, quietAt        time.Time
	inputAt                 time.Time
	passwordAt, passwordEnd time.Time
	animAt                  time.Time
}

// state is what a frame carries besides rows, title, bell and images.
type state struct {
	width, height        int
	cellW, cellH         int
	cursor               screen.Cursor
	defaultFG, defaultBG screen.Color
	passwordInput        bool
	mouseTracking        bool
	wheelSendsArrows     bool
	altScreen            bool
	hasSelection         bool
	autoscroll           int
}

// event is what the listener and the clients' readers hand to Run.
type event struct {
	c      *client
	m      wire.Msg
	attach bool
	gone   bool
}

// New starts the program; Run serves ln.
func New(ln net.Listener, opt Options) (*Daemon, error) {
	d := &Daemon{
		opt:       opt,
		ln:        ln,
		wake:      make(chan struct{}, 1),
		events:    make(chan event, 64),
		done:      make(chan struct{}),
		stop:      make(chan struct{}),
		clients:   map[*client]bool{},
		bitmapIDs: map[*screen.Bitmap]uint64{},
		start:     time.Now(),
	}
	so := opt.Session
	so.Cols, so.Rows = max(so.Cols, 1), max(so.Rows, 1)
	so.Wake = func() {
		select {
		case d.wake <- struct{}{}:
		default:
		}
	}
	d.cols, d.rows = so.Cols, so.Rows
	d.cellW, d.cellH = defaultCell[0], defaultCell[1]
	sess, err := session.Start(so)
	if err != nil {
		return nil, err
	}
	d.sess = sess
	if err := sess.Resize(d.cols, d.rows, d.cellW, d.cellH); err != nil {
		sess.Close()
		sess.Unlock()
		return nil, err
	}
	d.scr = screen.New(d.cols, d.rows)
	return d, nil
}

func (d *Daemon) logf(format string, args ...any) {
	if d.opt.Log != nil {
		fmt.Fprintf(d.opt.Log, format+"\n", args...)
	}
}

// Stop makes Run end the program (as closing a standalone window does)
// and return. It may be called from any goroutine, more than once.
func (d *Daemon) Stop() { d.stopMu.Do(func() { close(d.stop) }) }

// Run serves clients until the program exits or Stop is called. It closes the listener
// and every connection before it returns.
func (d *Daemon) Run() error {
	go d.accept()
	defer d.shutdown()
	for {
		wake, events, stop := d.wait()
		if stop {
			return nil
		}
		now := time.Now()
		input := false
		for _, ev := range events {
			if d.handle(ev, now) {
				input = true
			}
		}
		if wake {
			fed, exited := d.sess.TakeOutput()
			if fed {
				// The wake for the exit is lost when output was
				// pending: look again.
				_, exited = d.sess.TakeOutput()
			}
			if exited {
				// The clients see the last output before Exited.
				d.sync(now)
				for c := range d.clients {
					c.inFlight = false
					d.push(c)
				}
				return nil
			}
			if fed {
				if !d.termDirty {
					d.termDirty, d.dirtyAt = true, now
				}
				d.quietAt = now.Add(quiet)
				d.watchPassword(now)
			}
		}
		sync := input
		if d.termDirty && (now.Sub(d.inputAt) < inputEcho || !now.Before(d.quietAt) ||
			!now.Before(d.dirtyAt.Add(maxDelay))) {
			sync = true
		}
		if due(d.animAt, now) {
			d.animAt = time.Time{}
			sync = true
		}
		if due(d.passwordAt, now) {
			d.passwordAt = time.Time{}
			if now.Before(d.passwordEnd) {
				d.passwordAt = now.Add(passwordPoll)
			}
			sync = true // reads the mode
		}
		if sync {
			d.sync(now)
		}
		for c := range d.clients {
			d.push(c)
		}
	}
}

// wait waits, without the session's lock, for the wake from the
// reader, for client events, or for the next timer. It returns the
// events already queued with the first one.
func (d *Daemon) wait() (wake bool, events []event, stop bool) {
	var timer <-chan time.Time
	if next, ok := d.nextTimer(); ok {
		t := time.NewTimer(max(time.Until(next), 0))
		defer t.Stop()
		timer = t.C
	}
	d.sess.Unlock()
	defer d.sess.Lock()
	select {
	case <-d.wake:
		wake = true
	case ev := <-d.events:
		events = append(events, ev)
	case <-timer:
	case <-d.stop:
		return false, nil, true
	}
	for {
		select {
		case ev := <-d.events:
			events = append(events, ev)
		case <-d.wake:
			wake = true
		default:
			return wake, events, false
		}
	}
}

func due(t, now time.Time) bool { return !t.IsZero() && !now.Before(t) }

// nextTimer returns when Run must look again without an event.
func (d *Daemon) nextTimer() (time.Time, bool) {
	var next time.Time
	add := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if d.termDirty {
		add(d.quietAt)
		add(d.dirtyAt.Add(maxDelay))
	}
	add(d.animAt)
	add(d.passwordAt)
	return next, !next.IsZero()
}

// shutdown tells the clients that the program exited, ends the session
// and waits a little for the clients' writers to send it.
func (d *Daemon) shutdown() {
	close(d.done)
	d.ln.Close()
	exited := wire.Append(nil, &wire.Exited{})
	var writers []chan struct{}
	for c := range d.clients {
		c.q.push(exited)
		c.q.close()
		writers = append(writers, c.written)
	}
	d.sess.Close()
	d.sess.Unlock()
	deadline := time.After(time.Second)
	for _, w := range writers {
		select {
		case <-w:
		case <-deadline:
			return
		}
	}
}

// accept takes connections until the listener is closed.
func (d *Daemon) accept() {
	for {
		conn, err := d.ln.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				d.logf("accept: %v", err)
			}
			return
		}
		if err := checkPeer(conn); err != nil {
			d.logf("refused: %v", err)
			conn.Close()
			continue
		}
		go d.serve(conn)
	}
}

// serve reads a client's messages and hands them to Run.
func (d *Daemon) serve(conn net.Conn) {
	c := newClient(conn)
	go c.q.write(conn, c.written)
	c.q.push(wire.Append(nil, &wire.Hello{Protocol: wire.Protocol, Version: d.opt.Version}))
	r := wire.NewReader(bufio.NewReader(conn))
	m, err := r.Read()
	if err != nil {
		if !errors.Is(err, io.EOF) { // EOF: List looking
			d.logf("hello: %v", err)
		}
		c.q.close()
		return
	}
	if h, ok := m.(*wire.Hello); !ok || h.Protocol != wire.Protocol || h.Version != d.opt.Version {
		// The client sees the daemon's Hello and tells its user.
		d.logf("refused a client: %#v", m)
		c.q.close()
		return
	}
	if !d.send(event{c: c, attach: true}) {
		c.q.close()
		return
	}
	for {
		m, err := r.Read()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				d.logf("client: %v", err)
			}
			d.send(event{c: c, gone: true})
			return
		}
		if !d.send(event{c: c, m: m}) {
			return
		}
	}
}

// send hands an event to Run, unless Run has returned.
func (d *Daemon) send(ev event) bool {
	select {
	case d.events <- ev:
		return true
	case <-d.done:
		return false
	}
}

// geometry is the terminal's size in cells and pixels, for selection
// and mouse reports.
func (d *Daemon) geometry() vt.Geometry {
	return vt.Geometry{Cols: d.cols, Rows: d.rows, CellW: d.cellW, CellH: d.cellH,
		PixW: d.cols * d.cellW, PixH: d.rows * d.cellH}
}

// pixels turns a client's position in cells into the terminal's pixels.
func (d *Daemon) pixels(p wire.Pos) (x, y float64) {
	return p.X * float64(d.cellW), p.Y * float64(d.cellH)
}

// resize gives the terminal and the pty the size of the active client.
func (d *Daemon) resize(s wire.Size) {
	cols, rows := max(s.Cols, 1), max(s.Rows, 1)
	cellW, cellH := max(s.CellW, 1), max(s.CellH, 1)
	if cols == d.cols && rows == d.rows && cellW == d.cellW && cellH == d.cellH {
		return
	}
	if err := d.sess.Resize(cols, rows, cellW, cellH); err != nil {
		d.logf("resize: %v", err)
		return
	}
	d.cols, d.rows, d.cellW, d.cellH = cols, rows, cellW, cellH
}

// activate makes c the active client, whose size the terminal has.
func (d *Daemon) activate(c *client) {
	if d.active == c {
		return
	}
	d.active = c
	if c.hasSize {
		d.resize(c.size)
	}
}

// handle handles an event of a client and reports whether it may have
// changed the terminal (input), so that a frame follows at once.
func (d *Daemon) handle(ev event, now time.Time) bool {
	c := ev.c
	switch {
	case ev.attach:
		d.clients[c] = true
		if d.clipboard != nil {
			c.q.push(wire.Append(nil, d.clipboard))
		}
		return true // a snapshot from a fresh sync
	case ev.gone:
		delete(d.clients, c)
		c.q.close()
		if d.active == c {
			d.active = nil
		}
		return false
	case !d.clients[c]:
		return false
	}
	g := d.geometry()
	sent := false
	switch m := ev.m.(type) {
	case *wire.Size:
		c.size, c.hasSize = *m, true
		if d.active == nil {
			d.active = c
		}
		if d.active == c {
			d.resize(c.size)
		}
	case *wire.Key:
		d.activate(c)
		sent = d.sess.Key(vt.KeyEvent{Key: vt.Key(m.Key), Mods: vt.Mods(m.Mods),
			Release: m.Release, Repeat: m.Repeat, Text: m.Text, Unshifted: m.Unshifted})
	case *wire.Text:
		d.activate(c)
		if m.Text != "" {
			d.sess.Text(m.Text)
			sent = true
		}
	case *wire.Paste:
		d.activate(c)
		sent = d.sess.Paste(m.Text)
	case *wire.Arrows:
		sent = d.sess.Arrows(m.N)
	case *wire.Focus:
		d.sess.Focus(m.Focused)
	case *wire.Mouse:
		e := vt.MouseEvent{Action: vt.MouseAction(m.Action), Button: vt.MouseButton(m.Button),
			Mods: vt.Mods(m.Mods), AnyPressed: m.AnyPressed}
		if e.Action == vt.MousePress {
			d.activate(c)
			g = d.geometry()
		}
		e.X, e.Y = d.pixels(m.Pos)
		sent = d.sess.Mouse(e, g)
	case *wire.Scroll:
		d.sess.Scroll(m.Delta)
	case *wire.ScrollPrompt:
		d.sess.ScrollPrompt(m.N)
	case *wire.StatusSeen:
		d.sess.StatusSeen()
	case *wire.SelectPress:
		x, y := d.pixels(m.Pos)
		d.logErr("select", d.sess.SelectPress(x, y, time.Duration(m.Now), g))
	case *wire.SelectDrag:
		x, y := d.pixels(m.Pos)
		d.logErr("select", d.sess.SelectDrag(x, y, m.Rect, g))
	case *wire.SelectRelease:
		x, y := d.pixels(m.Pos)
		selected := false
		d.logErr("select", d.sess.SelectRelease(x, y, g, func(s bool) { selected = s }))
		c.q.push(wire.Append(nil, &wire.Selected{ID: m.ID, Selected: selected}))
	case *wire.AutoscrollTick:
		x, y := d.pixels(m.Pos)
		d.logErr("autoscroll", d.sess.AutoscrollTick(x, y, m.Rect, g, d.rows))
	case *wire.ClearSelection:
		d.sess.ClearSelection()
	case *wire.SelectionText:
		d.sess.SelectionText(func(text string, ok bool) {
			c.q.push(wire.Append(nil, &wire.Selection{ID: m.ID, Text: text, OK: ok}))
		})
		return false
	case *wire.LinkAt:
		// The daemon's screen is synced: the link is looked for in what
		// the clients were last sent, or newer.
		d.sess.LinkAt(d.scr, m.Col, m.Row, vt.LinkOptions{URL: m.URL, OSC8: m.OSC8},
			func(l link.Link, ok bool) {
				c.q.push(wire.Append(nil, &wire.Link{ID: m.ID, Link: l, OK: ok}))
			})
		return false
	case *wire.Ack:
		c.inFlight = false
		return false
	case *wire.Clipboard:
		d.clipboard = m
		b := wire.Append(nil, m)
		for o := range d.clients {
			if o != c {
				o.q.push(b)
			}
		}
		return false
	default:
		d.logf("unexpected message %T", m)
		return false
	}
	if sent {
		d.inputAt = now
		d.watchPassword(now)
	}
	return true
}

func (d *Daemon) logErr(what string, err error) {
	if err != nil {
		d.logf("%s: %v", what, err)
	}
}

// watchPassword reads the pty's mode at the next sync, and every
// passwordPoll until passwordWatch from now.
func (d *Daemon) watchPassword(now time.Time) {
	d.passwordEnd = now.Add(passwordWatch)
	if d.passwordAt.IsZero() {
		d.passwordAt = now.Add(passwordPoll)
	}
}

// sync copies the terminal into the daemon's screen and records which
// rows each client has not been sent yet.
func (d *Daemon) sync(now time.Time) {
	d.termDirty = false
	d.animate(now)
	if _, err := d.sess.Sync(d.scr); err != nil {
		d.logf("sync: %v", err)
		return
	}
	rows := d.scr.TakeDirty()
	for c := range d.clients {
		c.markDirty(rows, d.scr.Height)
	}
	if t, ok := d.sess.TakeTitle(); ok {
		d.title = t
		d.titleSeq++
	}
	if d.sess.TakeBell() {
		d.bellSeq++
	}
	if d.sess.TakeAttention() {
		d.attnSeq++
	}
	// A notification goes to every client: those that have a desktop and
	// are not focused show it. Without a client it is lost, as a bell.
	if n, ok := d.sess.TakeNotification(); ok {
		b := wire.Append(nil, &wire.Notification{Title: n.Title, Body: n.Body})
		for c := range d.clients {
			c.q.push(b)
		}
	}
	// What the program copied (OSC 52) goes to every client.
	if text, primary, ok := d.sess.TakeClipboard(); ok {
		d.clipboard = &wire.Clipboard{Text: text, Primary: primary}
		b := wire.Append(nil, d.clipboard)
		for c := range d.clients {
			c.q.push(b)
		}
	}
	d.scr.PasswordInput = d.sess.PasswordInput()
	if d.scr.ImageGen != d.imageGen {
		d.imageGen = d.scr.ImageGen
		d.updateBitmapIDs()
	}
	d.state = state{
		width: d.scr.Width, height: d.scr.Height,
		cellW: d.cellW, cellH: d.cellH,
		cursor:    d.scr.Cursor,
		defaultFG: d.scr.DefaultFG, defaultBG: d.scr.DefaultBG,
		passwordInput:    d.scr.PasswordInput,
		mouseTracking:    d.sess.MouseTracking(),
		wheelSendsArrows: d.sess.WheelSendsArrows(),
		altScreen:        d.sess.AltScreen(),
		hasSelection:     d.sess.HasSelection(),
		autoscroll:       d.sess.Autoscroll(),
	}
}

// animate moves animated images to their current frame and sets the
// timer for the next one.
func (d *Daemon) animate(now time.Time) {
	next, ok := d.sess.Animate(now.Sub(d.start))
	if !ok {
		d.animAt = time.Time{}
		return
	}
	d.animAt = d.start.Add(next)
	if soon := now.Add(minFrameInterval); d.animAt.Before(soon) {
		d.animAt = soon
	}
}

// updateBitmapIDs gives an id to each bitmap on screen, keeping the ids
// of bitmaps already known and forgetting the others.
func (d *Daemon) updateBitmapIDs() {
	ids := make(map[*screen.Bitmap]uint64, len(d.scr.Images))
	for _, im := range d.scr.Images {
		if _, ok := ids[im.Bitmap]; ok {
			continue
		}
		id, ok := d.bitmapIDs[im.Bitmap]
		if !ok {
			d.nextID++
			id = d.nextID
		}
		ids[im.Bitmap] = id
	}
	d.bitmapIDs = ids
}

// push sends c a frame, if it has acknowledged the last one and
// anything changed since.
func (d *Daemon) push(c *client) {
	if c.inFlight {
		return
	}
	first := !c.attached
	if first {
		c.attached = true
		c.dirty = nil
		c.markDirty(nil, d.scr.Height)
	}
	s := d.state
	f := wire.Frame{
		Full:  first,
		Width: s.width, Height: s.height,
		CellW: d.cellW, CellH: d.cellH,
		Cursor:    s.cursor,
		DefaultFG: s.defaultFG, DefaultBG: s.defaultBG,
		PasswordInput:    s.passwordInput,
		MouseTracking:    s.mouseTracking,
		WheelSendsArrows: s.wheelSendsArrows,
		AltScreen:        s.altScreen,
		HasSelection:     s.hasSelection,
		Autoscroll:       s.autoscroll,
	}
	for r, dirty := range c.dirty {
		if dirty {
			f.Lines = append(f.Lines, wire.Line{Row: r, Cells: d.scr.Row(r)})
			c.dirty[r] = false
		}
	}
	if c.titleSeq != d.titleSeq {
		c.titleSeq = d.titleSeq
		f.Title, f.HasTitle = d.title, true
	}
	if c.bellSeq != d.bellSeq {
		c.bellSeq, f.Bell = d.bellSeq, true
	}
	if c.attnSeq != d.attnSeq {
		c.attnSeq, f.Attention = d.attnSeq, true
	}
	if first || c.imageGen != d.imageGen {
		c.imageGen = d.imageGen
		f.HasImages = true
		have := make(map[uint64]bool, len(d.scr.Images))
		for _, im := range d.scr.Images {
			id := d.bitmapIDs[im.Bitmap]
			if !have[id] && !c.bitmaps[id] {
				b := im.Bitmap
				c.q.push(wire.Append(nil, &wire.Bitmap{ID: id, W: b.W, H: b.H, Pix: b.Pix}))
			}
			have[id] = true
			f.Images = append(f.Images, wire.PlacementOf(im, id))
		}
		c.bitmaps = have
	}
	if !first && len(f.Lines) == 0 && s == c.sent && !f.HasTitle && !f.Bell &&
		!f.Attention && !f.HasImages {
		return
	}
	c.sent = s
	c.q.push(wire.Append(nil, &f))
	c.inFlight = true
}
