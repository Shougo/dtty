package ui

import (
	"bufio"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/vt"
	"github.com/Shougo/dtty/internal/wire"
)

// remote is the Terminal of a program run by a session daemon
// (docs/vt-design.md, 4.6): input goes to the socket as commands, and
// the frames the daemon pushes are applied to the UI's screen in Sync.
// The flags read while handling input are those of the last frame.
//
// Answers to questions (SelectRelease, SelectionText) come later: their
// functions run in the Sync after the answer arrives, on the UI's
// goroutine. LinkAt is answered from the last answer for the same cell
// while no frame came since, else it asks and answers nothing: the
// answer's arrival makes the UI sync, which looks for the link again.
type remote struct {
	// mu is the UI's lock. The reader does not take it: it only queues
	// what arrives (under in.mu) and wakes the UI.
	mu   sync.Mutex
	conn net.Conn
	wake func()

	in struct {
		sync.Mutex
		frames  []*wire.Frame
		bitmaps map[uint64]*screen.Bitmap
		replies []wire.Msg
		clip    *wire.Clipboard
		note    *wire.Notification
		fed     bool
		exited  bool
	}

	// The state of the last frame applied.
	mouseTracking    bool
	wheelSendsArrows bool
	altScreen        bool
	hasSelection     bool
	autoscroll       int
	passwordInput    bool
	title            string
	titleNew         bool
	bell, attention  bool
	gen              uint64 // frames applied
	clip             *wire.Clipboard

	// grid is the terminal as the daemon sends it, at the active
	// client's size; the UI's screen shows a view of it (view.go).
	grid           *screen.Screen
	gridCW, gridCH int
	v              view
	vs             viewSize
	nextID         uint32
	selected       map[uint32]func(bool)
	selection      map[uint32]func(string, bool)
	link           struct {
		key   linkKey
		id    uint32
		asked bool // id asked for key, not answered yet
		known bool // l, ok answer key
		l     link.Link
		ok    bool
	}
}

type linkKey struct {
	col, row int
	opt      vt.LinkOptions
	gen      uint64
}

// dialRemote greets the daemon on conn: both send Hello, and a daemon
// of another build is refused.
func dialRemote(conn net.Conn, version string, wake func()) (*remote, error) {
	r := &remote{conn: conn, wake: wake, grid: screen.New(1, 1),
		selected: map[uint32]func(bool){}, selection: map[uint32]func(string, bool){}}
	r.in.bitmaps = map[uint64]*screen.Bitmap{}
	if err := wire.Write(conn, &wire.Hello{Protocol: wire.Protocol, Version: version}); err != nil {
		return nil, err
	}
	br := wire.NewReader(bufio.NewReader(conn))
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	m, err := br.Read()
	conn.SetReadDeadline(time.Time{})
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	h, ok := m.(*wire.Hello)
	if !ok {
		return nil, fmt.Errorf("session: got %T before hello", m)
	}
	if h.Protocol != wire.Protocol || h.Version != version {
		return nil, fmt.Errorf("the session runs another build of dtty (%s; this is %s): end its program and start it again", h.Version, version)
	}
	r.mu.Lock() // held by the UI, as session.Start returns
	go r.read(br)
	return r, nil
}

// read queues what the daemon sends and wakes the UI, until the
// connection ends.
func (r *remote) read(br *wire.Reader) {
	for {
		m, err := br.Read()
		r.in.Lock()
		if err != nil {
			r.in.exited = true
			r.in.Unlock()
			r.wake()
			return
		}
		exited := false
		switch m := m.(type) {
		case *wire.Bitmap:
			r.in.bitmaps[m.ID] = &screen.Bitmap{W: m.W, H: m.H, Pix: m.Pix}
		case *wire.Frame:
			r.in.frames = append(r.in.frames, m)
		case *wire.Clipboard:
			r.in.clip = m
		case *wire.Notification:
			r.in.note = m
		case *wire.Exited:
			r.in.exited, exited = true, true
		case *wire.Selected, *wire.Selection, *wire.Link:
			r.in.replies = append(r.in.replies, m)
		}
		wake := !r.in.fed || exited
		r.in.fed = true
		r.in.Unlock()
		if exited {
			r.conn.Close()
		}
		if wake {
			// The exit always wakes: one wake for output still pending
			// would hide it (the UI reads exited only when nothing was
			// fed).
			r.wake()
		}
		if exited {
			return
		}
	}
}

// send writes a message. An error means the daemon went away, which
// the reader notices.
func (r *remote) send(m wire.Msg) { wire.Write(r.conn, m) }

func (r *remote) Lock()   { r.mu.Lock() }
func (r *remote) Unlock() { r.mu.Unlock() }

