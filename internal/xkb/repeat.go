package xkb

import "time"

// Repeater times the repeats of a held key: libinput reports presses and
// releases only. The last key pressed that repeats is the one repeated,
// as in X and Wayland; pressing a key that does not repeat (a modifier)
// leaves the repeat going, so that Shift held midway changes what it
// types.
type Repeater struct {
	// Delay is the time from the press to the first repeat, Interval the
	// time between repeats. An Interval of 0 turns repeating off.
	Delay, Interval time.Duration

	code   uint32
	active bool
	next   time.Time
}

// Press starts repeating code if it repeats.
func (r *Repeater) Press(code uint32, repeats bool, now time.Time) {
	if !repeats || r.Interval <= 0 {
		return
	}
	r.code, r.active, r.next = code, true, now.Add(r.Delay)
}

// Release stops the repeat if code is the key repeated.
func (r *Repeater) Release(code uint32) {
	if r.active && r.code == code {
		r.active = false
	}
}

// Stop stops repeating, as when the keyboard goes away.
func (r *Repeater) Stop() { r.active = false }

// Next returns when the next repeat is due, and false when no key
// repeats.
func (r *Repeater) Next() (time.Time, bool) { return r.next, r.active }

// Due returns the key to repeat once if a repeat is due at now. After a
// long stall (a suspended process) it repeats once and starts over from
// now, rather than sending every repeat missed.
func (r *Repeater) Due(now time.Time) (uint32, bool) {
	if !r.active || now.Before(r.next) {
		return 0, false
	}
	r.next = r.next.Add(r.Interval)
	if r.next.Before(now) {
		r.next = now.Add(r.Interval)
	}
	return r.code, true
}
