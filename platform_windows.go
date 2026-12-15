package main

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"roy-terminal/internal/term"
)

func platformDaemon(c *exec.Cmd) {
	const createNoWindow = 0x08000000
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP}
}
func consoleMode() (func(), error) {
	fd := int(os.Stdout.Fd())
	saved, err := term.EnableOutput(fd)
	if err != nil {
		return nil, err
	}
	return func() { _ = term.Restore(fd, saved) }, nil
}

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func lockFile(f *os.File) error {
	const exclusive, failImmediately = 2, 1
	var offset syscall.Overlapped
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var lockErr error
	err = raw.Control(func(fd uintptr) {
		ok, _, e := lockFileEx.Call(fd, exclusive|failImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&offset)))
		if ok == 0 {
			lockErr = os.NewSyscallError("LockFileEx", e)
		}
	})
	if err != nil {
		return err
	}
	return lockErr
}
func checkOwner(info os.FileInfo) error { return nil } // private user profile ACLs
