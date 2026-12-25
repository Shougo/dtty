package wire

import (
	"encoding/binary"
	"fmt"
	"io"
)

// MaxMessage bounds a message's length. The largest message is a
// Bitmap, in RGBA: libghostty takes images of up to 10000x10000 pixels.
const MaxMessage = 10000*10000*4 + 1024

// Append appends m, framed, to b.
func Append(b []byte, m Msg) []byte {
	start := len(b)
	b = append(b, 0, 0, 0, 0, byte(m.Type()))
	e := encoder{b: b}
	m.put(&e)
	binary.BigEndian.PutUint32(e.b[start:], uint32(len(e.b)-start-4))
	return e.b
}

// Write writes m to w in one Write call.
func Write(w io.Writer, m Msg) error {
	_, err := w.Write(Append(nil, m))
	return err
}

// Decode decodes one message's type and payload: what follows the
// length. The message does not keep p.
func Decode(p []byte) (Msg, error) {
	if len(p) < 1 {
		return nil, errShort
	}
	t := Type(p[0])
	m := newMsg(t)
	if m == nil {
		return nil, fmt.Errorf("wire: unknown message type %d", t)
	}
	d := decoder{b: p[1:]}
	m.get(&d)
	if d.err != nil {
		return nil, fmt.Errorf("type %d: %w", t, d.err)
	}
	if len(d.b) != 0 {
		return nil, fmt.Errorf("wire: type %d: %d bytes left over", t, len(d.b))
	}
	return m, nil
}

// Reader reads messages from a stream.
type Reader struct {
	r   io.Reader
	buf []byte
}

// NewReader returns a Reader of r. r should be buffered: a Reader makes
// two reads per message.
func NewReader(r io.Reader) *Reader { return &Reader{r: r} }

// Read returns the next message. At the end of the stream between
// messages it returns io.EOF; inside a message, io.ErrUnexpectedEOF.
func (r *Reader) Read() (Msg, error) {
	var h [4]byte
	if _, err := io.ReadFull(r.r, h[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(h[:])
	if n < 1 || n > MaxMessage {
		return nil, fmt.Errorf("wire: message length %d", n)
	}
	if cap(r.buf) < int(n) {
		r.buf = make([]byte, n)
	}
	p := r.buf[:n]
	if _, err := io.ReadFull(r.r, p); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	// Do not keep a bitmap's worth of buffer for small messages.
	if cap(r.buf) > 1<<20 {
		r.buf = nil
	}
	return Decode(p)
}
