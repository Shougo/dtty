// Package status keeps the program status records that programs report
// with OSC 7501 (the program status protocol): a build saying how far
// along it is, a coding agent waiting for the user to approve a change.
// libghostty parses the reports; this package keeps one record for each
// ID following the protocol's rules, and sums them up for the window
// title and for asking the window manager for attention.
//
// The protocol: https://www.superlogical.com/rex/docs/build/program-status
// (rules quoted in go-libghostty's ProgramStatusFunc).
package status

import (
	"fmt"
	"strings"
)

// State is what a program is doing.
type State int

const (
	Idle State = iota
	Working
	Done
	Blocked
	Error
	// Clear is not a record's state: a report with it removes records.
	Clear
)

func (s State) String() string {
	switch s {
	case Idle:
		return "idle"
	case Working:
		return "working"
	case Done:
		return "done"
	case Blocked:
		return "blocked"
	case Error:
		return "error"
	case Clear:
		return "clear"
	}
	return fmt.Sprintf("State(%d)", int(s))
}

// urgency orders states for the summary: the state that most needs the
// user wins.
func (s State) urgency() int {
	switch s {
	case Blocked:
		return 4
	case Error:
		return 3
	case Done:
		return 2
	case Working:
		return 1
	}
	return 0
}

// Kind is what a blocked program needs from the user.
type Kind int

const (
	KindNone Kind = iota
	KindPermission
	KindQuestion
	KindAuth
)

func (k Kind) String() string {
	switch k {
	case KindPermission:
		return "permission"
	case KindQuestion:
		return "question"
	case KindAuth:
		return "auth"
	}
	return ""
}

// Report is one OSC 7501 report, as libghostty decodes it.
type Report struct {
	State State
	Kind  Kind
	// Progress is a percentage from 0 through 100, or -1 for none.
	Progress int
	ID       string
	App      string
	Title    string
	Message  string
}

// Record is the latest report for an ID.
type Record struct {
	Report
	// seq orders records by when they last changed.
	seq uint64
}

// MaxRecords is how many records are kept. The protocol asks for at most
// 256 and at least 64; a terminal shows one program, so the lower bound
// is plenty.
const MaxRecords = 64

// Table holds the records of one terminal. The zero value is empty and
// ready to use.
type Table struct {
	recs map[string]*Record
	seq  uint64
}

// Apply records a report: it replaces the record with the same ID, or
// for Clear removes the record and every record nested under it (all
// records for an empty ID). It reports whether the records changed and
// whether the report newly needs the user: a record entered Blocked,
// Done or Error, or a blocked record now waits for something else.
func (t *Table) Apply(r Report) (changed, attention bool) {
	if r.State == Clear {
		return t.clear(r.ID), false
	}
	if r.State.urgency() == 0 && r.State != Idle {
		return false, false // a state this version doesn't know
	}
	if t.recs == nil {
		t.recs = map[string]*Record{}
	}
	old := t.recs[r.ID]
	if old != nil && old.Report == r {
		return false, false
	}
	switch r.State {
	case Blocked:
		attention = old == nil || old.State != Blocked || old.Kind != r.Kind || old.Message != r.Message
	case Done, Error:
		attention = old == nil || old.State != r.State
	}
	if old == nil && len(t.recs) >= MaxRecords {
		t.evict()
	}
	t.seq++
	t.recs[r.ID] = &Record{Report: r, seq: t.seq}
	return true, attention
}

// clear removes the record id and the records under it.
func (t *Table) clear(id string) bool {
	n := len(t.recs)
	for k := range t.recs {
		if id == "" || k == id || strings.HasPrefix(k, id+"/") {
			delete(t.recs, k)
		}
	}
	return len(t.recs) != n
}

// evict removes the record that changed least recently.
func (t *Table) evict() {
	var oldest *Record
	for _, r := range t.recs {
		if oldest == nil || r.seq < oldest.seq {
			oldest = r
		}
	}
	if oldest != nil {
		delete(t.recs, oldest.ID)
	}
}

// PromptShown removes what a new shell prompt makes stale: the records of
// the program that ran, except Done and Error ones, which stay until the
// user has seen them (see Seen).
func (t *Table) PromptShown() bool {
	return t.remove(func(r *Record) bool { return r.State != Done && r.State != Error })
}

// Seen removes the Done and Error records: the user has looked at the
// terminal (it got the focus).
func (t *Table) Seen() bool {
	return t.remove(func(r *Record) bool { return r.State == Done || r.State == Error })
}

func (t *Table) remove(drop func(*Record) bool) bool {
	n := len(t.recs)
	for k, r := range t.recs {
		if drop(r) {
			delete(t.recs, k)
		}
	}
	return len(t.recs) != n
}

// Len returns the number of records.
func (t *Table) Len() int { return len(t.recs) }

// Get returns the record for id.
func (t *Table) Get(id string) (Record, bool) {
	r, ok := t.recs[id]
	if !ok {
		return Record{}, false
	}
	return *r, true
}

// App returns the App of the record id, or of its closest parent that has
// one (the protocol's inheritance rule).
func (t *Table) App(id string) string {
	for {
		if r, ok := t.recs[id]; ok && r.App != "" {
			return r.App
		}
		if id == "" {
			return ""
		}
		if i := strings.LastIndexByte(id, '/'); i >= 0 {
			id = id[:i]
		} else {
			id = ""
		}
	}
}

// Summary is the records summed up: the most urgent state, how many
// records are in it, and the latest of them.
type Summary struct {
	State State
	Count int
	// Latest is the record in State that changed last.
	Latest Record
}

// Summary sums up the records. It is false when there are none, or only
// Idle ones: nothing worth showing.
func (t *Table) Summary() (Summary, bool) {
	var s Summary
	for _, r := range t.recs {
		switch u := r.State.urgency(); {
		case u == 0:
			continue
		case s.Count == 0 || u > s.State.urgency():
			s = Summary{State: r.State, Count: 1, Latest: *r}
		case u == s.State.urgency():
			s.Count++
			if r.seq > s.Latest.seq {
				s.Latest = *r
			}
		}
	}
	return s, s.Count > 0
}

// Prefix is the text put before the window title for the records, such as
// "[blocked: permission] " or "[working 42%] ", or "" when there is
// nothing to show. It never contains text from the program, only the
// state, the kind, a percentage and a count, so a program can't use it to
// pass itself off as something else.
func (t *Table) Prefix() string {
	s, ok := t.Summary()
	if !ok {
		return ""
	}
	var b strings.Builder
	b.WriteString("[")
	b.WriteString(s.State.String())
	if s.State == Blocked && s.Latest.Kind != KindNone {
		b.WriteString(": ")
		b.WriteString(s.Latest.Kind.String())
	}
	if (s.State == Working || s.State == Blocked) && s.Latest.Progress >= 0 && s.Latest.Progress <= 100 {
		fmt.Fprintf(&b, " %d%%", s.Latest.Progress)
	}
	if s.Count > 1 {
		fmt.Fprintf(&b, " ×%d", s.Count)
	}
	b.WriteString("] ")
	return b.String()
}
