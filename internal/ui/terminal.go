package ui

import (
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
	// TakeNotification returns a desktop notification the program asked
	// for (OSC 9, OSC 777), once.
	TakeNotification() (vt.Notification, bool)
	// TakeClipboard returns text to put in the clipboard, or in the
	// primary selection, once: what the program wrote with OSC 52, or
	// what another client of the same session copied (decision 11).
	TakeClipboard() (text string, primary, ok bool)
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
	// ScrollPrompt moves the viewport by n shell prompts (negative: up).
	ScrollPrompt(n int)
	StatusSeen()

	// Flags read while handling input.

	// AltScreen is true while a full-screen program runs.
	AltScreen() bool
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

// A session.Session is the Terminal of a program run by this process.
var _ Terminal = (*session.Session)(nil)
