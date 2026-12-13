// Package feed moves a program's output from the pty to the terminal on
// two goroutines, so that reading the pty and parsing overlap.
//
// A pty gives at most a few KiB per read, and while the reader parses
// nobody reads: the pty fills, the program blocks, and the kernel stops
// refilling it. Here the reader only reads; what it read goes to a
// parser goroutine through a short queue, and the reader goes back to
// the pty at once. A small read that drained the pty while the queue was
// empty (an echo, a prompt) is parsed by the reader itself, so the
// answer to a key costs no hand-over. odango does the same (its parser
// thread, docs/DESIGN.md §8.25), but there "drained" alone decides: a
// flood comes a few KiB at a time, each read empties the pty (the kernel
// refills it only after), so dtty also asks that the read be small.
package feed

import "sync/atomic"

const (
	// ChunkSize is the most one read takes.
	ChunkSize = 64 * 1024
	// InlineMax is the largest read the reader parses itself. An echo
	// or a prompt is well under it; a flood reads about 4 KiB at a time
	// (-stats of the bench: 3.4 KB on average).
	InlineMax = 1024
	// queueLen is how many chunks may wait to be parsed. When all are
	// taken, the reader waits, and so does the program once the pty is
	// full, instead of filling memory.
	queueLen = 8
)

// Source reads the program's output into p. drained tells that nothing
// more was waiting when it returned. err ends the feed (after n bytes
// are written): io.EOF, or EIO once the program has closed the pty.
type Source func(p []byte) (n int, drained bool, err error)

// Sink feeds p to the terminal. It returns true once the terminal is
// closed; nothing is written after that.
type Sink func(p []byte) (closed bool)

// Counts says how the reads went, as they go: parsed by the reader at
// once, or handed to the parser goroutine.
type Counts struct {
	Inline, Queued atomic.Int64
	// Merged counts the queued reads written together with an earlier
	// one instead of on their own.
	Merged atomic.Int64
}

// Run reads from src and writes to dst until src fails or dst is
// closed. It returns src's error (nil when dst closed first) after
// everything read has been written, in order. c, if not nil, is kept
// up to date.
func Run(src Source, dst Sink, c *Counts) error {
	if c == nil {
		c = new(Counts)
	}
	free := make(chan []byte, queueLen)
	for range queueLen {
		free <- make([]byte, ChunkSize)
	}
	queue := make(chan []byte, queueLen)
	// queued counts the chunks sent to the parser and not yet written.
	// Only the reader adds, so when it reads 0 the parser is idle and
	// the reader may write without passing earlier output.
	var queued atomic.Int32
	var closed atomic.Bool
	write := func(p []byte) {
		if !closed.Load() && dst(p) {
			closed.Store(true)
		}
	}
	parsed := make(chan struct{})
	go func() {
		defer close(parsed)
		// When the parser falls behind, the reads waiting for it are
		// parsed in one write: each write has a fixed cost (cgo, the
		// parser's entry), and the reads of a flood are small (2 KB on
		// average in the bench).
		merged := make([]byte, 0, 2*ChunkSize)
		for p := range queue {
			more := len(queue)
			if more == 0 {
				write(p)
				queued.Add(-1)
				free <- p[:cap(p)]
				continue
			}
			merged = append(merged[:0], p...)
			free <- p[:cap(p)]
			for range more {
				q := <-queue
				merged = append(merged, q...)
				free <- q[:cap(q)]
			}
			c.Merged.Add(int64(more))
			write(merged)
			queued.Add(-int32(1 + more))
		}
	}()
	var err error
	for err == nil && !closed.Load() {
		buf := <-free
		var n int
		var drained bool
		n, drained, err = src(buf)
		switch {
		case n == 0:
			free <- buf
		case drained && n <= InlineMax && queued.Load() == 0:
			c.Inline.Add(1)
			write(buf[:n])
			free <- buf
		default:
			c.Queued.Add(1)
			queued.Add(1)
			queue <- buf[:n]
		}
	}
	close(queue)
	<-parsed
	return err
}
