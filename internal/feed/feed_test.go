package feed

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

// script is a Source that returns the given pieces in turn, then io.EOF.
type script struct {
	pieces  [][]byte
	drained []bool
	i       int
}

func (s *script) read(p []byte) (int, bool, error) {
	if s.i == len(s.pieces) {
		return 0, true, io.EOF
	}
	n := copy(p, s.pieces[s.i])
	d := s.drained[s.i]
	s.i++
	return n, d, nil
}

func TestOrderAndAll(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var want bytes.Buffer
	s := &script{}
	for i := range 2000 {
		size := 1 + r.IntN(InlineMax)
		if r.IntN(2) == 0 {
			size = 1 + r.IntN(ChunkSize)
		}
		p := make([]byte, size)
		for j := range p {
			p[j] = byte(i + j)
		}
		want.Write(p)
		s.pieces = append(s.pieces, p)
		s.drained = append(s.drained, r.IntN(3) == 0)
	}
	var got bytes.Buffer
	var mu sync.Mutex // the gui's termMu; also proves no two writes overlap
	busy := false
	var c Counts
	err := Run(s.read, func(p []byte) bool {
		mu.Lock()
		defer mu.Unlock()
		if busy {
			t.Error("two writes at once")
		}
		busy = true
		if r.IntN(50) == 0 {
			time.Sleep(50 * time.Microsecond) // a slow parse lets the queue fill
		}
		got.Write(p)
		busy = false
		return false
	}, &c)
	if err != io.EOF {
		t.Fatalf("err = %v, want io.EOF", err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatalf("wrote %d bytes, not the %d read in order", got.Len(), want.Len())
	}
	if c.Inline.Load()+c.Queued.Load() != int64(len(s.pieces)) {
		t.Errorf("counts %d+%d, want %d chunks", c.Inline.Load(), c.Queued.Load(), len(s.pieces))
	}
	if c.Merged.Load() == 0 {
		t.Error("no reads were merged although the parser fell behind")
	}
	if c.Inline.Load() == 0 || c.Queued.Load() == 0 {
		t.Errorf("counts %d+%d: both paths should have been taken", c.Inline.Load(), c.Queued.Load())
	}
}

// A small output that drained the pty is written before the reader
// reads again: the answer to a key does not wait for a hand-over.
func TestDrainedIsInline(t *testing.T) {
	wrote := make(chan string, 1)
	reads := 0
	var c Counts
	err := Run(func(p []byte) (int, bool, error) {
		reads++
		switch reads {
		case 1:
			return copy(p, "a"), true, nil
		case 2:
			select {
			case s := <-wrote:
				if s != "a" {
					t.Errorf("wrote %q", s)
				}
			default:
				t.Error("the echo was not written before the next read")
			}
		}
		return 0, true, io.EOF
	}, func(p []byte) bool {
		wrote <- string(p)
		return false
	}, &c)
	if err != io.EOF || c.Inline.Load() != 1 || c.Queued.Load() != 0 {
		t.Fatalf("got %d+%d, %v", c.Inline.Load(), c.Queued.Load(), err)
	}
}

// A large read goes to the parser even when it drained the pty: during a
// flood every read does.
func TestLargeIsQueued(t *testing.T) {
	reads := 0
	var c Counts
	err := Run(func(p []byte) (int, bool, error) {
		reads++
		if reads > 3 {
			return 0, true, io.EOF
		}
		return InlineMax + 1, true, nil
	}, func(p []byte) bool { return false }, &c)
	if err != io.EOF || c.Inline.Load() != 0 || c.Queued.Load() != 3 {
		t.Fatalf("got %d+%d, %v; want 0 inline, 3 queued", c.Inline.Load(), c.Queued.Load(), err)
	}
}

func TestClosedStops(t *testing.T) {
	writes := 0
	reads := 0
	var c Counts
	err := Run(func(p []byte) (int, bool, error) {
		reads++
		if reads > 100 {
			return 0, true, errors.New("read after close")
		}
		return copy(p, "x"), true, nil
	}, func(p []byte) bool {
		writes++
		return writes == 3
	}, &c)
	if err != nil {
		t.Fatalf("err = %v, want nil after close", err)
	}
	if writes != 3 || c.Inline.Load() != 3 {
		t.Fatalf("writes %d, inline %d; want 3 then stop", writes, c.Inline.Load())
	}
}

// The last bytes before an error are still written.
func TestErrorAfterData(t *testing.T) {
	var got []byte
	err := Run(func(p []byte) (int, bool, error) {
		return copy(p, "bye"), false, io.ErrUnexpectedEOF
	}, func(p []byte) bool {
		got = append(got, p...)
		return false
	}, nil)
	if err != io.ErrUnexpectedEOF || string(got) != "bye" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// BenchmarkFlood stands for cat: the source is never drained, the sink
// costs about as much as parsing does.
func BenchmarkFlood(b *testing.B) {
	data := make([]byte, ChunkSize)
	b.SetBytes(ChunkSize)
	i := 0
	Run(func(p []byte) (int, bool, error) {
		if i == b.N {
			return 0, true, io.EOF
		}
		i++
		return copy(p, data), false, nil
	}, func(p []byte) bool {
		var s byte
		for _, c := range p {
			s += c
		}
		_ = s
		return false
	}, nil)
}
