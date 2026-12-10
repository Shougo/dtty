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

func TestPasswordInput(t *testing.T) {
	// The program turns echo off, says so, waits for a line, turns echo
	// back on and says so again.
	cmd := exec.Command("sh", "-c", "stty -echo; echo off; read x; stty echo; echo on; read y")
	m, err := Start(cmd, Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	defer cmd.Process.Kill()
	waitFor := func(want string) {
		t.Helper()
		var out bytes.Buffer
		buf := make([]byte, 256)
		for !bytes.Contains(out.Bytes(), []byte(want)) {
			n, err := m.Read(buf)
			if err != nil {
				t.Fatalf("read: %v (got %q)", err, out.String())
			}
			out.Write(buf[:n])
		}
	}
	waitFor("off")
	if !PasswordInput(m) {
		t.Error("echo off in canonical mode: not password input")
	}
	m.Write([]byte("secret\n"))
	waitFor("on")
	if PasswordInput(m) {
		t.Error("echo on: still password input")
	}
	m.Write([]byte("\n"))
	cmd.Wait()
}
