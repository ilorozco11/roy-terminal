package pty

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

var (
	initAttrs   = kernel.NewProc("InitializeProcThreadAttributeList")
	setAttr     = kernel.NewProc("UpdateProcThreadAttribute")
	deleteAttrs = kernel.NewProc("DeleteProcThreadAttributeList")
)

type Cmd struct {
	Dir          string
	Env          []string
	Process      *os.Process
	ProcessState *os.ProcessState
	argv         []string
	term         *terminal
}

func (c *Cmd) Start() error {
	if c.Process != nil {
		return errors.New("process already started")
	}
	if err := c.term.start(c); err != nil {
		_ = c.term.Close()
		return err
	}
	return nil
}
func (c *Cmd) Wait() error {
	if c.Process == nil {
		return errors.New("process has not started")
	}
	state, err := c.Process.Wait()
	if err != nil {
		return err
	}
	c.ProcessState = state
	if !state.Success() {
		return &exec.ExitError{ProcessState: state}
	}
	return nil
}

func envBlock(env []string) ([]uint16, error) {
	if env == nil {
		env = os.Environ()
	}
	vars := append([]string(nil), env...)
	sort.SliceStable(vars, func(i, j int) bool { return strings.ToUpper(vars[i]) < strings.ToUpper(vars[j]) })
	result := make([]uint16, 0, 256)
	for _, v := range vars {
		if v == "" {
			return nil, syscall.EINVAL
		}
		encoded, err := syscall.UTF16FromString(v)
		if err != nil {
			return nil, err
		}
		result = append(result, encoded...)
	}
	if len(result) == 0 {
		result = append(result, 0)
	}
	return append(result, 0), nil
}

func commandLine(argv []string) (*uint16, error) {
	escaped := make([]string, len(argv))
	for i, arg := range argv {
		escaped[i] = syscall.EscapeArg(arg)
	}
	// CreateProcessW may edit its command-line buffer.
	return syscall.UTF16PtrFromString(strings.Join(escaped, " "))
}

// The extra pointer extends STARTUPINFOW to STARTUPINFOEXW.
type startup struct {
	syscall.StartupInfo
	attrs *uintptr
}

func (c *Cmd) launch(pc uintptr) error {
	const (
		extendedStartupInfo    = 0x80000
		pseudoConsoleAttribute = 0x20016
	)
	if !filepath.IsAbs(c.argv[0]) || !strings.EqualFold(filepath.Ext(c.argv[0]), ".exe") {
		return errors.New("ConPTY requires an absolute executable path")
	}
	exe, err := syscall.UTF16PtrFromString(c.argv[0])
	if err != nil {
		return err
	}
	line, err := commandLine(c.argv)
	if err != nil {
		return err
	}
	env, err := envBlock(c.Env)
	if err != nil {
		return err
	}
	var dir *uint16
	if c.Dir != "" {
		dir, err = syscall.UTF16PtrFromString(c.Dir)
		if err != nil {
			return err
		}
	}
	// The first call obtains the byte count and intentionally fails with
	// ERROR_INSUFFICIENT_BUFFER. Keep pointer alignment and lifetime through
	// DeleteProcThreadAttributeList.
	var size uintptr
	_, _, err = initAttrs.Call(0, 1, 0, uintptr(unsafe.Pointer(&size)))
	if err != syscall.ERROR_INSUFFICIENT_BUFFER || size == 0 {
		return os.NewSyscallError("InitializeProcThreadAttributeList(size)", err)
	}
	word := unsafe.Sizeof(uintptr(0))
	buf := make([]uintptr, (size+word-1)/word)
	info := startup{attrs: &buf[0]}
	info.Cb = uint32(unsafe.Sizeof(info))
	// Explicitly clear all three standard handles at process creation.
	// Otherwise Windows can propagate the daemon's redirected pipes even
	// with bInheritHandles=false, bypassing the attached pseudoconsole.
	// Leave StdInput/StdOutput/StdErr at zero for the console to initialize.
	info.Flags = syscall.STARTF_USESTDHANDLES
	ok, _, err := initAttrs.Call(uintptr(unsafe.Pointer(info.attrs)), 1, 0, uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return os.NewSyscallError("InitializeProcThreadAttributeList", err)
	}
	defer func() { deleteAttrs.Call(uintptr(unsafe.Pointer(info.attrs))); runtime.KeepAlive(buf) }()
	// Unlike most attributes this one takes the HPCON value, not &HPCON.
	ok, _, err = setAttr.Call(uintptr(unsafe.Pointer(info.attrs)), 0, pseudoConsoleAttribute, pc, word, 0, 0)
	if ok == 0 {
		return os.NewSyscallError("UpdateProcThreadAttribute(ConPTY)", err)
	}

	var child syscall.ProcessInformation
	err = syscall.CreateProcess(exe, line, nil, nil, false, extendedStartupInfo|syscall.CREATE_UNICODE_ENVIRONMENT, &env[0], dir, &info.StartupInfo, &child)
	if err != nil {
		return os.NewSyscallError("CreateProcessW", err)
	}
	defer syscall.CloseHandle(child.Thread)
	defer syscall.CloseHandle(child.Process)
	// Keep the original handle open until Go has its own, preventing PID reuse.
	c.Process, err = os.FindProcess(int(child.ProcessId))
	if err != nil {
		_ = syscall.TerminateProcess(child.Process, 1)
	}
	return err
}
