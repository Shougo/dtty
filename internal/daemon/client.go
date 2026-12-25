package daemon

import (
	"fmt"
	"net"
	"os"
	"syscall"

	"github.com/Shougo/dtty/internal/wire"
)

// client is a connected front end, as Run sees it.
type client struct {
	q       *queue
	written chan struct{} // closed when the writer is done

	size    wire.Size
	hasSize bool
	// focused is set while the client's window has the keyboard focus.
	focused bool

	// attached is set once the client was sent its snapshot.
	attached bool
	// inFlight is set while a frame waits for the client's Ack (4.7).
	inFlight bool
	// dirty are the rows changed since the client's last frame.
	dirty []bool
	// sent is the state of the client's last frame.
	sent                       state
	titleSeq, bellSeq, attnSeq uint64
	imageGen                   uint64
	// bitmaps are the ids of the bitmaps the client holds.
	bitmaps map[uint64]bool
}

func newClient(conn net.Conn) *client {
	return &client{q: newQueue(), written: make(chan struct{})}
}

// markDirty records rows the client has not been sent. A grid of
// another height makes every row dirty.
func (c *client) markDirty(rows []int, height int) {
	if len(c.dirty) != height {
		c.dirty = make([]bool, height)
		c.markAll()
		return
	}
	for _, r := range rows {
		c.dirty[r] = true
	}
}

func (c *client) markAll() {
	for i := range c.dirty {
		c.dirty[i] = true
	}
}

// checkPeer refuses connections from and to other users. The socket's
// directory is 0700 already (4.11); this is the second lock. For a
// client it is the first: without $XDG_RUNTIME_DIR the directory is in
// /tmp, where another user may have made it, with a socket that would
// get what is typed.
func checkPeer(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return nil
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	var cred *syscall.Ucred
	var serr error
	if err := raw.Control(func(fd uintptr) {
		cred, serr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return err
	}
	if serr != nil {
		return serr
	}
	if int(cred.Uid) != os.Getuid() {
		return fmt.Errorf("peer uid %d", cred.Uid)
	}
	return nil
}
