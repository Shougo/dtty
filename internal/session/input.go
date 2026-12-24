package session

import (
	"io"
	"sync"
)

// maxReplies bounds the answers of the terminal (cursor position, colors
// and so on) that wait for the program to read them. A program that asks
// without end and never reads the answers loses the ones past it.
const maxReplies = 1 << 20

// input holds what the program was sent until the pty takes it.
//
// The pty takes only a few KiB from a program that does not read, and a
// write of more waits. That wait must not be under the session's lock:
// the front end would stop, and since the reader needs the lock too, a
// program such as cat, which writes what it reads, would wait for its
// output to be read before it reads on, for ever. So a goroutine of its
// own writes to the pty, and adding here never waits.
//
// What the user sends is not bounded: it is a paste already in memory,
// or keys.
type input struct {
	mu     sync.Mutex
	buf    []byte
	closed bool
	// replies is how much of buf is answers of the terminal.
	replies int
	signal  chan struct{}
}

func newInput() *input { return &input{signal: make(chan struct{}, 1)} }

// send adds a copy of what the user typed or pasted.
func (in *input) send(b []byte) { in.add(b, false) }

// Write adds a copy of an answer of the terminal. It never fails: the
// program may have exited, which the reader notices.
func (in *input) Write(b []byte) (int, error) {
	in.add(b, true)
	return len(b), nil
}

func (in *input) add(b []byte, reply bool) {
	if len(b) == 0 {
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return
	}
	if reply {
		// Whole answers are dropped, so that none is cut short.
		if in.replies+len(b) > maxReplies {
			return
		}
		in.replies += len(b)
	}
	in.buf = append(in.buf, b...)
	in.wake()
}

// close makes run return and drops what waits.
func (in *input) close() {
	in.mu.Lock()
	in.closed = true
	in.buf = nil
	in.mu.Unlock()
	in.wake()
}

func (in *input) wake() {
	select {
	case in.signal <- struct{}{}:
	default:
	}
}

// run writes what is added to w, in order, until close. It ignores
// errors, as Write does.
func (in *input) run(w io.Writer) {
	for range in.signal {
		in.mu.Lock()
		b, closed := in.buf, in.closed
		in.buf, in.replies = nil, 0
		in.mu.Unlock()
		if closed {
			return
		}
		if len(b) > 0 {
			w.Write(b)
		}
	}
}
