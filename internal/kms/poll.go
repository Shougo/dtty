package kms

import (
	"syscall"
	"unsafe"
)

// pollFd is struct pollfd.
type pollFd struct {
	fd      int32
	events  int16
	revents int16
}

const pollIn = 0x1

// poll waits until one of fds is readable, for at most ms milliseconds
// (-1: no limit), with ppoll(2): the syscall package has no poll, and
// arm64 has only ppoll. A signal ends the wait early, which is not an
// error.
func poll(fds []pollFd, ms int) error {
	var ts *syscall.Timespec
	if ms >= 0 {
		t := syscall.NsecToTimespec(int64(ms) * 1e6)
		ts = &t
	}
	_, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds[0])), uintptr(len(fds)), uintptr(unsafe.Pointer(ts)), 0, 0, 0)
	if e != 0 && e != syscall.EINTR {
		return e
	}
	return nil
}

// wakePipe is a pipe that another goroutine writes to, to end a poll.
type wakePipe struct{ r, w int }

func newWakePipe() (*wakePipe, error) {
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		return nil, err
	}
	return &wakePipe{r: p[0], w: p[1]}, nil
}

// wake makes the read end readable. A full pipe is already readable.
func (p *wakePipe) wake() { syscall.Write(p.w, []byte{1}) }

// drain empties the pipe.
func (p *wakePipe) drain() {
	var buf [64]byte
	for {
		if n, err := syscall.Read(p.r, buf[:]); n <= 0 || err != nil {
			return
		}
	}
}

func (p *wakePipe) close() {
	syscall.Close(p.r)
	syscall.Close(p.w)
}
