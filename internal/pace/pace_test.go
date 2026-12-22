package pace

import (
	"testing"
	"time"
)

var t0 = time.Unix(1000, 0)

func TestDueAndEarliest(t *testing.T) {
	var unset time.Time
	if Due(unset, t0) || Due(t0.Add(1), t0) || !Due(t0, t0) || !Due(t0.Add(-1), t0) {
		t.Error("Due: a timer is due from its time on, and never when it is not set")
	}
	if got := Earliest(unset, t0.Add(2), unset, t0.Add(1)); !got.Equal(t0.Add(1)) {
		t.Errorf("Earliest = %v, want %v", got, t0.Add(1))
	}
	if !Earliest().IsZero() || !Earliest(unset).IsZero() {
		t.Error("Earliest of no set timer is not zero")
	}
}

func TestAnimationFrame(t *testing.T) {
	if got := AnimationFrame(t0.Add(time.Second), t0); !got.Equal(t0.Add(time.Second)) {
		t.Errorf("a later frame moved to %v", got)
	}
	if got := AnimationFrame(t0, t0); !got.Equal(t0.Add(minFrameInterval)) {
		t.Errorf("a frame due now is at %v", got)
	}
}

// TestPasswordWatch follows a watch: a read every passwordPoll, until
// passwordWatch after the last Start.
func TestPasswordWatch(t *testing.T) {
	var w PasswordWatch
	if !w.Next().IsZero() || w.Due(t0) {
		t.Fatal("the zero value watches")
	}
	w.Start(t0)
	w.Start(t0.Add(passwordPoll / 2)) // more output does not put the read off
	if got := w.Next(); !got.Equal(t0.Add(passwordPoll)) {
		t.Fatalf("first read at %v", got)
	}
	reads := 0
	for !w.Next().IsZero() {
		now := w.Next()
		if !w.Due(now) {
			t.Fatal("not due at Next")
		}
		if reads++; reads > 100 {
			t.Fatal("the watch does not end")
		}
	}
	if want := int(passwordWatch/passwordPoll) + 1; reads != want {
		t.Errorf("%d reads, want %d", reads, want)
	}
}
