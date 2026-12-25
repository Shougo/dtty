// Package pty starts a program on a pseudo terminal. It uses only the
// standard library (/dev/ptmx and ioctls), so dtty needs no pty module.
package pty

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// Size is a terminal size in cells and pixels.
type Size struct {
	Cols, Rows int
	// Width and Height are the size of the text area in pixels, for
	// programs that ask the kernel (TIOCGWINSZ) instead of the terminal.
	Width, Height int
}

// ioctl does not use f.Fd, which would put f in blocking mode: a Read
// could not be given a deadline then, and Close would leave the pty open
// until the Read returned.
func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var e syscall.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	}); err != nil {
		return err
	}
	if e != 0 {
		return e
	}
	return nil
}

// open returns the master side of a new pty and the path of its slave.
func open() (*os.File, string, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", err
	}
	var unlock int32
	if err := ioctl(master, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		master.Close()
		return nil, "", fmt.Errorf("unlockpt: %w", err)
	}
	var n uint32
	if err := ioctl(master, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		master.Close()
		return nil, "", fmt.Errorf("ptsname: %w", err)
	}
	return master, fmt.Sprintf("/dev/pts/%d", n), nil
}

// SetSize tells the program on the pty its new size (it gets SIGWINCH).
func SetSize(master *os.File, s Size) error {
	ws := struct{ row, col, xpixel, ypixel uint16 }{
		uint16(s.Rows), uint16(s.Cols), uint16(s.Width), uint16(s.Height),
	}
	return ioctl(master, syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

// Start runs cmd with a new pty as its controlling terminal and its
// standard input, output and error, and returns the master side. The
// caller reads the program's output from it and writes input to it.
func Start(cmd *exec.Cmd, size Size) (*os.File, error) {
	master, name, err := open()
	if err != nil {
		return nil, err
	}
	if err := SetSize(master, size); err != nil {
		master.Close()
		return nil, err
	}
	slave, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	defer slave.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	// A new session whose controlling terminal is the pty (fd 0 in the
	// child), so that job control and ^C work.
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.SysProcAttr.Ctty = 0
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}

// Available returns how many bytes can be read from the master without
// waiting (FIONREAD), or 0 when it cannot tell.
func Available(master *os.File) int {
	var n int32
	if ioctl(master, syscall.TIOCINQ, unsafe.Pointer(&n)) != nil {
		return 0
	}
	return int(n)
}

// PasswordInput reports whether the program on the pty is probably
// reading a password: the line discipline is in canonical (line) mode
// with echo off, as getpass, sudo, ssh and "read -s" set it. Shells and
// editors turn canonical mode off while they edit a line, so they do not
// count. Ghostty and WezTerm use the same test. On Linux the master side
// reports the slave side's termios (tty_mode_ioctl uses the linked tty).
//
// It cannot see a pty further away, such as one on an ssh server or in
// tmux.
func PasswordInput(master *os.File) bool {
	var t syscall.Termios
	if ioctl(master, syscall.TCGETS, unsafe.Pointer(&t)) != nil {
		return false
	}
	return t.Lflag&syscall.ICANON != 0 && t.Lflag&syscall.ECHO == 0
}
