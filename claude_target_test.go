package main

import (
	"path/filepath"
	"testing"
)

func TestRejectAmbiguousClaudeFocus(t *testing.T) {
	cwd := isolatedRoy(t)
	pid, sibling := 10, 11
	primary := agentMeta{Kind: "interactive", Cwd: cwd, Pid: &pid, Status: "idle", SessionID: testHubID}
	target := hubRow{sessionLine: sessionLine{provider: "claude", action: "focus", sid: testHubID, pid: pid, cwd: cwd}}
	for _, tc := range []struct {
		name          string
		row           agentMeta
		online, allow bool
	}{
		{"fresh", primary, true, true},
		{"offline", primary, false, false},
		{"moved project", agentMeta{Kind: "interactive", Cwd: filepath.Join(cwd, "other"), Pid: &pid, SessionID: testHubID}, true, false},
		{"other pid", agentMeta{Kind: "interactive", Cwd: cwd, Pid: &sibling, SessionID: testHubID}, true, false},
		{"unknown uuid", agentMeta{Kind: "interactive", Cwd: cwd, Pid: &pid}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, ok := makeSessions([]agentMeta{tc.row}, tc.online, nil, projectFile{})
			snap := hubSnapshot{sessions: rows, available: ok, loaded: true}
			if (snap.validate(target, cwd) == nil) != tc.allow {
				t.Fatal("identity discrepancy")
			}
		})
	}
	for _, other := range []agentMeta{
		{Kind: "interactive", Cwd: cwd, Pid: &pid, SessionID: "2" + testHubID[1:]},
		{Kind: "interactive", Cwd: cwd, Pid: &sibling, SessionID: testHubID},
	} {
		rows, ok := makeSessions([]agentMeta{primary, other}, true, nil, projectFile{})
		snap := hubSnapshot{sessions: rows, available: ok, loaded: true}
		if snap.validate(target, cwd) == nil {
			t.Fatal("overlapping provider records accepted")
		}
	}
}

func TestClaudeBackgroundHandlesAreBoundToJobPID(t *testing.T) {
	m, p, b := regressionMux(t)
	p.provider, p.shortID, p.nativeID, p.backgroundPID = "claude", "agent-123", testHubID, 123
	live := sessionLine{provider: "background", cwd: p.cwd, action: "attach", id: p.shortID, sid: p.nativeID, pid: 124}
	snap := hubSnapshot{available: true, sessions: []sessionLine{live}}
	if err := m.openClaudeTarget(snap, hubRow{sessionLine: live}); err == nil || m.current().focus != b {
		t.Fatal("recycled background job focused stale pane")
	}
	live.pid = 123
	snap.sessions[0] = live
	if err := m.openClaudeTarget(snap, hubRow{sessionLine: live}); err != nil || m.current().focus != p {
		t.Fatal("stable background job not focused", err)
	}
}
