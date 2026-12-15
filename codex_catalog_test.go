package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const codexInit = `{"id":1,"result":{"userAgent":"roy_terminal/0.172.0-alpha.2 (test)"}}` + "\n"

func TestCodexCatalogOnlyWhitelistedMetadata(t *testing.T) {
	dir := isolatedRoy(t)
	valid := map[string]any{"source": "cli", "ephemeral": false, "id": testHubID, "cwd": dir,
		"updatedAt": 1700000000, "status": map[string]string{"type": "active"},
		"name": "SECRET", "preview": "SECRET", "path": "SECRET", "turns": []string{"SECRET"}}
	items := []any{valid, valid}
	for _, change := range []map[string]any{
		{"source": "vscode"}, {"ephemeral": true}, {"id": "invalid"}, {"updatedAt": -1}, {"cwd": dir + "SECRET"},
	} {
		cp := map[string]any{}
		for k, v := range valid {
			cp[k] = v
		}
		for k, v := range change {
			cp[k] = v
		}
		items = append(items, cp)
	}
	data, _ := json.Marshal(items)
	feed := codexInit + `{"method":"ignored","params":{"name":"SECRET"}}` + "\n" +
		fmt.Sprintf(`{"id":2,"result":{"data":%s,"nextCursor":"SECRET"}}`, data)
	var input strings.Builder
	rows, state := codexList(&input, strings.NewReader(feed), []string{dir})
	if len(rows) != 1 || state != "partial" || rows[0].status != "unknown" || rows[0].action != "observe" ||
		rows[0].reason != "updated "+time.Unix(1700000000, 0).Local().Format("2006-01-02 15:04") ||
		strings.Contains(fmt.Sprint(rows, state, input.String()), "SECRET") {
		t.Fatalf("unexpected projection: %v %s", rows, state)
	}
}

func TestCodexCatalogFailsClosed(t *testing.T) {
	for _, feed := range []string{
		"invalid", `{"id":1,"result":{}}`, `{"id":1,"error":{"message":"SECRET"}}`,
		strings.Replace(codexInit, "172", "171", 1),
		codexInit + `{"id":3,"result":{"data":[]}}`,
		codexInit + `{"id":2,"error":{"message":"SECRET"}}`,
		codexInit + `{"id":2,"result":{"data":null}}`,
		codexInit + `{"id":2,"result":{"data":[` + strings.Repeat("{},", codexPageSize) + `{}]}}`,
		codexInit + strings.Repeat(" ", 2<<20) + `{"id":2,"result":{"data":[]}}`,
	} {
		var input strings.Builder
		rows, state := codexList(&input, strings.NewReader(feed), []string{"demo"})
		if len(rows) != 0 || state != "unavailable" && state != "unsupported" {
			t.Fatal("accepted malformed or incompatible server data")
		}
		if !strings.HasPrefix(feed, codexInit) && strings.Contains(input.String(), "thread/list") {
			t.Fatal("sent thread/list to a server without known support for state-DB-only mode")
		}
	}
}

func TestCodexHubProviderIsolation(t *testing.T) {
	m, a, b := regressionMux(t)
	a.provider, a.nativeID = "claude", testHubID
	b.provider, b.nativeID = "codex", testHubID
	r := sessionLine{provider: "codex", action: "observe", status: "unknown", sid: testHubID, cwd: b.cwd}
	h := &picker{codex: codexCatalog{rows: []sessionLine{r}}, filter: "codex"}
	m.picker = h
	m.buildPicker()
	if len(h.rows) != 2 || h.rows[0].pane != b.id || h.rows[0].action != "focus" ||
		h.rows[0].sid != "" || strings.Contains(h.rows[0].match, testHubID) || h.rows[1].action != "observe" {
		t.Fatal("launch metadata shadowed a Codex history entry")
	}
	h.query = testHubID
	m.filterPicker()
	if len(h.rows) != 1 || h.rows[0].action != "observe" || h.rows[0].pane != "" {
		t.Fatal("UUID search matched a managed Codex pane")
	}
	h.query = ""
	h.rows = nil
	b.closed.Store(true)
	m.buildPicker()
	if len(h.rows) != 2 || h.rows[1].action != "observe" || h.rows[1].tool() != "codex" {
		t.Fatal("closed pane or Claude UUID collision hid the catalog entry")
	}
	m.input([]byte("j\rtrailing"))
	if m.picker != h || len(a.input)+len(b.input) != 0 || !strings.Contains(h.message, "history only") {
		t.Fatal("Enter on Codex catalog row must only display guidance")
	}
	if h.snap.validate(h.rows[1], r.cwd) == nil {
		t.Fatal("Codex reached Claude launch validation")
	}
	m.input([]byte("a"))
	if len(h.rows) != 3 {
		t.Fatal("a did not restore a unified catalog")
	}
}
