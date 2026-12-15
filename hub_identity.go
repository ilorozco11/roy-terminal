package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
)

// A fresh managed Claude receives a random session id. This keeps sibling
// tabs in the same project distinct, even before the first agents snapshot.
// A Claude short id is an attach handle, not a conversation UUID.
func launchIdentity(provider string, args []string, sid string) (string, string, []string, error) {
	switch {
	case provider == "claude" && len(args) == 0:
		var u [16]byte
		if _, err := rand.Read(u[:]); err != nil {
			return "", "", nil, err
		}
		u[6], u[8] = u[6]&0x0f|0x40, u[8]&0x3f|0x80
		sid = fmt.Sprintf("%x-%x-%x-%x-%x", u[:4], u[4:6], u[6:8], u[8:10], u[10:])
		args = []string{"--session-id", sid}
	case len(args) == 2 && (provider == "claude" && args[0] == "--resume" || provider == "codex" && args[0] == "resume"):
		sid = args[1]
		if !validUUID.MatchString(sid) {
			return "", "", nil, errors.New("invalid session ID")
		}
		if provider == "codex" {
			// Pass the requested UUID to the CLI, never cache it as a
			// current conversation. /new can switch threads in the same PID.
			return "", "", args, nil
		}
	case provider == "claude" && len(args) == 2 && args[0] == "attach":
		if !validAlias.MatchString(args[1]) || sid != "" && !validUUID.MatchString(sid) {
			return "", "", nil, errors.New("invalid attach ID")
		}
		return strings.ToLower(sid), args[1], args, nil
	case provider == "claude" || provider == "codex" && len(args) != 0:
		return "", "", nil, errors.New("unexpected provider arguments")
	default:
		return "", "", args, nil
	}
	return strings.ToLower(sid), "", args, nil
}

// The Codex history index has no authoritative live pane-to-thread mapping.
// Until that exists we cannot rule out a second writer, even if the launch
// directories or requested UUIDs differ. Check under the same lock as launch.
func (m *mux) hasLiveCodex() bool {
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				if p.provider == "codex" && !p.closed.Load() {
					return true
				}
			}
		}
	}
	return false
}

func (m *mux) owner(provider, sid, short string) (*pane, bool) {
	if provider != "claude" || (sid == "" && short == "") {
		return nil, false
	}
	var owner *pane
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				if p.provider != provider || p.closed.Load() {
					continue
				}
				matchUUID := sid != "" && sid == p.nativeID
				matchShort := short != "" && short == p.shortID
				if !matchUUID && !matchShort {
					continue
				}
				if (matchShort && sid != "" && p.nativeID != "" && !matchUUID) || owner != nil {
					return nil, true
				}
				owner = p
			}
		}
	}
	return owner, false
}
