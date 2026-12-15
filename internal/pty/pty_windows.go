package pty

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// ConPTY requires Windows 10 version 1809+ and two synchronous pipes.
// Go registers kernel32.dll as a system DLL. Do not load an app-local copy.
var (
	kernel    = syscall.NewLazyDLL("kernel32.dll")
	createPC  = kernel.NewProc("CreatePseudoConsole")
	resizePC  = kernel.NewProc("ResizePseudoConsole")
	closePC   = kernel.NewProc("ClosePseudoConsole")
	releasePC = kernel.NewProc("ReleasePseudoConsole") // optional, Windows 11 24H2+
)

type terminal struct {
	mu               sync.Mutex // ConPTY lifetime and Resize only. Never serialize Read with Write.
	pc               uintptr
	size             uintptr
	closed, draining bool
	reader, writer   *os.File
	pcIn, pcOut      syscall.Handle
}

func New() (Pty, error) {
	for _, proc := range []*syscall.LazyProc{createPC, resizePC, closePC} {
		if err := proc.Find(); err != nil {
			return nil, fmt.Errorf("ConPTY unavailable (Windows 10 1809+ required): %w", err)
		}
	}
	t := &terminal{size: coord(80, 24)}
	// nil SECURITY_ATTRIBUTES: neither the child nor other concurrently
	// launched commands should inherit host endpoints.
	var read, write syscall.Handle
	if err := syscall.CreatePipe(&t.pcIn, &write, nil, 0); err != nil {
		return nil, err
	}
	if err := syscall.CreatePipe(&read, &t.pcOut, nil, 0); err != nil {
		syscall.CloseHandle(t.pcIn)
		syscall.CloseHandle(write)
		return nil, err
	}
	t.reader = os.NewFile(uintptr(read), "conpty-output")
	t.writer = os.NewFile(uintptr(write), "conpty-input")
	return t, nil
}

func coord(x, y int) uintptr { return uintptr(x) | uintptr(y)<<16 }

func (t *terminal) Resize(columns, rows int) error {
	if !validSize(columns, rows) {
		return syscall.EINVAL
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.draining {
		return os.ErrClosed
	}
	size := coord(columns, rows)
	// Start creates it at the exact requested size, without an 80x24 frame.
	if t.pc != 0 && size != t.size {
		hr, _, _ := resizePC.Call(t.pc, size)
		if int32(hr) < 0 {
			return fmt.Errorf("ResizePseudoConsole: HRESULT 0x%08x", uint32(hr))
		}
	}
	t.size = size
	return nil
}

func (t *terminal) Read(buf []byte) (int, error)  { return t.reader.Read(buf) }
func (t *terminal) Write(buf []byte) (int, error) { return t.writer.Write(buf) }

func (t *terminal) closePeers() {
	if t.pcIn != 0 {
		syscall.CloseHandle(t.pcIn)
		t.pcIn = 0
	}
	if t.pcOut != 0 {
		syscall.CloseHandle(t.pcOut)
		t.pcOut = 0
	}
}

// BeginOutputDrain is called once the launcher exits. It never closes the
// host pipes; the pane reader must remain able to consume the final frame.
func (t *terminal) BeginOutputDrain() {
	t.beginOutputDrain(releasePC)
}

func (t *terminal) beginOutputDrain(release *syscall.LazyProc) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.draining || t.pc == 0 {
		return
	}
	t.draining = true
	// Since 24H2, release the host's keep-alive reference. When the last
	// console client exits, the reader sees EOF. Close still owns the HPCON.
	if release != nil && release.Find() == nil {
		if hr, _, _ := release.Call(t.pc); int32(hr) == 0 {
			return
		}
	}
	// Older ConPTY cannot signal EOF until ClosePseudoConsole. Transfer
	// responsibility for the handle under the lock; an independent reader
	// drains while the synchronous close runs. The pane deadline (or a
	// manual stop) can still close the pipes without waiting for this call.
	pc := t.pc
	t.pc = 0
	go closePC.Call(pc)
}

func (t *terminal) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.closePeers()
	pc := t.pc
	t.pc = 0
	t.mu.Unlock()
	// Break the output channel before teardown. On older Windows builds
	// ClosePseudoConsole otherwise waits indefinitely for its final frame.
	// os.File.Close on a pipe cancels pending I/O via CancelIoEx.
	_ = t.reader.Close()
	_ = t.writer.Close()
	if pc != 0 {
		closePC.Call(pc)
	}
	return nil
}

func (t *terminal) Command(executable string, args ...string) *Cmd {
	return &Cmd{term: t, argv: append([]string{executable}, args...)}
}

func (t *terminal) start(c *Cmd) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.pcIn == 0 {
		return os.ErrClosed
	}
	defer t.closePeers()
	var pc uintptr
	hr, _, _ := createPC.Call(t.size, uintptr(t.pcIn), uintptr(t.pcOut), 0, uintptr(unsafe.Pointer(&pc)))
	if int32(hr) < 0 {
		return fmt.Errorf("CreatePseudoConsole: HRESULT 0x%08x", uint32(hr))
	}
	t.pc = pc
	return c.launch(pc)
}
