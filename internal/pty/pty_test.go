package pty

import (
	"bytes"
	"os/exec"
	"testing"
)

func TestStart(t *testing.T) {
	cmd := exec.Command("sh", "-c", "stty size; tty -s && echo tty; read x; echo got $x")
	m, err := Start(cmd, Size{Cols: 33, Rows: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Write([]byte("hi\n")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	buf := make([]byte, 1024)
	for {
		n, err := m.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break // EIO once the program has exited
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"7 33", "tty", "got hi"} {
		if !bytes.Contains(out.Bytes(), []byte(want)) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}
