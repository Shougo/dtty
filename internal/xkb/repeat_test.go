package xkb

import (
	"testing"
	"time"
)

func TestRepeater(t *testing.T) {
	t0 := time.Unix(1000, 0)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	r := Repeater{Delay: 600 * time.Millisecond, Interval: 40 * time.Millisecond}

	r.Press(30, true, t0)
	if _, ok := r.Due(ms(599)); ok {
		t.Fatal("repeat before the delay")
	}
	if code, ok := r.Due(ms(600)); !ok || code != 30 {
		t.Fatalf("Due at the delay = %d, %v", code, ok)
	}
	if next, _ := r.Next(); !next.Equal(ms(640)) {
		t.Fatalf("next repeat at %v, want +640ms", next.Sub(t0))
	}

	// A modifier pressed midway does not stop the repeat.
	r.Press(42, false, ms(610))
	if code, ok := r.Due(ms(640)); !ok || code != 30 {
		t.Fatalf("after Shift: Due = %d, %v", code, ok)
	}
	// Releasing another key does not stop it.
	r.Release(42)
	if _, ok := r.Next(); !ok {
		t.Fatal("release of another key stopped the repeat")
	}

	// A stall: one repeat, then the interval from now.
	if _, ok := r.Due(ms(5000)); !ok {
		t.Fatal("no repeat after a stall")
	}
	if next, _ := r.Next(); !next.Equal(ms(5040)) {
		t.Fatalf("after a stall next at %v, want +5040ms", next.Sub(t0))
	}

	// Another key that repeats takes over.
	r.Press(31, true, ms(5010))
	if code, ok := r.Due(ms(5610)); !ok || code != 31 {
		t.Fatalf("new key: Due = %d, %v", code, ok)
	}
	r.Release(31)
	if _, ok := r.Next(); ok {
		t.Fatal("still repeating after release")
	}

	off := Repeater{Delay: time.Second}
	off.Press(30, true, t0)
	if _, ok := off.Next(); ok {
		t.Fatal("repeating with Interval 0")
	}
}
