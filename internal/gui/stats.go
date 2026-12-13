package gui

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/Shougo/dtty/internal/feed"
)

// stats counts where the main thread spends its time, for -stats. It is
// nil unless asked for, and every use checks that first, so that a normal
// run pays nothing.
type stats struct {
	start    time.Time
	cgoStart int64

	bytes               int64
	firstOut, lastOut   time.Time
	write, sync         phase
	paint, presentPhase phase

	// feed counts the reads parsed at once and those handed to the
	// parser goroutine (kept by the reader).
	feed feed.Counts
}

// phase is one kind of work: how often it ran and how long it took.
type phase struct {
	n   int64
	dur time.Duration
}

func newStats() *stats {
	return &stats{start: time.Now(), cgoStart: runtime.NumCgoCall()}
}

// since adds the time from t to now to p.
func (p *phase) since(t time.Time) {
	p.n++
	p.dur += time.Since(t)
}

// output records n bytes of program output fed to the terminal.
func (s *stats) output(n int) {
	now := time.Now()
	if s.firstOut.IsZero() {
		s.firstOut = now
	}
	s.lastOut = now
	s.bytes += int64(n)
}

// report writes the counts, one "key value" per line so that scripts can
// read them (scripts/bench/ does).
func (s *stats) report(w io.Writer) {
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
		p    phase
	}{{"write", s.write}, {"sync", s.sync}, {"paint", s.paint}, {"present", s.presentPhase}} {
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
