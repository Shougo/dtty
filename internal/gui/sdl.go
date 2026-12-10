package gui

/*
#cgo pkg-config: sdl3
#include <stdlib.h>
#include "sdl.h"
*/
import "C"

import (
	"errors"
	"runtime"
	"time"
	"unsafe"
)

func init() {
	// SDL must be driven from the thread that initialized it.
	runtime.LockOSThread()
}

func sdlError(what string) error {
	return errors.New(what + ": " + C.GoString(C.SDL_GetError()))
}

// event is the Go copy of dtty_event.
type event struct {
	typ       uint32
	age       time.Duration // time spent in SDL's queue
	key       uint32
	typed     uint32 // character typed, Shift/CapsLock/AltGr applied
	unshifted uint32 // character typed without modifiers
	mod       uint16
	repeat    bool
	scan      int
	text      string
	x, y      float32
	// SDL_EVENT_MOUSE_WHEEL: the pointer position (x and y are the
	// scroll amounts).
	mouseX, mouseY float32
	button         int
	state          uint32 // SDL_EVENT_MOUSE_MOTION: buttons held
	timestamp      time.Duration
	// SDL_EVENT_TEXT_EDITING
	editStart, editLength int
}

// eventType is e's type, read without flatten, which allocates: the
// type is the first member of every event in the union.
func eventType(e *C.SDL_Event) uint32 {
	return *(*uint32)(unsafe.Pointer(e))
}

func flatten(e *C.SDL_Event) event {
	var o C.dtty_event
	C.dtty_flatten(e, &o)
	ev := event{
		typ:        uint32(o._type),
		age:        time.Duration(o.age_ns),
		key:        uint32(o.key),
		typed:      uint32(o.typed),
		unshifted:  uint32(o.unshifted),
		mod:        uint16(o.mod),
		repeat:     o.repeat != 0,
		scan:       int(o.scancode),
		editStart:  int(o.edit_start),
		editLength: int(o.edit_length),
		x:          float32(o.x),
		y:          float32(o.y),
		button:     int(o.button),
		mouseX:     float32(o.mouse_x),
		mouseY:     float32(o.mouse_y),
		state:      uint32(o.state),
		timestamp:  time.Duration(o.timestamp),
	}
	if ev.typ == C.SDL_EVENT_TEXT_INPUT || ev.typ == C.SDL_EVENT_TEXT_EDITING {
		if p := C.dtty_event_text(e); p != nil {
			ev.text = C.GoString(p)
			C.SDL_free(unsafe.Pointer(p))
		}
	}
	return ev
}

// wake interrupts waitEvent from another goroutine.
func wake() { C.dtty_wake() }
