package vt

import (
	"testing"
	"time"
)

func TestNotification(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     Notification
		ok       bool
	}{
		{"OSC 9", "\x1b]9;hello\x1b\\", Notification{"dtty", "hello"}, true},
		{"OSC 9 with a window title", "\x1b]2;vim\x07\x1b]9;hello\x07", Notification{"vim", "hello"}, true},
		{"OSC 9 with a progress", "\x1b]9;4;1;42\x07\x1b]9;hello\x07", Notification{"dtty", "hello"}, true},
		{"OSC 777", "\x1b]777;notify;build;all green\x1b\\", Notification{"build", "all green"}, true},
		{"progress", "\x1b]9;4;1;42\x07", Notification{}, false},
		{"too fast", "\x1b]9;one\x07\x1b]9;two\x07", Notification{"dtty", "one"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			vt, err := New(Options{Cols: 20, Rows: 5})
			if err != nil {
				t.Fatal(err)
			}
			defer vt.Close()
			vt.Write([]byte(c.in))
			if n, ok := vt.TakeNotification(); n != c.want || ok != c.ok {
				t.Errorf("got %q, %v", n, ok)
			}
			if n, ok := vt.TakeNotification(); ok {
				t.Errorf("taken twice: %q", n)
			}
		})
	}
}

func TestNotifyLimit(t *testing.T) {
	var l notifyLimit
	a, b := Notification{Body: "a"}, Notification{Body: "b"}
	t0 := time.Now()
	for _, s := range []struct {
		at   time.Duration
		n    Notification
		want bool
	}{
		{0, a, true},
		{900 * time.Millisecond, b, false}, // within a second
		{1100 * time.Millisecond, b, true},
		{3 * time.Second, b, false}, // the same within 5 seconds
		{4 * time.Second, a, true},
		{9 * time.Second, a, true},
	} {
		if got := l.allow(s.n, t0.Add(s.at)); got != s.want {
			t.Errorf("%q at %v: %v", s.n.Body, s.at, got)
		}
	}
}