// Close detaches: the program goes on (decision 10).
func (r *remote) Close() { r.conn.Close() }

func (r *remote) TakeOutput() (fed, exited bool) {
	r.in.Lock()
	defer r.in.Unlock()
	if r.in.fed {
		r.in.fed = false
		return true, false
	}
	return false, r.in.exited
}

func (r *remote) Sync(s *screen.Screen) (bool, error) {
	r.in.Lock()
	frames, replies, bitmaps, clip := r.in.frames, r.in.replies, r.in.bitmaps, r.in.clip
	r.in.frames, r.in.replies, r.in.clip = nil, nil, nil
	r.in.Unlock()
	if clip != nil {
		r.clip = clip
	}
	for _, f := range frames {
		if err := wire.Apply(r.grid, f, bitmaps); err != nil {
			r.conn.Close()
			return false, err
		}
		r.gen++
		r.gridCW, r.gridCH = f.CellW, f.CellH
		r.mouseTracking, r.wheelSendsArrows = f.MouseTracking, f.WheelSendsArrows
		r.altScreen = f.AltScreen
		r.hasSelection, r.autoscroll = f.HasSelection, f.Autoscroll
		r.passwordInput = f.PasswordInput
		if f.HasTitle {
			r.title, r.titleNew = f.Title, true
		}
		r.bell = r.bell || f.Bell
		r.attention = r.attention || f.Attention
		if f.HasImages {
			r.dropBitmaps(r.grid)
		}
	}
	if len(frames) > 0 {
		r.send(&wire.Ack{})
	}
	changed := r.v.update(s, r.grid, r.vs, r.gridCW, r.gridCH)
	for _, m := range replies {
		r.answer(m)
	}
	return changed, nil
}

// dropBitmaps forgets the bitmaps no image uses. The daemon sends the
// bitmaps of a frame before it and the next frame only after the Ack,
// so none queued is for a frame not applied yet.
func (r *remote) dropBitmaps(s *screen.Screen) {
	used := make(map[*screen.Bitmap]bool, len(s.Images))
	for _, im := range s.Images {
		used[im.Bitmap] = true
	}
	r.in.Lock()
	for id, b := range r.in.bitmaps {
		if !used[b] {
			delete(r.in.bitmaps, id)
		}
	}
	r.in.Unlock()
}

// answer runs what waits for an answer.
func (r *remote) answer(m wire.Msg) {
	switch m := m.(type) {
	case *wire.Selected:
		if done, ok := r.selected[m.ID]; ok {
			delete(r.selected, m.ID)
			done(m.Selected)
		}
	case *wire.Selection:
		if done, ok := r.selection[m.ID]; ok {
			delete(r.selection, m.ID)
			if m.OK && m.Text != "" {
				// The daemon keeps the last copy for the other clients
				// (decision 11).
				r.send(&wire.Clipboard{Text: m.Text})
			}
			done(m.Text, m.OK)
		}
	case *wire.Link:
		if r.link.asked && r.link.id == m.ID {
			r.link.asked, r.link.known = false, true
			r.link.l, r.link.ok = m.Link, m.OK
		}
	}
}

func (r *remote) id() uint32 {
	r.nextID++
	return r.nextID
}

func (r *remote) Animate(time.Duration) (time.Duration, bool) { return 0, false } // in the daemon

func (r *remote) TakeTitle() (string, bool) {
	t, ok := r.title, r.titleNew
	r.titleNew = false
	return t, ok
}

func (r *remote) TakeBell() bool {
	b := r.bell
	r.bell = false
	return b
}

func (r *remote) TakeAttention() bool {
	a := r.attention
	r.attention = false
	return a
}

// TakeNotification does not wait for a Sync: the last one may arrive
// with the exit of the program, after which there is none.
func (r *remote) TakeNotification() (vt.Notification, bool) {
	r.in.Lock()
	defer r.in.Unlock()
	n := r.in.note
	if n == nil {
		return vt.Notification{}, false
	}
	r.in.note = nil
	return vt.Notification{Title: n.Title, Body: n.Body}, true
}

func (r *remote) TakeClipboard() (string, bool, bool) {
	if r.clip == nil {
		return "", false, false
	}
	c := r.clip
	r.clip = nil
	return c.Text, c.Primary, true
}

func (r *remote) PasswordInput() bool { return r.passwordInput }

// Resize sends the client's size, which the terminal takes if this
// client is active, and shows the grid at the new size at once (the
// next Sync), whether or not a frame follows.
func (r *remote) Resize(cols, rows, cellW, cellH int) error {
	r.vs = viewSize{cols, rows, cellW, cellH}
	r.send(&wire.Size{Cols: cols, Rows: rows, CellW: cellW, CellH: cellH})
	r.in.Lock()
	wake := !r.in.fed
	r.in.fed = true
	r.in.Unlock()
	if wake {
		r.wake()
	}
	return nil
}

