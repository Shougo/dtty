package daemon

import (
	"net"
	"slices"
	"sync"

	"github.com/Shougo/dtty/internal/wire"
)

// queue holds the messages for a client until its writer sends them.
// Pushing never blocks the daemon's loop: a client that does not read
// gets no new frames (one frame in flight), so what waits here is
// bounded by one frame, its bitmaps and a few answers. The program and
// the other clients go on copying and notifying meanwhile: of those only
// the last waits (pushLatest).
type queue struct {
	mu     sync.Mutex
	bufs   []queued
	closed bool
	signal chan struct{}
}

// queued is an encoded message that waits.
type queued struct {
	kind msgKind
	b    []byte
}

// msgKind says which earlier message a message replaces.
type msgKind int

const (
	otherMsg msgKind = iota // none
	clipboardMsg
	primaryMsg
	notificationMsg
)

func newQueue() *queue { return &queue{signal: make(chan struct{}, 1)} }

// push adds an encoded message.
func (q *queue) push(b []byte) { q.pushLatest(otherMsg, b) }

// pushLatest adds an encoded message in place of one of the same kind
// that still waits.
func (q *queue) pushLatest(kind msgKind, b []byte) {
	q.mu.Lock()
	if !q.closed {
		if kind != otherMsg {
			q.bufs = slices.DeleteFunc(q.bufs, func(o queued) bool { return o.kind == kind })
		}
		q.bufs = append(q.bufs, queued{kind, b})
	}
	q.mu.Unlock()
	q.wake()
}

// pushClipboard adds what was copied. The clipboard and the primary
// selection do not replace each other.
func (q *queue) pushClipboard(m *wire.Clipboard, b []byte) {
	kind := clipboardMsg
	if m.Primary {
		kind = primaryMsg
	}
	q.pushLatest(kind, b)
}

// close makes the writer close the connection once the queue is sent.
func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.wake()
}

func (q *queue) wake() {
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

// write sends what is pushed to conn until the queue is closed and
// empty, then closes conn. After a write error it closes conn at once:
// the client's reader then sees the error and the client is dropped.
// It closes done when it returns.
func (q *queue) write(conn net.Conn, done chan<- struct{}) {
	defer close(done)
	defer conn.Close()
	for range q.signal {
		q.mu.Lock()
		bufs, closed := q.bufs, q.closed
		q.bufs = nil
		q.mu.Unlock()
		if len(bufs) > 0 {
			nb := make(net.Buffers, len(bufs))
			for i, m := range bufs {
				nb[i] = m.b
			}
			if _, err := nb.WriteTo(conn); err != nil {
				return
			}
		}
		if closed {
			return
		}
	}
}
