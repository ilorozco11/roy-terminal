package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testAPIHost = "127.0.0.1:47832"
const testAPIBearer = "Bearer 0123456789abcdef0123456789abcdef"

func TestAPIAddress(t *testing.T) {
	if h, err := apiAddress(nil); err != nil || h != testAPIHost {
		t.Fatal(h, err)
	}
	if h, err := apiAddress([]string{"65535"}); err != nil || h != "127.0.0.1:65535" {
		t.Fatal(h, err)
	}
	for _, args := range [][]string{{"1023"}, {"65536"}, {"0"}, {"+8000"}, {"-1024"}, {"8080", "9000"}, {"10.0.0.1:47832"}} {
		if _, err := apiAddress(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}

func apiRequest(h http.Handler, method, path, token string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = testAPIHost
	if token != "" {
		r.Header.Set("Authorization", token)
	}
	for k, v := range headers {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Add(k, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAPIGuardsAndAssets(t *testing.T) {
	h := apiHandler(testAPIHost, strings.TrimPrefix(testAPIBearer, "Bearer "), func() ([]SessionRow, error) {
		t.Fatal("unexpected IPC")
		return nil, nil
	})
	const endpoint = "/api/v1/sessions"
	for _, tt := range []struct {
		method, path, auth string
		headers            map[string]string
		want               int
	}{
		{"GET", "/", "", nil, 200},
		{"GET", "/board.js", "", nil, 200},
		{"GET", "/board.css", "", nil, 200},
		{"GET", "/health", "", nil, 401},
		{"GET", "/health", testAPIBearer, map[string]string{"Origin": "http://" + testAPIHost}, 200},
		{"GET", endpoint, "", nil, 401},
		{"GET", endpoint, testAPIBearer + "x", nil, 401},
		{"GET", endpoint, testAPIBearer, map[string]string{"Authorization": testAPIBearer}, 401},
		{"GET", endpoint, testAPIBearer, map[string]string{"Host": "elsewhere.test"}, 403},
		{"GET", endpoint, testAPIBearer, map[string]string{"Origin": "null"}, 403},
		{"GET", endpoint, testAPIBearer, map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"GET", "/api/v1/sessions?token=oops", testAPIBearer, nil, 404},
		{"GET", "/api/v1/exec", testAPIBearer, nil, 404},
		{"POST", endpoint, testAPIBearer, nil, 405},
		{"OPTIONS", endpoint, testAPIBearer, nil, 405},
	} {
		w := apiRequest(h, tt.method, tt.path, tt.auth, tt.headers)
		if w.Code != tt.want || w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("Access-Control-Allow-Origin") != "" || strings.Contains(w.Body.String(), testAPIBearer[7:]) {
			t.Errorf("%s %s: got %d; want %d", tt.method, tt.path, w.Code, tt.want)
		}
	}
}

func TestAPIMetadata(t *testing.T) {
	valid := SessionRow{ID: "P19", Provider: "claude", Status: "output", Workspace: "W1", Tab: "T2", Active: true}
	calls := 0
	h := apiHandler(testAPIHost, testAPIBearer[7:], func() ([]SessionRow, error) { calls++; return []SessionRow{valid}, nil })
	for range 2 {
		w := apiRequest(h, "GET", "/api/v1/sessions", testAPIBearer, nil)
		var data struct {
			Total    int
			Sessions []SessionRow
			Source   string
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Total != 1 || data.Source != "roy" || len(data.Sessions) != 1 || data.Sessions[0] != valid {
			t.Fatal(w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal("duplicate refresh", calls)
	}
	for _, mutate := range []func(*SessionRow){
		func(p *SessionRow) { p.ID = "private" }, func(p *SessionRow) { p.Workspace = "T2" },
		func(p *SessionRow) { p.Tab = "private" }, func(p *SessionRow) { p.Provider = "private" }, func(p *SessionRow) { p.Status = "private" },
	} {
		p := valid
		mutate(&p)
		if p.public() {
			t.Fatalf("not redacted: %#v", p)
		}
	}
	for _, snap := range []func() ([]SessionRow, error){
		func() ([]SessionRow, error) { return nil, errors.New("private") },
		func() ([]SessionRow, error) { return []SessionRow{{Provider: "private"}}, nil },
	} {
		h = apiHandler(testAPIHost, testAPIBearer[7:], snap)
		w := apiRequest(h, "GET", "/api/v1/sessions", testAPIBearer, nil)
		if w.Code != 503 || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Body.String())
		}
	}
	h = apiHandler(testAPIHost, testAPIBearer[7:], func() ([]SessionRow, error) { return nil, nil })
	w := apiRequest(h, "GET", "/api/v1/sessions", testAPIBearer, nil)
	if !strings.Contains(w.Body.String(), `"sessions":[]`) {
		t.Fatal(w.Body.String())
	}
}
