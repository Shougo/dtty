package ui

import (
	"time"

	"github.com/Shougo/dtty/internal/pace"
)

// The UI's timers: repaints after a size change, cursor blinking, the
// watch for password input, animated images, and the timers that other
// files set (selection autoscroll in mouse.go, the toast).

// RefreshAfterResize repaints the whole window again a few frames after
// it is shown or its size changes. ng needed this on ntw (Wayland,
// OpenGL): frames presented within about 10 ms of the first configure
// missed their lower part. Repainting at 16, 33 and 50 ms costs three
// repaints per size change.
func (u *UI) RefreshAfterResize() {
	now := time.Now()
	u.refreshAt = append(u.refreshAt[:0], now.Add(16*time.Millisecond),
		now.Add(33*time.Millisecond), now.Add(50*time.Millisecond))
}

// timers runs what is due: repaints after a size change (see
// RefreshAfterResize), selection autoscroll, cursor blinking, the
// frames of animated images and the end of a toast.
func (u *UI) timers() {
	now := time.Now()
	present := false
	if len(u.refreshAt) > 0 && !now.Before(u.refreshAt[0]) {
		for len(u.refreshAt) > 0 && !now.Before(u.refreshAt[0]) {
			u.refreshAt = u.refreshAt[1:]
		}
		u.scr.MarkAllDirty()
		u.p.PaintDirty()
		present = true
	}
	if pace.Due(u.mouse.autoscrollAt, now) {
		u.autoscroll()
		present = true
	}
	if pace.Due(u.blinkAt, now) {
		u.blinkOff = !u.blinkOff
		u.blinkAt = now.Add(cursorBlinkInterval)
		present = true
	}
	if u.password.Due(now) && u.checkPassword() {
		present = true
	}
	if pace.Due(u.animAt, now) {
		u.animAt = time.Time{}
		u.TerminalChanged() // animates, then copies the new frames
		present = true
	}
	if pace.Due(u.toastUntil, now) {
		u.toast, u.toastUntil = "", time.Time{}
		present = true
	}
	if present {
		u.drawn = false
		u.Present()
	}
}

// nextTimer returns the earliest pending timer, or false for none.
func (u *UI) nextTimer() (time.Time, bool) {
	next := pace.Earliest(u.mouse.autoscrollAt, u.blinkAt, u.toastUntil, u.animAt, u.password.Next())
	if len(u.refreshAt) > 0 {
		next = pace.Earliest(next, u.refreshAt[0])
	}
	return next, !next.IsZero()
}

// cursorBlinkInterval is how long a blinking cursor stays shown, then
// hidden (Ghostty and GTK use 600 ms).
const cursorBlinkInterval = 600 * time.Millisecond

// updateBlink starts or stops the cursor blinking. A blinking cursor
// blinks only in a focused window; input restarts it in its shown phase
// (see resetBlink).
func (u *UI) updateBlink() {
	c := u.scr.Cursor
	if !u.opt.CursorBlink || !c.Blink || !c.Visible || !u.focused || u.scr.PasswordInput {
		if u.blinkOff {
			u.blinkOff = false
			u.drawn = true
		}
		u.blinkAt = time.Time{}
		return
	}
	if u.blinkAt.IsZero() {
		u.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// resetBlink shows the cursor again and restarts its blinking, so that
// it stays visible while the user types or the cursor moves.
func (u *UI) resetBlink() {
	if u.blinkOff {
		u.blinkOff = false
		u.drawn = true
	}
	if !u.blinkAt.IsZero() {
		u.blinkAt = time.Now().Add(cursorBlinkInterval)
	}
}

// watchPassword looks at the pty's mode now, and again for a while (see
// pace.PasswordWatch). It is called on output and input.
func (u *UI) watchPassword() {
	if u.checkPassword() {
		u.drawn = true
	}
	u.password.Start(time.Now())
}

// checkPassword updates the padlock cursor from the pty's mode and
// reports whether it changed.
func (u *UI) checkPassword() bool {
	on := u.t.PasswordInput()
	if on == u.scr.PasswordInput {
		return false
	}
	u.scr.PasswordInput = on
	u.updateBlink()
	return true
}

// animate moves animated images to their current frame and sets the
// timer for the next one.
func (u *UI) animate() {
	next, ok := u.t.Animate(time.Since(u.traceStart))
	if !ok {
		u.animAt = time.Time{}
		return
	}
	u.animAt = pace.AnimationFrame(u.traceStart.Add(next), time.Now())
}
