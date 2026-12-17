package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/session"
	"github.com/Shougo/dtty/internal/vt"
)

// Terminal is what the UI asks of the program and its terminal. It is
// the seam for sessions shared through a daemon (docs/vt-design.md,
// 4.5 and 4.6): every call has a shape that works across a socket.
// Input is a command with no answer beyond whether anything was sent;
// state comes with Sync; questions are answered through a function
// called later on the UI's goroutine (at once in this process).
//
// Calls are made with the lock held, except TakeOutput.
type Terminal interface {
	// Lock and Unlock guard the terminal against the goroutine that
	// feeds it the program's output.
	Lock()
	Unlock()
	// Close ends the program and the terminal; the lock stays held.
	Close()
	// TakeOutput reports whether output was fed since the last call,
	// and whether the program has exited.
	TakeOutput() (fed, exited bool)
	// Sync copies the terminal's state into s and reports whether
	// anything changed.
	Sync(s *screen.Screen) (bool, error)
	// Animate moves animated images to their frame at now and returns
	// when the next frame is due.
	Animate(now time.Duration) (next time.Duration, ok bool)
	TakeTitle() (string, bool)
	TakeBell() bool
	TakeAttention() bool
	// PasswordInput reports whether the program seems to read a
	// password.
	PasswordInput() bool
	// Resize sets the grid size and the cell size in pixels.
	Resize(cols, rows, cellW, cellH int) error

	// Key sends a key press or release as the program's modes ask,
	// scrolling to the bottom first, and reports whether it sent
	// anything.
	Key(e vt.KeyEvent) bool
	// Text sends text as typed (from an input method).
	Text(text string)
	// Paste sends pasted text, bracketed if the program asked for it.
	Paste(text string) bool
	// Arrows sends n up (negative) or down arrow keys.
	Arrows(n int) bool
	// Focus reports a focus change, if the program asked for it.
	Focus(focused bool)
	// Mouse reports a mouse event, if the program asked for it.
	Mouse(e vt.MouseEvent, g vt.Geometry) bool
	Scroll(delta int)
	StatusSeen()

	// Flags read while handling input.
	MouseTracking() bool
	WheelSendsArrows() bool
	HasSelection() bool
	// Autoscroll is -1 or 1 while a selection drag is past the top or
	// bottom edge, else 0.
	Autoscroll() int

	SelectPress(x, y float64, now time.Duration, g vt.Geometry) error
	SelectDrag(x, y float64, rect bool, g vt.Geometry) error
	// SelectRelease ends a selection gesture; done learns whether it
	// selected something.
	SelectRelease(x, y float64, g vt.Geometry, done func(selected bool)) error
	AutoscrollTick(x, y float64, rect bool, g vt.Geometry, rows int) error
	ClearSelection()
	// SelectionText hands the selected text to done.
	SelectionText(done func(text string, ok bool))
	// LinkAt hands the link at (col, row) of s to done.
	LinkAt(s *screen.Screen, col, row int, opt vt.LinkOptions, done func(l link.Link, ok bool))
}

// local is the Terminal of a program run by this process: a
// session.Session and its vt.Terminal, called directly.
type local struct {
	s *session.Session
	t *vt.Terminal
}

func newLocal(s *session.Session) *local { return &local{s: s, t: s.Term()} }

func (l *local) Lock()                               { l.s.Lock() }
func (l *local) Unlock()                             { l.s.Unlock() }
func (l *local) Close()                              { l.s.Close() }
func (l *local) TakeOutput() (bool, bool)            { return l.s.TakeOutput() }
func (l *local) Sync(s *screen.Screen) (bool, error) { return l.t.Sync(s) }
func (l *local) Animate(now time.Duration) (time.Duration, bool) {
	return l.t.Animate(now)
}
func (l *local) TakeTitle() (string, bool) { return l.t.TakeTitle() }
func (l *local) TakeBell() bool            { return l.t.TakeBell() }
func (l *local) TakeAttention() bool       { return l.t.TakeAttention() }
func (l *local) PasswordInput() bool       { return l.s.PasswordInput() }
func (l *local) Resize(cols, rows, cellW, cellH int) error {
	return l.s.Resize(cols, rows, cellW, cellH)
}

// send writes b to the program, after scrolling to the bottom when
// scroll is set, and reports whether there was anything to send.
func (l *local) send(b []byte, err error, scroll bool) bool {
	if err != nil || len(b) == 0 {
		return false
	}
	if scroll {
		l.t.ScrollToBottom()
	}
	l.s.Send(b)
	return true
}

func (l *local) Key(e vt.KeyEvent) bool {
	b, err := l.t.EncodeKey(e)
	return l.send(b, err, !e.Release)
}

func (l *local) Text(text string) { l.send([]byte(text), nil, true) }

func (l *local) Paste(text string) bool {
	b, err := l.t.EncodePaste([]byte(text))
	return l.send(b, err, true)
}

func (l *local) Arrows(n int) bool {
	b, err := l.t.EncodeArrows(n)
	return l.send(b, err, true)
}

func (l *local) Focus(focused bool) {
	b, err := l.t.EncodeFocus(focused)
	l.send(b, err, false)
}

func (l *local) Mouse(e vt.MouseEvent, g vt.Geometry) bool {
	b, err := l.t.EncodeMouse(e, g)
	return l.send(b, err, false)
}

func (l *local) Scroll(delta int)       { l.t.Scroll(delta) }
func (l *local) StatusSeen()            { l.t.StatusSeen() }
func (l *local) MouseTracking() bool    { return l.t.MouseTracking() }
func (l *local) WheelSendsArrows() bool { return l.t.WheelSendsArrows() }
func (l *local) HasSelection() bool     { return l.t.HasSelection() }
func (l *local) Autoscroll() int        { return l.t.Autoscroll() }

func (l *local) SelectPress(x, y float64, now time.Duration, g vt.Geometry) error {
	return l.t.SelectPress(x, y, now, g)
}

func (l *local) SelectDrag(x, y float64, rect bool, g vt.Geometry) error {
	return l.t.SelectDrag(x, y, rect, g)
}

func (l *local) SelectRelease(x, y float64, g vt.Geometry, done func(bool)) error {
	selected, err := l.t.SelectRelease(x, y, g)
	done(selected)
	return err
}

func (l *local) AutoscrollTick(x, y float64, rect bool, g vt.Geometry, rows int) error {
	return l.t.AutoscrollTick(x, y, rect, g, rows)
}

func (l *local) ClearSelection() { l.t.ClearSelection() }

func (l *local) SelectionText(done func(string, bool)) {
	text, ok, err := l.t.SelectionText()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty: copy:", err)
		ok = false
	}
	done(text, ok)
}

func (l *local) LinkAt(s *screen.Screen, col, row int, opt vt.LinkOptions, done func(link.Link, bool)) {
	done(l.t.LinkAt(s, col, row, opt))
}