// pos turns a pixel position of this client into cells of the grid.
func (r *remote) pos(x, y float64, g vt.Geometry) wire.Pos {
	cw, ch := max(g.CellW, 1), max(g.CellH, 1)
	return wire.Pos{X: x / float64(cw), Y: y/float64(ch) + float64(r.v.off)}
}

func (r *remote) Key(e vt.KeyEvent) bool {
	r.send(&wire.Key{Key: int(e.Key), Mods: uint16(e.Mods), Release: e.Release,
		Repeat: e.Repeat, Text: e.Text, Unshifted: e.Unshifted})
	// Whether the daemon sent anything is not known here: a modifier
	// alone usually sends nothing, other presses something.
	return !e.Release && !modifierKey[e.Key]
}

func (r *remote) Text(text string) { r.send(&wire.Text{Text: text}) }

func (r *remote) Paste(text string) bool {
	if text == "" {
		return false
	}
	r.send(&wire.Paste{Text: text})
	return true
}

func (r *remote) Arrows(n int) bool {
	if n == 0 {
		return false
	}
	r.send(&wire.Arrows{N: n})
	return true
}

func (r *remote) Focus(focused bool) { r.send(&wire.Focus{Focused: focused}) }

func (r *remote) Mouse(e vt.MouseEvent, g vt.Geometry) bool {
	r.send(&wire.Mouse{Action: int(e.Action), Button: int(e.Button), Mods: uint16(e.Mods),
		Pos: r.pos(e.X, e.Y, g), AnyPressed: e.AnyPressed})
	return r.mouseTracking
}

func (r *remote) Scroll(delta int)       { r.send(&wire.Scroll{Delta: delta}) }
func (r *remote) ScrollPrompt(n int)     { r.send(&wire.ScrollPrompt{N: n}) }
func (r *remote) AltScreen() bool        { return r.altScreen }
func (r *remote) StatusSeen()            { r.send(&wire.StatusSeen{}) }
func (r *remote) MouseTracking() bool    { return r.mouseTracking }
func (r *remote) WheelSendsArrows() bool { return r.wheelSendsArrows }
func (r *remote) HasSelection() bool     { return r.hasSelection }
func (r *remote) Autoscroll() int        { return r.autoscroll }

func (r *remote) SelectPress(x, y float64, now time.Duration, g vt.Geometry) error {
	r.send(&wire.SelectPress{Pos: r.pos(x, y, g), Now: int64(now)})
	return nil
}

func (r *remote) SelectDrag(x, y float64, rect bool, g vt.Geometry) error {
	r.send(&wire.SelectDrag{Pos: r.pos(x, y, g), Rect: rect})
	return nil
}

func (r *remote) SelectRelease(x, y float64, g vt.Geometry, done func(bool)) error {
	id := r.id()
	r.selected[id] = done
	r.send(&wire.SelectRelease{ID: id, Pos: r.pos(x, y, g)})
	return nil
}

func (r *remote) AutoscrollTick(x, y float64, rect bool, g vt.Geometry, rows int) error {
	r.send(&wire.AutoscrollTick{Pos: r.pos(x, y, g), Rect: rect, Rows: rows})
	return nil
}

func (r *remote) ClearSelection() { r.send(&wire.ClearSelection{}) }

func (r *remote) SelectionText(done func(string, bool)) {
	id := r.id()
	r.selection[id] = done
	r.send(&wire.SelectionText{ID: id})
}

func (r *remote) LinkAt(_ *screen.Screen, col, row int, opt vt.LinkOptions, done func(link.Link, bool)) {
	row = r.v.gridRow(row)
	key := linkKey{col, row, opt, r.gen}
	if (r.link.asked || r.link.known) && r.link.key == key {
		if r.link.known {
			done(r.viewLink(r.link.l), r.link.ok)
		}
		return // asked already
	}
	r.link.key, r.link.known, r.link.asked = key, false, true
	r.link.id = r.id()
	r.send(&wire.LinkAt{ID: r.link.id, Col: col, Row: row, URL: opt.URL, OSC8: opt.OSC8})
}

// viewLink moves a link's spans from grid rows to the rows shown,
// leaving out those not shown.
func (r *remote) viewLink(l link.Link) link.Link {
	out := link.Link{URL: l.URL}
	for _, sp := range l.Spans {
		sp.Row -= r.v.off
		if sp.Row >= 0 && sp.Row < r.vs.rows || r.vs.rows < 1 {
			out.Spans = append(out.Spans, sp)
		}
	}
	return out
}
