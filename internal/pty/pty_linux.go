package pty

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"
)

type Cmd = exec.Cmd

type terminal struct {
	*os.File // nonblocking master, registered with the Go poller
	slave    *os.File
}

func masterIoctl(file *os.File, op uintptr, ptr unsafe.Pointer) error {
	raw, err := file.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	err = raw.Control(func(fd uintptr) {
		for {
			_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, op, uintptr(ptr))
			if errno != syscall.EINTR {
				break
			}
		}
	})
	if err != nil {
		return err
	}
	if errno != 0 {
		return os.NewSyscallError("ioctl(ptmx)", errno)
	}
	return nil
}

func New() (Pty, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var n uint32
	if err = masterIoctl(master, syscall.TIOCSPTLCK, unsafe.Pointer(&n)); err != nil {
		master.Close()
		return nil, err
	}
	if err = masterIoctl(master, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		master.Close()
		return nil, err
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.FormatUint(uint64(n), 10), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	return &terminal{File: master, slave: slave}, nil
}

func (t *terminal) Slave() *os.File { return t.slave }
func (t *terminal) Close() error {
	_ = t.slave.Close()
	return t.File.Close()
}
func (t *terminal) Resize(columns, rows int) error {
	if !validSize(columns, rows) {
		return syscall.EINVAL
	}
	// Kernel struct winsize is four unsigned shorts, rows first.
	size := [4]uint16{uint16(rows), uint16(columns)}
	return masterIoctl(t.File, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
}
func (t *terminal) Command(executable string, args ...string) *Cmd {
	c := exec.Command(executable, args...)
	c.Stdin, c.Stdout, c.Stderr = t.slave, t.slave, t.slave
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	return c
}
