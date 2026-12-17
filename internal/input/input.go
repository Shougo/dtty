// Package input reads keyboards and pointers with libinput, for the VT
// front end, opening the devices through the seat.
package input

/*
#cgo pkg-config: libinput libudev
#include <stdlib.h>
#include "input.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime/cgo"
	"syscall"
	"unsafe"
)

// Kind is the kind of an input event.
type Kind int

const (
	// Key: a key (Code, an evdev key code) pressed or released.
	Key Kind = iota
	// Motion: the pointer moved by DX, DY, in pixels after libinput's
	// pointer acceleration.
	Motion
	// Absolute: the pointer is at X, Y, fractions of the screen (virtual
	// machines, tablets in pointer mode).
	Absolute
	// Button: a pointer button (Code, as BTN_LEFT) pressed or released.
	Button
	// Wheel: a mouse wheel turned by DX, DY notches (fractions on
	// high-resolution wheels); positive is down and right.
	Wheel
	// Scroll: two-finger or continuous scrolling by DX, DY, in about the
	// pixels of pointer motion; positive is down and right.
	Scroll
)

// Event is an input event. Only the fields of its Kind are set.
type Event struct {
	Kind    Kind
	Time    uint64 // microseconds, monotonic
	Code    uint32
	Pressed bool
	DX, DY  float64
	X, Y    float64
}

// Device opens and closes input devices for libinput: through the seat,
// which grants and revokes access.
type Device interface {
	OpenDevice(path string) (fd, id int, err error)
	CloseDevice(fd, id int)
}

// Touchpad configures touchpads. A nil field keeps libinput's default.
type Touchpad struct {
	// Accel is the pointer speed, from -1 (slowest) to 1 (fastest).
	Accel *float64
	// Tap makes a tap a click.
	Tap *bool
	// DWT disables the touchpad while typing.
	DWT *bool
	// NaturalScroll scrolls the content with the fingers.
	NaturalScroll *bool
}

// Input is a libinput context for the devices of one seat.
type Input struct {
	li       *C.struct_libinput
	udev     *C.struct_udev
	h        cgo.Handle
	dev      Device
	ids      map[int]int // fd -> the seat's device id
	touchpad Touchpad
}

//export dttyInputOpen
func dttyInputOpen(h C.uintptr_t, path *C.char, flags C.int) C.int {
	in := cgo.Handle(h).Value().(*Input)
	fd, id, err := in.dev.OpenDevice(C.GoString(path))
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			return -C.int(errno)
		}
		return -C.int(syscall.EIO)
	}
	in.ids[fd] = id
	return C.int(fd)
}

//export dttyInputClose
func dttyInputClose(h C.uintptr_t, fd C.int) {
	in := cgo.Handle(h).Value().(*Input)
	if id, ok := in.ids[int(fd)]; ok {
		delete(in.ids, int(fd))
		in.dev.CloseDevice(int(fd), id)
	}
}

// New creates a libinput context for the input devices of the seat
// named seat (as seat0), opened through dev, with touchpads configured
// as tp.
func New(seat string, dev Device, tp Touchpad) (*Input, error) {
	in := &Input{dev: dev, ids: map[int]int{}, touchpad: tp}
	in.udev = C.udev_new()
	if in.udev == nil {
		return nil, errors.New("input: cannot create a udev context")
	}
	in.h = cgo.NewHandle(in)
	in.li = C.dtty_input_new(in.udev, C.uintptr_t(in.h))
	if in.li == nil {
		in.h.Delete()
		C.udev_unref(in.udev)
		return nil, errors.New("input: cannot create a libinput context")
	}
	cs := C.CString(seat)
	defer C.free(unsafe.Pointer(cs))
	if C.libinput_udev_assign_seat(in.li, cs) != 0 {
		in.Close()
		return nil, fmt.Errorf("input: cannot use the devices of %s", seat)
	}
	return in, nil
}

// Close closes the devices and the context.
func (in *Input) Close() {
	if in.li == nil {
		return
	}
	C.libinput_unref(in.li)
	C.udev_unref(in.udev)
	in.h.Delete()
	in.li = nil
}

// Fd is the file descriptor to poll; when it is readable, call Read.
func (in *Input) Fd() int { return int(C.libinput_get_fd(in.li)) }

// Suspend closes the devices, when the seat is disabled.
func (in *Input) Suspend() { C.libinput_suspend(in.li) }

// Resume opens the devices again, when the seat is enabled.
func (in *Input) Resume() error {
	if C.libinput_resume(in.li) != 0 {
		return errors.New("input: cannot resume")
	}
	return nil
}

// Read reads what the devices reported and calls fn for each event, in
// order.
func (in *Input) Read(fn func(Event)) error {
	if r := C.libinput_dispatch(in.li); r < 0 {
		return fmt.Errorf("input: %w", syscall.Errno(-r))
	}
	for {
		e := C.libinput_get_event(in.li)
		if e == nil {
			return nil
		}
		if C.libinput_event_get_type(e) == C.LIBINPUT_EVENT_DEVICE_ADDED {
			in.configure(C.libinput_event_get_device(e))
		}
		ev, ok := convert(e)
		C.libinput_event_destroy(e)
		if ok {
			fn(ev)
		}
	}
}

// convert turns a libinput event into an Event, or reports false for
// events dtty does not use (touch, gestures, tablets, switches, and the
// old axis events that the scroll events replace).
func convert(e *C.struct_libinput_event) (Event, bool) {
	switch C.libinput_event_get_type(e) {
	case C.LIBINPUT_EVENT_KEYBOARD_KEY:
		k := C.libinput_event_get_keyboard_event(e)
		pressed := C.libinput_event_keyboard_get_key_state(k) == C.LIBINPUT_KEY_STATE_PRESSED
		// With two keyboards, a key held on both is pressed once and
		// released once for the seat.
		n := C.libinput_event_keyboard_get_seat_key_count(k)
		if (pressed && n != 1) || (!pressed && n != 0) {
			return Event{}, false
		}
		return Event{
			Kind: Key, Time: uint64(C.libinput_event_keyboard_get_time_usec(k)),
			Code: uint32(C.libinput_event_keyboard_get_key(k)), Pressed: pressed,
		}, true
	case C.LIBINPUT_EVENT_POINTER_MOTION:
		p := C.libinput_event_get_pointer_event(e)
		return Event{
			Kind: Motion, Time: uint64(C.libinput_event_pointer_get_time_usec(p)),
			DX: float64(C.libinput_event_pointer_get_dx(p)), DY: float64(C.libinput_event_pointer_get_dy(p)),
		}, true
	case C.LIBINPUT_EVENT_POINTER_MOTION_ABSOLUTE:
		p := C.libinput_event_get_pointer_event(e)
		const scale = 1 << 20
		return Event{
			Kind: Absolute, Time: uint64(C.libinput_event_pointer_get_time_usec(p)),
			X: float64(C.libinput_event_pointer_get_absolute_x_transformed(p, scale)) / scale,
			Y: float64(C.libinput_event_pointer_get_absolute_y_transformed(p, scale)) / scale,
		}, true
	case C.LIBINPUT_EVENT_POINTER_BUTTON:
		p := C.libinput_event_get_pointer_event(e)
		pressed := C.libinput_event_pointer_get_button_state(p) == C.LIBINPUT_BUTTON_STATE_PRESSED
		n := C.libinput_event_pointer_get_seat_button_count(p)
		if (pressed && n != 1) || (!pressed && n != 0) {
			return Event{}, false
		}
		return Event{
			Kind: Button, Time: uint64(C.libinput_event_pointer_get_time_usec(p)),
			Code: uint32(C.libinput_event_pointer_get_button(p)), Pressed: pressed,
		}, true
	case C.LIBINPUT_EVENT_POINTER_SCROLL_WHEEL:
		p := C.libinput_event_get_pointer_event(e)
		ev := Event{Kind: Wheel, Time: uint64(C.libinput_event_pointer_get_time_usec(p))}
		if C.libinput_event_pointer_has_axis(p, C.LIBINPUT_POINTER_AXIS_SCROLL_HORIZONTAL) != 0 {
			ev.DX = float64(C.libinput_event_pointer_get_scroll_value_v120(p, C.LIBINPUT_POINTER_AXIS_SCROLL_HORIZONTAL)) / 120
		}
		if C.libinput_event_pointer_has_axis(p, C.LIBINPUT_POINTER_AXIS_SCROLL_VERTICAL) != 0 {
			ev.DY = float64(C.libinput_event_pointer_get_scroll_value_v120(p, C.LIBINPUT_POINTER_AXIS_SCROLL_VERTICAL)) / 120
		}
		return ev, true
	case C.LIBINPUT_EVENT_POINTER_SCROLL_FINGER, C.LIBINPUT_EVENT_POINTER_SCROLL_CONTINUOUS:
		p := C.libinput_event_get_pointer_event(e)
		ev := Event{Kind: Scroll, Time: uint64(C.libinput_event_pointer_get_time_usec(p))}
		if C.libinput_event_pointer_has_axis(p, C.LIBINPUT_POINTER_AXIS_SCROLL_HORIZONTAL) != 0 {
			ev.DX = float64(C.libinput_event_pointer_get_scroll_value(p, C.LIBINPUT_POINTER_AXIS_SCROLL_HORIZONTAL))
		}
		if C.libinput_event_pointer_has_axis(p, C.LIBINPUT_POINTER_AXIS_SCROLL_VERTICAL) != 0 {
			ev.DY = float64(C.libinput_event_pointer_get_scroll_value(p, C.LIBINPUT_POINTER_AXIS_SCROLL_VERTICAL))
		}
		return ev, true
	}
	return Event{}, false
}

// isTouchpad reports whether a device is a touchpad: one that can tap.
func isTouchpad(d *C.struct_libinput_device) bool {
	return C.libinput_device_config_tap_get_finger_count(d) > 0
}

// configure applies the touchpad settings to a new touchpad. A setting
// the device lacks is skipped.
func (in *Input) configure(d *C.struct_libinput_device) {
	tp := in.touchpad
	if !isTouchpad(d) {
		return
	}
	if tp.Tap != nil {
		v := C.enum_libinput_config_tap_state(C.LIBINPUT_CONFIG_TAP_DISABLED)
		if *tp.Tap {
			v = C.LIBINPUT_CONFIG_TAP_ENABLED
		}
		C.libinput_device_config_tap_set_enabled(d, v)
	}
	if tp.DWT != nil && C.libinput_device_config_dwt_is_available(d) != 0 {
		v := C.enum_libinput_config_dwt_state(C.LIBINPUT_CONFIG_DWT_DISABLED)
		if *tp.DWT {
			v = C.LIBINPUT_CONFIG_DWT_ENABLED
		}
		C.libinput_device_config_dwt_set_enabled(d, v)
	}
	if tp.Accel != nil && C.libinput_device_config_accel_is_available(d) != 0 {
		C.libinput_device_config_accel_set_speed(d, C.double(min(1, max(-1, *tp.Accel))))
	}
	if tp.NaturalScroll != nil && C.libinput_device_config_scroll_has_natural_scroll(d) != 0 {
		v := C.int(0)
		if *tp.NaturalScroll {
			v = 1
		}
		C.libinput_device_config_scroll_set_natural_scroll_enabled(d, v)
	}
}
