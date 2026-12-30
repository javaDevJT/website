package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func requestHealth(h http.Handler, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHealthReportsExactSourceAfterGuestCommand(t *testing.T) {
	address, key, _ := fixture(t)
	commit := strings.Repeat("1a", 20)
	server := healthServer(address, key, commit)
	if server.Addr != "127.0.0.1:8081" {
		t.Fatalf("health listener %q", server.Addr)
	}
	w := requestHealth(server.Handler, "GET", "/healthz?quarterback_probe=123456&version=wrong")
	if w.Code != 200 || w.Header().Get("X-Release-Version") != commit ||
		w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != commit+"\n" {
		t.Fatalf("unexpected response: %d %v %q", w.Code, w.Header(), w.Body)
	}
	_, wrongKey, _ := fixture(t)
	w = requestHealth(healthServer(address, wrongKey, commit).Handler, "GET", "/healthz")
	if w.Code != 503 || w.Header().Get("X-Release-Version") != "" || w.Body.Len() != 0 {
		t.Fatal("host key mismatch must fail without returning a revision")
	}
}

func TestHealthRejectsInvalidSourcesMethodsAndPaths(t *testing.T) {
	probe := func() bool { t.Fatal("unexpected guest probe"); return false }
	for _, bad := range []string{"", "main", strings.Repeat("g", 40), strings.Repeat("a", 39) + "\n"} {
		if w := requestHealth(healthHandler(bad, probe), "GET", "/healthz"); w.Code != 503 {
			t.Fatalf("invalid source returned %d", w.Code)
		}
	}
	h := healthHandler(strings.Repeat("a", 40), probe)
	for _, path := range []string{"/", "/healthz/", "/health%7a", "/metrics", "/debug/pprof/"} {
		if w := requestHealth(h, "GET", path); w.Code != 404 {
			t.Fatalf("unexpected path %s returned %d", path, w.Code)
		}
	}
	for _, method := range []string{"HEAD", "POST", "PUT", "DELETE", "CONNECT", "OPTIONS"} {
		if w := requestHealth(h, method, "/healthz"); w.Code != 405 || w.Header().Get("Allow") != "GET" {
			t.Fatalf("method %s returned %d", method, w.Code)
		}
	}
}

func TestHealthCoalescesRepeatedFailures(t *testing.T) {
	var calls atomic.Int32
	h := healthHandler(strings.Repeat("b", 40), func() bool {
		calls.Add(1)
		return false
	})
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			if w := requestHealth(h, "GET", "/healthz"); w.Code != 503 {
				t.Errorf("failed probe returned %d", w.Code)
			}
		})
	}
	group.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent checks opened %d guest sessions", got)
	}
}
