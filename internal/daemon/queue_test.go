package daemon

import (
	"io"
	"net"
	"testing"
)

// What waits for a client that does not read is bounded: of what
// replaces what came before, only the last waits.
func TestQueueLatest(t *testing.T) {
	q := newQueue()
	q.push([]byte("hello "))
	for _, s := range []string{"1", "2", "3"} {
		q.pushLatest(clipboardMsg, []byte("clip"+s+" "))
		q.pushLatest(primaryMsg, []byte("primary"+s+" "))
		q.pushLatest(notificationMsg, []byte("note"+s+" "))
		q.push([]byte("frame" + s + " "))
	}
	q.close()
	a, b := net.Pipe()
	go q.write(a, make(chan struct{}))
	got, err := io.ReadAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if want := "hello frame1 frame2 clip3 primary3 note3 frame3 "; string(got) != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}
