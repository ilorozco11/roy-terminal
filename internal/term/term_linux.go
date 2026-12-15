// Package term provides the terminal controls used by the Roy client.
package term

import (
	"syscall"
	"unsafe"
)

type State struct{ settings syscall.Termios }

func ioctl(fd int, request uintptr, value unsafe.Pointer) error {
	for {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(value))
		if errno == 0 {
			return nil
		}
		if errno != syscall.EINTR {
			return errno
		}
	}
}

func IsTerminal(fd int) bool {
	var t syscall.Termios
	return ioctl(fd, syscall.TCGETS, unsafe.Pointer(&t)) == nil
}

type window struct{ rows, columns, x, y uint16 }

func GetSize(fd int) (int, int, error) {
	var w window
	err := ioctl(fd, syscall.TIOCGWINSZ, unsafe.Pointer(&w))
	return int(w.columns), int(w.rows), err
}

func MakeRaw(fd int) (*State, error) {
	var original State
	if err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&original.settings)); err != nil {
		return nil, err
	}
	raw := original.settings
	// cfmakeraw; pass Ctrl+C, escape sequences, and UTF-8 to the focused pane.
	raw.Iflag &^= syscall.IXON | syscall.ICRNL | syscall.INLCR | syscall.IGNCR |
		syscall.ISTRIP | syscall.PARMRK | syscall.BRKINT | syscall.IGNBRK
	raw.Oflag &^= syscall.OPOST
	raw.Cflag = (raw.Cflag &^ (syscall.PARENB | syscall.CSIZE)) | syscall.CS8
	raw.Lflag &^= syscall.ICANON | syscall.ISIG | syscall.IEXTEN | syscall.ECHO | syscall.ECHONL
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	if err := ioctl(fd, syscall.TCSETS, unsafe.Pointer(&raw)); err != nil {
		return nil, err
	}
	return &original, nil
}

func Restore(fd int, s *State) error {
	return ioctl(fd, syscall.TCSETS, unsafe.Pointer(&s.settings))
}
