// Package pace holds when things happen in time, for the two loops that
// turn a terminal into frames: the UI's (package ui) and the session
// daemon's (package daemon), which must behave alike.
package pace

import "time"

// Frame coalescing, as in ng: after output arrives, wait until the
// program has been quiet for Quiet before showing it, but never longer
// than MaxDelay (one 60 Hz frame), so that one change written in several
// pieces is shown once.
const (
	Quiet    = 4 * time.Millisecond
	MaxDelay = 16 * time.Millisecond
	// InputEcho is how long after input output is taken as its answer
	// and shown without coalescing.
	InputEcho = 50 * time.Millisecond
)

// minFrameInterval is the shortest time between two animation frames
// (libghostty asks for no less than a display refresh, 8 ms at 120 Hz).
const minFrameInterval = 8 * time.Millisecond

// AnimationFrame is when to show the animation frame that is due at next:
// then, but at least minFrameInterval from now.
func AnimationFrame(next, now time.Time) time.Time {
	if soon := now.Add(minFrameInterval); next.Before(soon) {
		return soon
	}
	return next
}

// Due reports whether the timer t is set and has expired.
func Due(t, now time.Time) bool { return !t.IsZero() && !now.Before(t) }

// Earliest returns the first of the timers that are set, or the zero
// time if none is.
func Earliest(timers ...time.Time) time.Time {
	var next time.Time
	for _, t := range timers {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	return next
}

// passwordPoll is how often the pty's mode is read while watching for
// password input (Ghostty reads it every 200 ms, all the time).
const passwordPoll = 200 * time.Millisecond

// passwordWatch is how long after the last output or input the pty's
// mode is still read. A program changes the mode around its output (the
// prompt) or the user's input (the Enter that ends the password), so an
// idle terminal need not wake up for it.
const passwordWatch = 2 * time.Second

// PasswordWatch times the reads of the pty's mode that look for password
// input. The zero value is not watching.
type PasswordWatch struct {
	at    time.Time // the next read; zero for none
	until time.Time
}

// Start watches for a while from now; it is called on output and input.
func (w *PasswordWatch) Start(now time.Time) {
	w.until = now.Add(passwordWatch)
	if w.at.IsZero() {
		w.at = now.Add(passwordPoll)
	}
}

// Next is when the mode must be read again, or the zero time.
func (w *PasswordWatch) Next() time.Time { return w.at }

// Due reports whether the mode must be read now, and sets the timer for
// the next read.
func (w *PasswordWatch) Due(now time.Time) bool {
	if !Due(w.at, now) {
		return false
	}
	w.at = time.Time{}
	if now.Before(w.until) {
		w.at = now.Add(passwordPoll)
	}
	return true
}
