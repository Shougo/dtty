package session

import (
	"fmt"
	"os"
	"time"

	"github.com/Shougo/dtty/internal/link"
	"github.com/Shougo/dtty/internal/screen"
	"github.com/Shougo/dtty/internal/vt"
)

// The methods below make a Session the terminal of the UI (ui.Terminal)
// and what the session daemon calls for its clients' input. They must
// be called with the lock held.

func (s *Session) Sync(scr *screen.Screen) (bool, error) { return s.term.Sync(scr) }
func (s *Session) Animate(now time.Duration) (time.Duration, bool) {
	return s.term.Animate(now)
}
func (s *Session) TakeTitle() (string, bool) { return s.term.TakeTitle() }
func (s *Session) TakeBell() bool            { return s.term.TakeBell() }
func (s *Session) TakeAttention() bool       { return s.term.TakeAttention() }

func (s *Session) TakeNotification() (vt.Notification, bool) {
	return s.term.TakeNotification()
}

// TakeClipboard returns what the program wrote with OSC 52.
func (s *Session) TakeClipboard() (string, bool, bool) { return s.term.TakeClipboardWrite() }

// send writes b to the program, after scrolling to the bottom when
// scroll is set, and reports whether there was anything to send.
func (s *Session) send(b []byte, err error, scroll bool) bool {
	if err != nil || len(b) == 0 {
		return false
	}
	if scroll {
		s.term.ScrollToBottom()
	}
	s.Send(b)
	return true
}

func (s *Session) Key(e vt.KeyEvent) bool {
	b, err := s.term.EncodeKey(e)
	return s.send(b, err, !e.Release)
}

func (s *Session) Text(text string) { s.send([]byte(text), nil, true) }

func (s *Session) Paste(text string) bool {
	b, err := s.term.EncodePaste([]byte(text))
	return s.send(b, err, true)
}

func (s *Session) Arrows(n int) bool {
	b, err := s.term.EncodeArrows(n)
	return s.send(b, err, true)
}

func (s *Session) Focus(focused bool) {
	b, err := s.term.EncodeFocus(focused)
	s.send(b, err, false)
}

func (s *Session) Mouse(e vt.MouseEvent, g vt.Geometry) bool {
	b, err := s.term.EncodeMouse(e, g)
	return s.send(b, err, false)
}

func (s *Session) Scroll(delta int)       { s.term.Scroll(delta) }
func (s *Session) ScrollPrompt(n int)     { s.term.ScrollPrompt(n) }
func (s *Session) AltScreen() bool        { return s.term.AltScreen() }
func (s *Session) StatusSeen()            { s.term.StatusSeen() }
func (s *Session) MouseTracking() bool    { return s.term.MouseTracking() }
func (s *Session) WheelSendsArrows() bool { return s.term.WheelSendsArrows() }
func (s *Session) HasSelection() bool     { return s.term.HasSelection() }
func (s *Session) Autoscroll() int        { return s.term.Autoscroll() }

func (s *Session) SelectPress(x, y float64, now time.Duration, g vt.Geometry) error {
	return s.term.SelectPress(x, y, now, g)
}

func (s *Session) SelectDrag(x, y float64, rect bool, g vt.Geometry) error {
	return s.term.SelectDrag(x, y, rect, g)
}

func (s *Session) SelectRelease(x, y float64, g vt.Geometry, done func(bool)) error {
	selected, err := s.term.SelectRelease(x, y, g)
	done(selected)
	return err
}

func (s *Session) AutoscrollTick(x, y float64, rect bool, g vt.Geometry, rows int) error {
	return s.term.AutoscrollTick(x, y, rect, g, rows)
}

func (s *Session) ClearSelection() { s.term.ClearSelection() }

func (s *Session) SelectionText(done func(string, bool)) {
	text, ok, err := s.term.SelectionText()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dtty: copy:", err)
		ok = false
	}
	done(text, ok)
}

func (s *Session) LinkAt(scr *screen.Screen, col, row int, opt vt.LinkOptions, done func(link.Link, bool)) {
	done(s.term.LinkAt(scr, col, row, opt))
}
