package main

import (
	"syscall"
	"unsafe"
)

// termState holds the terminal's original termios settings so they can be
// restored on exit.
type termState struct {
	fd   int
	orig syscall.Termios
}

func ioctl(fd int, req uintptr, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

// enableRawMode puts the terminal into cbreak/raw mode: no line buffering,
// no echo, no signal generation from Ctrl-C (we handle it ourselves), and
// reads unblock as soon as a single byte is available.
func enableRawMode(fd int) (*termState, error) {
	var orig syscall.Termios
	if err := ioctl(fd, syscall.TCGETS, uintptr(unsafe.Pointer(&orig))); err != nil {
		return nil, err
	}
	raw := orig
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if err := ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&raw))); err != nil {
		return nil, err
	}
	return &termState{fd: fd, orig: orig}, nil
}

func (s *termState) restore() {
	_ = ioctl(s.fd, syscall.TCSETS, uintptr(unsafe.Pointer(&s.orig)))
}

type winsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

// getWinsize returns the terminal size in (rows, cols).
func getWinsize(fd int) (rows, cols int, err error) {
	var ws winsize
	if err := ioctl(fd, syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws))); err != nil {
		return 0, 0, err
	}
	return int(ws.Row), int(ws.Col), nil
}
