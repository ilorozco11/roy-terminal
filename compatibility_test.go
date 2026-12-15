package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIPCGenerationGuard(t *testing.T) {
	for _, key := range []string{"same", "new-revision", "different-version", "other-backend", "other-abi", "legacy"} {
		t.Run(key, func(t *testing.T) {
			c, server := net.Pipe()
			defer c.Close()
			remote := currentBuild()
			switch key {
			case "new-revision":
				remote.Revision = strings.Repeat("a", 40)
			case "different-version":
				remote.Version += ".other"
			case "other-backend":
				remote.Backend += "-other"
			case "other-abi":
				remote.IPC += "-other"
			}
			probed := make(chan bool, 1)
			go func() {
				defer server.Close()
				var req request
				err := json.NewDecoder(server).Decode(&req)
				probed <- err == nil && req.Action == "identify" && req.Cwd == "" && req.NativeID == "" && len(req.Args) == 0
				if key != "legacy" {
					_ = json.NewEncoder(server).Encode(remote)
				}
			}()
			err := negotiate(c)
			wantOK := key == "same" || key == "new-revision"
			if !<-probed || (err == nil) != wantOK || !wantOK && !errors.Is(err, errDaemonMismatch) {
				t.Fatal("unexpected negotiation", err)
			}
		})
	}
}

func TestUnversionedRequestCannotStopDaemon(t *testing.T) {
	c, server := net.Pipe()
	defer c.Close()
	defer server.Close()
	accepted := make(chan bool, 1)
	go func() { accepted <- acceptClient(server, bufio.NewScanner(server)) }()
	if err := json.NewEncoder(c).Encode(request{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	if <-accepted {
		t.Fatal("legacy stop accepted")
	}
}

func TestDoctorNoDaemonOrSecrets(t *testing.T) {
	home := isolatedRoy(t)
	secret := "private-environment-marker"
	t.Setenv("ROY_CLAUDE_BIN", filepath.Join(home, secret))
	t.Setenv("ROY_API_TOKEN", secret)
	var out bytes.Buffer
	doctor(&out)
	if !strings.Contains(out.String(), "daemon: not running") || strings.Contains(out.String(), secret) || strings.Contains(out.String(), home) {
		t.Fatal("unexpected diagnostics")
	}
	if _, err := os.Stat(filepath.Join(home, ".roy-terminal", "native", "endpoint.json")); !os.IsNotExist(err) {
		t.Fatal("doctor spawned daemon")
	}
}
