package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func platformDaemon(c *exec.Cmd)   { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
func consoleMode() (func(), error) { return func() {}, nil }
func lockFile(f *os.File) error    { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
func checkOwner(info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return errors.New("Roy state must be a private directory, mode 0700")
	}
	return nil
}
