// Package term provides the terminal controls used by the Roy client.
package term

import (
	"os"
	"syscall"
	"unsafe"
)

// Go's syscall package registers kernel32.dll for System32-only loading.
var kernel = syscall.NewLazyDLL("kernel32.dll")
var setMode = kernel.NewProc("SetConsoleMode")
var screenInfo = kernel.NewProc("GetConsoleScreenBufferInfo")

type State struct{ mode uint32 }

func IsTerminal(fd int) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(fd), &mode) == nil
}

func GetSize(fd int) (int, int, error) {
	// CONSOLE_SCREEN_BUFFER_INFO: use the visible window, not scrollback.
	var s struct {
		Width, Height, CursorX, CursorY int16
		Attributes                      uint16
		Left, Top, Right, Bottom        int16
		MaxX, MaxY                      int16
	}
	ok, _, err := screenInfo.Call(uintptr(fd), uintptr(unsafe.Pointer(&s)))
	if ok == 0 {
		return 0, 0, os.NewSyscallError("GetConsoleScreenBufferInfo", err)
	}
	return int(s.Right) - int(s.Left) + 1, int(s.Bottom) - int(s.Top) + 1, nil
}

func change(fd int, clear, set uint32) (*State, error) {
	var old State
	if err := syscall.GetConsoleMode(syscall.Handle(fd), &old.mode); err != nil {
		return nil, err
	}
	if err := setConsoleMode(fd, old.mode&^clear|set); err != nil {
		return nil, err
	}
	return &old, nil
}
func setConsoleMode(fd int, mode uint32) error {
	ok, _, err := setMode.Call(uintptr(fd), uintptr(mode))
	if ok == 0 {
		return os.NewSyscallError("SetConsoleMode", err)
	}
	return nil
}
func MakeRaw(fd int) (*State, error) {
	// QuickEdit can freeze a pane on click. EXTENDED_FLAGS is required
	// for changing it. VT_INPUT passes arrows and function keys as escapes.
	const (
		processed       = 0x1
		line            = 0x2
		echo            = 0x4
		window          = 0x8
		mouse           = 0x10
		quickEdit       = 0x40
		extended        = 0x80
		virtualTerminal = 0x200
	)
	return change(fd, processed|line|echo|window|mouse|quickEdit, extended|virtualTerminal)
}
func EnableOutput(fd int) (*State, error) {
	const processed, virtualTerminal = 1, 4
	return change(fd, 0, processed|virtualTerminal)
}
func Restore(fd int, s *State) error { return setConsoleMode(fd, s.mode) }
