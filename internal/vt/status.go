package vt

import (
	ghostty "go.mitchellh.com/libghostty"

	"github.com/Shougo/dtty/internal/status"
)

// defaultTitle is the window title before the program sets one.
const defaultTitle = "dtty"

// programStatus records an OSC 7501 report. libghostty answers the
// program's "?" query itself, through the WRITE_PTY effect, as long as
// this function is set.
func (vt *Terminal) programStatus(_ *ghostty.Terminal, s ghostty.ProgramStatus) {
	r, ok := statusReport(s)
	if !ok {
		return
	}
	changed, attention := vt.status.Apply(r)
	vt.statusChanged = vt.statusChanged || changed
	vt.attention = vt.attention || attention
}

// progressReport records an OSC 9;4 report. libghostty also sends Remove
// on a full reset.
func (vt *Terminal) progressReport(_ *ghostty.Terminal, r ghostty.TerminalProgressReport) {
	var st status.State
	switch r.State {
	case ghostty.TerminalProgressStateRemove:
		st = status.Clear
	case ghostty.TerminalProgressStateSet, ghostty.TerminalProgressStateIndeterminate:
		st = status.Working // Progress is -1 when indeterminate
	case ghostty.TerminalProgressStateError:
		st = status.Error
	case ghostty.TerminalProgressStatePause:
		st = status.Paused
	default:
		return
	}
	changed, attention := vt.status.SetProgress(st, int(r.Progress))
	vt.statusChanged = vt.statusChanged || changed
	vt.attention = vt.attention || attention
}

// semanticPrompt drops the records of the program that ran when the shell
// draws a new prompt (OSC 133;A), as the protocol asks.
func (vt *Terminal) semanticPrompt(_ *ghostty.Terminal, e ghostty.TerminalSemanticPrompt) {
	if e.Kind == ghostty.SemanticPromptStart && e.PromptKind == ghostty.PromptPrimary {
		if vt.status.PromptShown() {
			vt.statusChanged = true
		}
	}
}

// statusReport converts a libghostty report. It is false for a state
// that this version of dtty doesn't know, which the protocol says to
// ignore.
func statusReport(s ghostty.ProgramStatus) (status.Report, bool) {
	var st status.State
	switch s.State {
	case ghostty.ProgramStatusStateIdle:
		st = status.Idle
	case ghostty.ProgramStatusStateWorking:
		st = status.Working
	case ghostty.ProgramStatusStateDone:
		st = status.Done
	case ghostty.ProgramStatusStateBlocked:
		st = status.Blocked
	case ghostty.ProgramStatusStateError:
		st = status.Error
	case ghostty.ProgramStatusStateClear:
		st = status.Clear
	default:
		return status.Report{}, false
	}
	kind := status.KindNone // unknown kinds too
	switch s.Kind {
	case ghostty.ProgramStatusKindPermission:
		kind = status.KindPermission
	case ghostty.ProgramStatusKindQuestion:
		kind = status.KindQuestion
	case ghostty.ProgramStatusKindAuth:
		kind = status.KindAuth
	}
	return status.Report{
		State:    st,
		Kind:     kind,
		Progress: int(s.Progress),
		ID:       s.ID,
		App:      s.App,
		Title:    s.Title,
		Message:  s.Message,
	}, true
}

// StatusSeen tells the terminal that the user has looked at it (the
// window got the focus): finished and failed records are dropped.
func (vt *Terminal) StatusSeen() {
	if vt.status.Seen() {
		vt.statusChanged = true
	}
}

// Status returns the program status records.
func (vt *Terminal) Status() *status.Table { return &vt.status }

// TakeAttention reports whether a program started needing the user since
// the last call: it is blocked, or it finished or failed.
func (vt *Terminal) TakeAttention() bool {
	a := vt.attention
	vt.attention = false
	return a
}
