// Package wire is the protocol between a dtty session daemon and its
// clients (docs/vt-design.md, 4.5 to 4.9): typed messages, each sent as
//
//	length (u32, big endian) | type (u8) | payload
//
// where length counts the type byte and the payload. Integers in the
// payload are varints; strings and byte slices are a uvarint length and
// the bytes. Daemon and clients are always the same build, so there is
// no versioning beyond the Hello message: a mismatch closes the
// connection.
//
// The package has no dependency on libghostty or on any graphics
// library, so that it can be tested on its own.
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// errShort is returned when a payload ends before a message does.
var errShort = errors.New("wire: message too short")

// encoder appends a payload to a byte slice.
type encoder struct{ b []byte }

func (e *encoder) u8(v uint8)       { e.b = append(e.b, v) }
func (e *encoder) uvarint(v uint64) { e.b = binary.AppendUvarint(e.b, v) }
func (e *encoder) varint(v int64)   { e.b = binary.AppendVarint(e.b, v) }
func (e *encoder) int(v int)        { e.varint(int64(v)) }
func (e *encoder) f64(v float64)    { e.b = binary.LittleEndian.AppendUint64(e.b, math.Float64bits(v)) }

func (e *encoder) bool(v bool) {
	if v {
		e.u8(1)
	} else {
		e.u8(0)
	}
}

func (e *encoder) str(s string) {
	e.uvarint(uint64(len(s)))
	e.b = append(e.b, s...)
}

func (e *encoder) bytes(p []byte) {
	e.uvarint(uint64(len(p)))
	e.b = append(e.b, p...)
}

// rgb appends a 24-bit color as three bytes.
func (e *encoder) rgb(c uint32) { e.b = append(e.b, byte(c>>16), byte(c>>8), byte(c)) }

// decoder reads a payload. The first error sticks: later reads return
// zero values, and the caller checks err once at the end.
type decoder struct {
	b   []byte
	err error
}

func (d *decoder) fail(err error) {
	if d.err == nil {
		d.err = err
	}
	d.b = nil
}

func (d *decoder) u8() uint8 {
	if len(d.b) < 1 {
		d.fail(errShort)
		return 0
	}
	v := d.b[0]
	d.b = d.b[1:]
	return v
}

func (d *decoder) uvarint() uint64 {
	v, n := binary.Uvarint(d.b)
	if n <= 0 {
		d.fail(errShort)
		return 0
	}
	d.b = d.b[n:]
	return v
}

func (d *decoder) varint() int64 {
	v, n := binary.Varint(d.b)
	if n <= 0 {
		d.fail(errShort)
		return 0
	}
	d.b = d.b[n:]
	return v
}

// int reads a varint that must fit an int32: sizes, positions and
// counts in dtty are far below that, and the bound keeps a corrupt
// message from asking for huge allocations through arithmetic.
func (d *decoder) int() int {
	v := d.varint()
	if v < math.MinInt32 || v > math.MaxInt32 {
		d.fail(fmt.Errorf("wire: integer %d out of range", v))
		return 0
	}
	return int(v)
}

// count reads a non-negative count of items that each take at least
// min bytes, and checks that the rest of the payload can hold them.
func (d *decoder) count(min int) int {
	v := d.uvarint()
	if d.err != nil {
		return 0
	}
	if v > uint64(len(d.b)/max(min, 1)) {
		d.fail(fmt.Errorf("wire: count %d larger than the message", v))
		return 0
	}
	return int(v)
}

func (d *decoder) f64() float64 {
	if len(d.b) < 8 {
		d.fail(errShort)
		return 0
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(d.b))
	d.b = d.b[8:]
	return v
}

func (d *decoder) bool() bool {
	switch d.u8() {
	case 0:
		return false
	case 1:
		return true
	}
	d.fail(errors.New("wire: bad boolean"))
	return false
}

// raw returns the next n bytes, borrowed from the payload.
func (d *decoder) raw(n int) []byte {
	if n < 0 || n > len(d.b) {
		d.fail(errShort)
		return nil
	}
	v := d.b[:n:n]
	d.b = d.b[n:]
	return v
}

func (d *decoder) str() string { return string(d.raw(d.count(1))) }

// bytes returns a copy of a byte slice, since the payload is reused.
func (d *decoder) bytes() []byte {
	p := d.raw(d.count(1))
	if p == nil {
		return nil
	}
	return append([]byte(nil), p...)
}

func (d *decoder) rgb() uint32 {
	p := d.raw(3)
	if p == nil {
		return 0
	}
	return uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
}
