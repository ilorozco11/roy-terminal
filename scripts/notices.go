//go:build ignore

// Run at the repository root: go run scripts/notices.go [-check].
// Enumerate the union of both release dependency graphs, not test modules.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func main() {
	check := flag.Bool("check", false, "verify the committed text")
	flag.Parse()
	licenses := map[string]string{"Go runtime and standard library": runtime.GOROOT()}
	for _, target := range []string{"linux", "windows"} {
		cmd := exec.Command("go", "list", "-buildvcs=false", "-mod=readonly", "-deps", "-f", `{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}`, ".")
		cmd.Env = append(os.Environ(), "GOOS="+target, "GOARCH=amd64", "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		raw, err := cmd.Output()
		if err != nil {
			panic(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			name, path, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if !ok || path == "" {
				panic("module directory not found: " + line)
			}
			licenses[name] = path
		}
	}
	var names []string
	for name := range licenses {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	buf.WriteString("Roy Terminal: third-party notices for Windows and Linux amd64 builds.\n")
	for _, name := range names {
		found := false
		for _, file := range []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "NOTICE", "NOTICE.txt", "PATENTS"} {
			data, e := os.ReadFile(filepath.Join(licenses[name], file))
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				panic(e)
			}
			if strings.HasPrefix(file, "LICENSE") {
				found = true
			}
			fmt.Fprintf(&buf, "\n===== %s / %s =====\n\n%s\n", name, file, strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")))
		}
		if !found {
			panic("missing license for " + name)
		}
	}
	const dest = "THIRD_PARTY_NOTICES.txt"
	if *check {
		original, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(bytes.ReplaceAll(original, []byte("\r\n"), []byte("\n")), buf.Bytes()) {
			fmt.Fprintln(os.Stderr, "Notices are out of date. Run go run scripts/notices.go")
			os.Exit(1)
		}
	} else if err := os.WriteFile(dest, buf.Bytes(), 0644); err != nil {
		panic(err)
	}
	fmt.Printf("%s: %d dependency modules + Go\n", dest, len(names)-1)
}
