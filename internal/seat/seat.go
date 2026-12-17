// Package seat gives dtty the seat it runs on, through libseat (logind
// or seatd): the right to use the display and input devices while its
// VT is in front, and VT switching. logind and seatd put the VT in
// graphics mode and take it back when dtty exits, even when it is
// killed (docs/vt-design.md, 3.2).
package seat

/*
#cgo pkg-config: libseat
#include <stdint.h>
#include <stdlib.h>
#include "seat.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime/cgo"
	"syscall"
	"unsafe"
)

// Event is a change of the seat.
type Event int

const (
	// Enabled: dtty may use its devices (its VT is in front).
	Enabled Event = iota
	// Disabled: another session takes the devices; dtty must stop
	// drawing and call AckDisable.
	Disabled
)

func (e Event) String() string {
	if e == Enabled {
		return "enabled"
	}
	return "disabled"
}

// Seat is an open seat.
type Seat struct {
	s       *C.struct_libseat
	h       cgo.Handle
	events  []Event
	enabled bool
}

//export dttySeatEnable
func dttySeatEnable(h C.uintptr_t) {
	s := cgo.Handle(h).Value().(*Seat)
	s.enabled = true
	s.events = append(s.events, Enabled)
}

//export dttySeatDisable
func dttySeatDisable(h C.uintptr_t) {
	s := cgo.Handle(h).Value().(*Seat)
	s.enabled = false
	s.events = append(s.events, Disabled)
}

// Open opens the seat of the session dtty runs in. libseat chooses the
// backend (seatd, logind), or LIBSEAT_BACKEND does.
func Open() (*Seat, error) {
	C.libseat_set_log_level(C.LIBSEAT_LOG_LEVEL_ERROR)
	s := &Seat{}
	s.h = cgo.NewHandle(s)
	s.s = C.dtty_open_seat(C.uintptr_t(s.h))
	if s.s == nil {
		s.h.Delete()
		return nil, errors.New("seat: cannot open the seat (is dtty-kms run from a VT login, with logind or seatd?)")
	}
	return s, nil
}

// Close gives the seat back.
func (s *Seat) Close() {
	if s.s != nil {
		C.libseat_close_seat(s.s)
		s.s = nil
		s.h.Delete()
	}
}

// Fd is the file descriptor to poll; when it is readable, call
// Dispatch.
func (s *Seat) Fd() int { return int(C.libseat_get_fd(s.s)) }

// Enabled reports whether dtty may use its devices.
func (s *Seat) Enabled() bool { return s.enabled }

// Dispatch reads what the seat sent, waiting up to timeout milliseconds
// (0: no wait, -1: forever), and returns the changes, in order.
func (s *Seat) Dispatch(timeout int) ([]Event, error) {
	if n, err := C.libseat_dispatch(s.s, C.int(timeout)); n < 0 {
		return nil, fmt.Errorf("seat: dispatch: %w", err)
	}
	ev := s.events
	s.events = nil
	return ev, nil
}

// AckDisable tells the seat that dtty stopped using its devices.
func (s *Seat) AckDisable() error {
	if n, err := C.libseat_disable_seat(s.s); n < 0 {
		return fmt.Errorf("seat: disable: %w", err)
	}
	return nil
}

// Name is the seat's name, as seat0.
func (s *Seat) Name() string { return C.GoString(C.libseat_seat_name(s.s)) }

// OpenDevice opens a device (/dev/dri/card0, /dev/input/event3) through
// the seat, which grants access and takes it away when the seat is
// disabled. It returns the file descriptor and the seat's id for it.
func (s *Seat) OpenDevice(path string) (fd, id int, err error) {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var cfd C.int
	n, err := C.libseat_open_device(s.s, cp, &cfd)
	if n < 0 {
		if err == nil {
			err = syscall.EIO
		}
		return -1, -1, fmt.Errorf("seat: open %s: %w", path, err)
	}
	return int(cfd), int(n), nil
}

// CloseDevice closes a device opened with OpenDevice: the seat's id,
// then the file descriptor, which libseat leaves to its caller (as
// wlroots does).
func (s *Seat) CloseDevice(fd, id int) {
	C.libseat_close_device(s.s, C.int(id))
	syscall.Close(fd)
}

// Switch asks for a switch to VT n.
func (s *Seat) Switch(n int) error {
	if r, err := C.libseat_switch_session(s.s, C.int(n)); r < 0 {
		return fmt.Errorf("seat: switch to VT %d: %w", n, err)
	}
	return nil
}
