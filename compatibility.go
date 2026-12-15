package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"runtime"
	"time"
)

// Bump this when a change cannot safely share a live session. Do not use the
// commit for compatibility: even a documentation rebuild has a new revision.
// IPC 5 daemons can still reuse a Codex pane by its start-up UUID.
var ipcABI = "6"
var buildRevision = "local" // release builds set this to the verified checkout SHA

const terminalBackend = "stdlib-preview"

type buildInfo struct {
	Version  string `json:"version"`
	Backend  string `json:"backend"`
	IPC      string `json:"ipc"`
	Revision string `json:"revision"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
}

var validRevision = regexp.MustCompile("^[0-9a-f]{40}$")

func currentBuild() buildInfo {
	revision := buildRevision
	if !validRevision.MatchString(revision) {
		revision = "local"
	}
	return buildInfo{version, terminalBackend, ipcABI, revision, runtime.GOOS, runtime.GOARCH}
}
func (b buildInfo) compatible() bool {
	local := currentBuild()
	b.Revision = local.Revision
	return b == local
}

var errDaemonMismatch = errors.New("incompatible or unversioned Roy daemon; sessions left running. Reattach with the previous binary and finish your work before upgrading")

type clientHello struct {
	Action string
	Build  buildInfo
}

// Authenticate before negotiating. Older daemons ignore the unknown action
// and close without touching panes. Do not retry a refused connection by
// starting or stopping another daemon.
func negotiate(c net.Conn) error {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	defer c.SetDeadline(time.Time{})
	if json.NewEncoder(c).Encode(clientHello{"identify", currentBuild()}) != nil {
		return errDaemonMismatch
	}
	var remote buildInfo
	if json.NewDecoder(io.LimitReader(c, 2048)).Decode(&remote) != nil || !remote.compatible() {
		return errDaemonMismatch
	}
	return nil
}

// The caller continues with this same scanner so no buffered input is lost.
func acceptClient(c net.Conn, scanner *bufio.Scanner) bool {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	defer c.SetDeadline(time.Time{})
	var hello clientHello
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &hello) != nil {
		return false
	}
	if hello.Action != "identify" {
		if hello.Action == "tui" {
			_, _ = io.WriteString(c, "\x01Incompatible Roy client; open the matching executable. Sessions left running.\r\n")
		}
		return false
	}
	return json.NewEncoder(c).Encode(currentBuild()) == nil && hello.Build.compatible()
}

var toolNames = [...]string{"shell", "claude", "codex", "ssh"}

type toolReport struct {
	Build     buildInfo
	Available [len(toolNames)]bool
}

func inspectTools() toolReport {
	r := toolReport{Build: currentBuild()}
	for i, name := range toolNames {
		_, _, e := commandSpec(name, nil)
		r.Available[i] = e == nil
	}
	return r
}

// No raw errors, command paths, provider arguments, environment or credentials.
func (r toolReport) print(w io.Writer, source string) {
	b := currentBuild()
	if validRevision.MatchString(r.Build.Revision) {
		b.Revision = r.Build.Revision[:12]
	} else {
		b.Revision = "local"
	}
	fmt.Fprintf(w, "%s: Roy Terminal %s %s/%s %s IPC %s build %s\n", source, b.Version, b.OS, b.Arch, b.Backend, b.IPC, b.Revision)
	for i, tool := range toolNames {
		state := "not detected"
		if r.Available[i] {
			state = "available"
		}
		fmt.Fprintf(w, "  %s: %s\n", tool, state)
	}
}

// Doctor is observational: never launch a provider or a daemon to probe it.
func doctor(w io.Writer) {
	client := inspectTools()
	client.print(w, "client")
	c, err := connect()
	if err != nil {
		switch {
		case errors.Is(err, errDaemonMismatch):
			fmt.Fprintln(w, "daemon:", errDaemonMismatch)
		case os.IsNotExist(err):
			fmt.Fprintln(w, "daemon: not running")
		default:
			fmt.Fprintln(w, "daemon: unavailable")
		}
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	var remote toolReport
	if json.NewEncoder(c).Encode(request{Action: "doctor"}) != nil ||
		json.NewDecoder(io.LimitReader(c, 2048)).Decode(&remote) != nil || !remote.Build.compatible() {
		fmt.Fprintln(w, "daemon: diagnostics unavailable")
		return
	}
	remote.print(w, "daemon")
	if client.Available != remote.Available {
		fmt.Fprintln(w, "Tool availability differs. Managed tabs use the daemon environment; save work before restarting.")
	}
}
