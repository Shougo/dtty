// Package session runs a program on a pty and keeps its terminal: the
// part of dtty that does not depend on how the terminal is shown.
//
// A front end (the SDL window, later the KMS console) holds the
// session's lock all the time except while it waits for events, so that
// the program's output is parsed while the front end sleeps, on another
// core, as Ghostty does with its IO thread.
package session

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/Shougo/dtty/internal/feed"
	"github.com/Shougo/dtty/internal/pty"
	"github.com/Shougo/dtty/internal/vt"
)

// Options configure Start.
type Options struct {
	// Command is the program to run, with its arguments.
	Command []string
	// Env is the program's environment, before TERM, COLORTERM and
	// TERM_PROGRAM are added.
	Env []string
	// TermName is $TERM for the program.
	TermName string
	// Cols, Rows is the size the program starts with.
	Cols, Rows int
	// Terminal configures the terminal; its Cols, Rows and Out are set
	// by Start.
	Terminal vt.Options
	// Wake is called from the reader when it fed output to the terminal
	// and the front end has not taken it yet (see TakeOutput), and when
	// the program has exited. It must not block.
	Wake func()
	// Mark, if not nil, receives startup steps for the trace.
	Mark func(string)
	// Written, if not nil, is called under the lock after each write
	// to the terminal with its size and how long it took, for -stats.
	Written func(n int, d time.Duration)
	// Counts, if not nil, is kept up to date by the reader (see feed).
	Counts *feed.Counts
}

// Session is a program on a pty and its terminal.
type Session struct {
	opt Options

	cmd    *exec.Cmd
	master *os.File
	exited chan struct{}

	// mu guards term (and what Written records). The pty reader (or its
	// parser goroutine, see readOutput) takes it to feed output to the
	// terminal; the front end holds it all the time except while it
	// waits for events.
	mu sync.Mutex
	// closed is set, under mu, once the terminal is closed: the reader
	// stops instead of writing to it.
	closed bool
	// outputPending is set by the reader after it fed output and cleared
	// by the front end when it takes it; the reader calls Wake only when
	// it sets it, not for every read.
	outputPending atomic.Bool

	term *vt.Terminal
}

