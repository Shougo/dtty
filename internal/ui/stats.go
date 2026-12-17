package ui

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/Shougo/dtty/internal/feed"
)

// Stats counts where the main thread spends its time, for -stats. It is
// nil unless asked for, and every use checks that first, so that a normal
// run pays nothing.
type Stats struct {
	start    time.Time
	cgoStart int64

	bytes             int64
	firstOut, lastOut time.Time
	write, sync       Phase
	// Paint and Present are kept by the platform.
	Paint, Present Phase

	// feed counts the reads parsed at once and those handed to the
	// parser goroutine (kept by the reader).
	feed feed.Counts
}

// Phase is one kind of work: how often it ran and how long it took.
type Phase struct {
	n   int64
	dur time.Duration
}

func newStats() *Stats {
	return &Stats{start: time.Now(), cgoStart: runtime.NumCgoCall()}
}

// Since adds the time from t to now to p.
func (p *Phase) Since(t time.Time) {
	p.n++
	p.dur += time.Since(t)
}

// written records a write of n bytes of program output to the terminal
// that took d (see session.Options.Written).
func (s *Stats) written(n int, d time.Duration) {
	s.write.n++
	s.write.dur += d
	now := time.Now()
	if s.firstOut.IsZero() {
		s.firstOut = now
	}
	s.lastOut = now
	s.bytes += int64(n)
}

// report writes the counts, one "key value" per line so that scripts can
// read them (scripts/bench/ does).
func (s *Stats) report(w io.Writer) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	busy := s.lastOut.Sub(s.firstOut)
	ms := func(d time.Duration) string { return fmt.Sprintf("%.3f", float64(d.Microseconds())/1000) }
	line := func(k, v string) { fmt.Fprintf(w, "dtty-stats %s %s\n", k, v) }
	line("elapsed_ms", ms(time.Since(s.start)))
	line("output_bytes", fmt.Sprint(s.bytes))
	line("output_busy_ms", ms(busy))
	if busy > 0 {
		line("output_mib_per_s", fmt.Sprintf("%.2f", float64(s.bytes)/(1<<20)/busy.Seconds()))
	}
	for _, p := range []struct {
		name string
		p    Phase
	}{{"write", s.write}, {"sync", s.sync}, {"paint", s.Paint}, {"present", s.Present}} {
		line(p.name+"_calls", fmt.Sprint(p.p.n))
		line(p.name+"_ms", ms(p.p.dur))
	}
	line("feed_inline", fmt.Sprint(s.feed.Inline.Load()))
	line("feed_queued", fmt.Sprint(s.feed.Queued.Load()))
	line("feed_merged", fmt.Sprint(s.feed.Merged.Load()))
	line("cgo_calls", fmt.Sprint(runtime.NumCgoCall()-s.cgoStart))
	line("gc_count", fmt.Sprint(m.NumGC))
	line("gc_pause_ms", ms(time.Duration(m.PauseTotalNs)))
	line("heap_sys_mib", fmt.Sprintf("%.1f", float64(m.HeapSys)/(1<<20)))
	line("total_alloc_mib", fmt.Sprintf("%.1f", float64(m.TotalAlloc)/(1<<20)))
}
