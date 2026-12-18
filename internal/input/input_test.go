package input

import (
	"os"
	"syscall"
	"testing"
)

// devices opens devices directly, as the noop seat does.
type devices struct{ opened, closed int }

func (d *devices) OpenDevice(path string) (int, int, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return -1, -1, err
	}
	defer f.Close()
	d.opened++
	fd, err := syscall.Dup(int(f.Fd()))
	return fd, d.opened, err
}

func (d *devices) CloseDevice(fd, id int) {
	d.closed++
	syscall.Close(fd)
}

// A context for a seat without input devices (as in CI) starts, reads
// nothing and closes.
func TestNoDevices(t *testing.T) {
	d := &devices{}
	in, err := New("seat-dtty-test", d, Settings{})
	if err != nil {
		t.Skipf("no libinput context: %v", err)
	}
	if in.Fd() < 0 {
		t.Fatal("no fd to poll")
	}
	n := 0
	if err := in.Read(func(Event) { n++ }); err != nil {
		t.Fatal(err)
	}
	in.Suspend()
	if err := in.Resume(); err != nil {
		t.Fatal(err)
	}
	in.Close()
	if d.opened != d.closed {
		t.Fatalf("%d devices opened, %d closed", d.opened, d.closed)
	}
}
