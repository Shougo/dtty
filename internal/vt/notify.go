package vt

import (
	"time"

	ghostty "go.mitchellh.com/libghostty"
)

// Notification is a desktop notification a program asked for.
type Notification struct {
	Title, Body string
}

// Limits on notifications, as in Ghostty.
const (
	notifyInterval     = time.Second
	notifySameInterval = 5 * time.Second
)

// notifyLimit drops notifications that come too fast: more than one per
// notifyInterval, or the same again within notifySameInterval.
type notifyLimit struct {
	last Notification
	at   time.Time
}

func (l *notifyLimit) allow(n Notification, now time.Time) bool {
	if !l.at.IsZero() {
		d := now.Sub(l.at)
		if d < notifyInterval || n == l.last && d < notifySameInterval {
			return false
		}
	}
	l.last, l.at = n, now
	return true
}

// desktopNotification takes a notification request: OSC 9 (only a body)
// or OSC 777;notify (a title and a body).
func (vt *Terminal) desktopNotification(_ *ghostty.Terminal, r ghostty.TerminalDesktopNotification) {
	n := Notification{Title: r.Title, Body: r.Body}
	if n == (Notification{}) || !vt.notifyLimit.allow(n, time.Now()) {
		return
	}
	vt.notification = &n
}

// TakeNotification returns the last notification a program asked for
// since the last call. One without a title gets the title the program
// set for the window.
func (vt *Terminal) TakeNotification() (Notification, bool) {
	if vt.notification == nil {
		return Notification{}, false
	}
	n := *vt.notification
	vt.notification = nil
	if n.Title == "" {
		n.Title = vt.programTitle()
	}
	return n, true
}