// Start starts the program on a new pty and creates its terminal. It
// returns with the lock held, for the caller; the reader, which starts
// here, waits for it until the caller first unlocks.
func Start(opt Options) (*Session, error) {
	if len(opt.Command) == 0 {
		return nil, errors.New("no command to run")
	}
	s := &Session{opt: opt, exited: make(chan struct{})}
	s.mu.Lock()
	if err := s.startProgram(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	to := opt.Terminal
	to.Cols, to.Rows = opt.Cols, opt.Rows
	to.Out = ptyWriter{s.master}
	var err error
	if s.term, err = vt.New(to); err != nil {
		s.closed = true
		s.stopProgram()
		s.mu.Unlock()
		return nil, err
	}
	return s, nil
}

// Close closes the terminal and ends the program if it is still running
// (the front end is closing), then reaps it. The lock must be held; it
// is left held, and the reader stops at its next write.
func (s *Session) Close() {
	s.term.Close()
	s.stopProgram()
	s.closed = true
}

// Lock takes the session's lock, which guards the terminal.
func (s *Session) Lock() { s.mu.Lock() }

// Unlock releases the session's lock, so that the reader can feed the
// terminal.
func (s *Session) Unlock() { s.mu.Unlock() }

// Term is the terminal. It may be used only with the lock held.
func (s *Session) Term() *vt.Terminal { return s.term }

// Send writes input for the program to the pty, ignoring errors: the
// program may have exited, which the reader notices.
func (s *Session) Send(b []byte) {
	if len(b) > 0 {
		s.master.Write(b)
	}
}

// TakeOutput reports whether the reader fed output since the last call,
// and, when it did not, whether the program has exited. It does not
// touch the terminal, so the lock need not be held.
func (s *Session) TakeOutput() (fed, exited bool) {
	if s.outputPending.Swap(false) {
		return true, false
	}
	select {
	case <-s.exited:
		return false, true
	default:
		return false, false
	}
}

// PasswordInput reports whether the program probably reads a password
// (see pty.PasswordInput).
func (s *Session) PasswordInput() bool {
	return s.master != nil && pty.PasswordInput(s.master)
}

// Resize changes the size of the terminal and of the pty, for cells of
// cellW x cellH pixels. The lock must be held.
func (s *Session) Resize(cols, rows, cellW, cellH int) error {
	if err := s.term.Resize(cols, rows, cellW, cellH); err != nil {
		return err
	}
	pty.SetSize(s.master, pty.Size{Cols: cols, Rows: rows,
		Width: cols * cellW, Height: rows * cellH})
	return nil
}

func (s *Session) mark(what string) {
	if s.opt.Mark != nil {
		s.opt.Mark(what)
	}
}

// ptyWriter writes to the pty, ignoring errors: the program may have
// exited, which the reader notices.
type ptyWriter struct{ f *os.File }

func (w ptyWriter) Write(p []byte) (int, error) {
	w.f.Write(p)
	return len(p), nil
}

// startProgram starts the command on a new pty and the goroutines that
// read its output and wait for it.
func (s *Session) startProgram() error {
	cmd := exec.Command(s.opt.Command[0], s.opt.Command[1:]...)
	cmd.Env = append(s.opt.Env, "TERM="+s.opt.TermName, "COLORTERM=truecolor",
		"TERM_PROGRAM=dtty")
	master, err := pty.Start(cmd, pty.Size{Cols: s.opt.Cols, Rows: s.opt.Rows})
	if err != nil {
		return fmt.Errorf("start %s: %w", s.opt.Command[0], err)
	}
	s.cmd, s.master = cmd, master
	s.mark("program started")
	// The descriptor is read here: Fd in the reader raced with Close
	// when the front end closed at once.
	go s.readOutput(master.Fd())
	return nil
}

// stopProgram ends the program if it is still running and reaps it.
func (s *Session) stopProgram() {
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	select {
	case <-s.exited:
	default:
		// As other terminals do: hang up the program's session.
		syscall.Kill(-s.cmd.Process.Pid, syscall.SIGHUP)
	}
	s.master.Close()
	s.cmd.Wait()
}

// ptyChunk is about the most a pty returns per read.
const ptyChunk = 4096

// ptyAvailable returns how many bytes can be read from fd without
// waiting (FIONREAD), or 0 when it cannot tell.
func ptyAvailable(fd uintptr) int {
	var n int32
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCINQ, uintptr(unsafe.Pointer(&n)))
	if e != 0 {
		return 0
	}
	return int(n)
}

// readOutput feeds the program's output to the terminal as it comes,
// and wakes the front end to show it. Reading and parsing run on two
// goroutines during a flood (see feed), so the pty keeps being read
// while the terminal parses, and while the front end holds the lock
// (handling events, painting). When the parser falls behind, the reader
// waits, and so does the program once the pty is full, instead of
// filling memory.
func (s *Session) readOutput(fd uintptr) {
	read := func(buf []byte) (int, bool, error) {
		n, err := s.master.Read(buf)
		// Take what else is already waiting in the pty: one lock and one
		// wake for many small reads. The bench read 1.1 KB at a time on
		// average, 740000 times.
		for err == nil && n < len(buf)-ptyChunk && ptyAvailable(fd) > 0 {
			var m int
			m, err = s.master.Read(buf[n:])
			n += m
		}
		// The loop stops on a full buffer or on an empty pty.
		return n, n < len(buf)-ptyChunk, err
	}
	write := func(p []byte) bool {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return true
		}
		if s.opt.Written != nil {
			t := time.Now()
			s.term.Write(p)
			s.opt.Written(len(p), time.Since(t))
		} else {
			s.term.Write(p)
		}
		s.mu.Unlock()
		if !s.outputPending.Swap(true) {
			s.opt.Wake()
		}
		return false
	}
	if err := feed.Run(read, write, s.opt.Counts); err != nil {
		// EIO once the program and everything it started have closed
		// the pty.
		close(s.exited)
		s.opt.Wake()
	}
}
