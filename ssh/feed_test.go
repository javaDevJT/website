package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPublicPaths(t *testing.T) {
	for _, good := range []string{"directory/blog", "directory/portfolio", "blog/list", "portfolio/list", "resume", "file?path=blog%2Fsome+article.md", "file?path=portfolio/work.md"} {
		if !publicPath("/api/content/" + good) {
			t.Errorf("rejects %s", good)
		}
	}
	for _, bad := range []string{"https://example.org", "//example.org", "/actuator/health", "/api/runner-stats/stream",
		"/api/content/blog/search", "/api/content/file?path=blog/foo.md&admin=1", "/api/content/file?path=blog%2F..%2Fsecret.md",
		"/api/content/file?path=blog%252Ftest.md", "/api/content/file?path=other/name.md", "/api/content/file?path=portfolio/file%0A.md"} {
		if publicPath(bad) {
			t.Errorf("allows %q", bad)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGetNoRedirectsAndCache(t *testing.T) {
	site := newPublicSite()
	calls := 0
	site.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "javadevjt.tech" || r.Method != http.MethodGet || r.Body != nil || r.Header.Get("Authorization") != "" {
			t.Fatalf("invalid request %v", r)
		}
		res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}
		res.Header.Set("Content-Type", "application/json;charset=UTF-8")
		if strings.HasSuffix(r.URL.Path, "/resume") {
			res.StatusCode = 302
			res.Header.Set("Location", "https://example.org")
		}
		return res, nil
	})
	for range 2 {
		b, err := site.fetch(t.Context(), "/api/content/portfolio/list")
		if err != nil || string(b) != "{}" {
			t.Fatalf("%s %v", b, err)
		}
	}
	if _, err := site.fetch(t.Context(), "/api/content/resume"); err == nil {
		t.Fatal("redirect accepted")
	}
	if calls != 2 {
		t.Fatalf("got %d HTTP requests", calls)
	}
}

func TestStreamIgnoresUntrustedEvents(t *testing.T) {
	site := newPublicSite()
	now := time.Now().UTC().Truncate(time.Second)
	data := ": ping\n\nevent:waiting\ndata:{}\n\n" + event(now, 10) +
		strings.Replace(event(now.Add(time.Second), 15), "snapshot", "other", 1) +
		strings.Replace(event(now.Add(time.Second), 20), "{", `{"repository":"ignored",`, 1) +
		event(now.Add(-time.Second), 7) + event(now.Add(time.Hour), 30)
	site.readStream(strings.NewReader(data))
	if got := site.snapshot.Load(); got == nil || got.JobsCompleted != 10 {
		t.Fatalf("wrong snapshot %+v", got)
	}
	site.readStream(strings.NewReader("data:" + strings.Repeat("x", 1<<16) + "\n\n" + event(now.Add(time.Second), 10)))
	site.readStream(strings.NewReader(event(now.Add(time.Second), 12)))
	if got := site.snapshot.Load(); got.JobsCompleted != 12 {
		t.Fatalf("stream stuck: %+v", got)
	}
}

func TestTextBoundary(t *testing.T) {
	text := "guest\u001b]52;\a\u009b\u202e\r"
	if safeLine(text) || clean(text) != "guest]52;" {
		t.Fatal("untrusted terminal control reached display")
	}
	if safeLine(strings.Repeat("x", maxLine+1)) || safeLine("ls\nexit") {
		t.Fatal("oversized or multiline command accepted")
	}
	if !safeLine("cowsay Café 🧋") {
		t.Fatal("printable input rejected")
	}
}
