package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type project struct {
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}
type projectFile struct {
	Projects []project         `json:"projects"`
	Links    map[string]string `json:"links"`
}

var validAlias = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")
var validUUID = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func validPath(p string) bool {
	return filepath.IsAbs(p) && !strings.ContainsRune(p, 0) && (runtime.GOOS != "windows" || len(p) > 2 && p[1] == ':')
}
func loadProjects() (projectFile, error) {
	var d projectFile
	home, e := os.UserHomeDir()
	if e != nil {
		return d, e
	}
	raw, e := os.ReadFile(filepath.Join(home, ".roy-terminal", "projects.json"))
	if os.IsNotExist(e) {
		return projectFile{[]project{}, map[string]string{}}, nil
	}
	if e != nil {
		return d, e
	}
	invalid := errors.New("invalid projects.json; no data changed")
	if json.Unmarshal(raw, &d) != nil || d.Links == nil || d.Projects == nil {
		return d, invalid
	}
	seen := map[string]bool{}
	for _, p := range d.Projects {
		if !validAlias.MatchString(p.Name) || !validPath(p.Cwd) || seen[p.Name] {
			return d, invalid
		}
		seen[p.Name] = true
	}
	for k, v := range d.Links {
		if !validUUID.MatchString(k) || !validPath(v) {
			return d, invalid
		}
	}
	return d, nil
}
func (d projectFile) save() error {
	p, e := stateDir()
	if e != nil {
		return e
	}
	root := filepath.Dir(p)
	f, e := os.CreateTemp(root, "projects-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(d)
	if err := f.Close(); err != nil {
		return err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(root, "projects.json"))
}
func checkedPath(path string) (string, error) {
	if !validPath(path) {
		return "", errors.New("local directory required")
	}
	p, e := filepath.EvalSymlinks(path)
	if e != nil {
		return "", e
	}
	info, e := os.Stat(p)
	if e != nil || !info.IsDir() {
		return "", errors.New("project directory unavailable")
	}
	if p != path {
		return "", errors.New("project path changed; check it before launching")
	}
	return p, nil
}
func (d projectFile) lookup(alias string) (string, error) {
	for _, p := range d.Projects {
		if p.Name == alias {
			return checkedPath(p.Cwd)
		}
	}
	return "", errors.New("unknown project; run roy projects")
}
func (d projectFile) alias(path string) string {
	for _, p := range d.Projects {
		if p.Cwd == path {
			return p.Name
		}
	}
	return ""
}
func projectCommands(args []string) error {
	// Concurrent add/bind writers must not overwrite each other's changes.
	if args[0] == "add" || args[0] == "bind" {
		root, e := stateDir()
		if e != nil {
			return e
		}
		f, e := os.OpenFile(filepath.Join(root, "projects.lock"), os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return e
		}
		defer f.Close()
		if lockFile(f) != nil {
			return errors.New("another project update in progress")
		}
	}
	d, e := loadProjects()
	if e != nil {
		return e
	}
	switch args[0] {
	case "projects":
		for _, p := range d.Projects {
			fmt.Println(p.Name, safe(p.Cwd))
		}
		return nil
	case "add":
		if len(args) != 3 || !validAlias.MatchString(args[1]) || args[2] == "" {
			return errors.New("use roy add NAME DIR")
		}
		for _, p := range d.Projects {
			if p.Name == args[1] {
				return errors.New("alias taken")
			}
		}
		path, e := filepath.Abs(args[2])
		if e != nil || !validPath(path) {
			return errors.New("local directory required")
		}
		path, e = filepath.EvalSymlinks(path)
		if e != nil {
			return e
		}
		if _, e = checkedPath(path); e != nil {
			return e
		}
		d.Projects = append(d.Projects, project{args[1], path})
		return d.save()
	case "bind":
		if len(args) != 3 || !validUUID.MatchString(args[1]) {
			return errors.New("use roy bind UUID PROJECT")
		}
		cwd, e := d.lookup(args[2])
		if e != nil {
			return e
		}
		key := strings.ToLower(args[1])
		files, _ := historyIDs()
		if !files[key] {
			return errors.New("history entry not found")
		}
		d.Links[key] = cwd
		return d.save()
	case "codex-resume":
		if len(args) != 3 || !validUUID.MatchString(args[1]) {
			return errors.New("use roy codex-resume UUID PROJECT")
		}
		cwd, e := d.lookup(args[2])
		if e != nil {
			return e
		}
		return attachClient(request{Action: "tui", Provider: "codex", Args: []string{"resume", args[1]}, Cwd: cwd})
	}
	return claudeSessions(d, args)
}
