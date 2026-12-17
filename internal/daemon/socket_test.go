package daemon

import (
	"errors"
	"net"
	"os"
	"reflect"
	"testing"
)

func TestListen(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	ln, err := Listen("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Listen("a"); !errors.Is(err, ErrRunning) {
		t.Errorf("second Listen: %v, want ErrRunning", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if names, err := List(); err != nil || !reflect.DeepEqual(names, []string{"a"}) {
		t.Errorf("List = %v, %v", names, err)
	}
	ln.Close()
	if _, err := os.Stat(SocketPath("a")); !os.IsNotExist(err) {
		t.Errorf("socket left after Close: %v", err)
	}
	if names, _ := List(); len(names) != 0 {
		t.Errorf("List after Close = %v", names)
	}
}

// TestStaleSocket: a socket left by a daemon that was killed is
// replaced.
func TestStaleSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if _, err := mkdir(); err != nil {
		t.Fatal(err)
	}
	old, err := net.Listen("unix", SocketPath("b"))
	if err != nil {
		t.Fatal(err)
	}
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	old.Close() // the file stays; connecting is refused
	if _, err := Dial("b"); err == nil {
		t.Fatal("dialed a closed socket")
	}
	ln, err := Listen("b")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	c, err := Dial("b")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestCheckName(t *testing.T) {
	for _, n := range []string{"", ".", "..", ".hidden", "a/b", "a\x00"} {
		if CheckName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
	for _, n := range []string{"main", "work-1", "日本"} {
		if err := CheckName(n); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
}

func TestDirPrivate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	os.Mkdir(dir+"/dtty", 0o755)
	if _, err := Listen("c"); err == nil {
		t.Error("listened in a directory others can read")
	}
}
