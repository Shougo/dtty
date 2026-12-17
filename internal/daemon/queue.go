package daemon

import (
	"net"
	"sync"
)

// queue holds the messages for a client until its writer sends them.
// Pushing never blocks the daemon's loop: a client that does not read
// gets no new frames (one frame in flight), so what waits here is
// bounded by one frame, its bitmaps and a few answers.
type queue struct {
	mu     sync.Mutex
	bufs   [][]byte
	closed bool
	signal chan struct{}
}

func newQueue() *queue { return &queue{signal: make(chan struct{}, 1)} }

// push adds an encoded message.
func (q *queue) push(b []byte) {
	q.mu.Lock()
	if !q.closed {
		q.bufs = append(q.bufs, b)
	}
	q.mu.Unlock()
	q.wake()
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
			nb := net.Buffers(bufs)
			if _, err := nb.WriteTo(conn); err != nil {
				return
			}
		}
		if closed {
			return
		}
	}
}
