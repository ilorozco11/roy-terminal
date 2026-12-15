// Package pty supplies one bidirectional native pseudoterminal per Roy pane.
// Commands are literal argv, never strings interpreted by a shell.
package pty

import (
	"io"
	"os"
)

type Pty interface {
	io.ReadWriteCloser
	Resize(columns, rows int) error
	Command(executable string, args ...string) *Cmd
}

// UnixPty has a slave descriptor. The parent closes it after Start so EOF
// reaches the master when the last child descriptor closes.
type UnixPty interface {
	Pty
	Slave() *os.File
}

func validSize(columns, rows int) bool {
	return columns > 0 && rows > 0 && columns <= 32767 && rows <= 32767
}
