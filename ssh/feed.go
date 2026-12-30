package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/javaDevJT/website/ssh/internal/runner"
)

const origin = "https://javadevjt.tech"

type cachedPage struct {
	data  []byte
	until time.Time
}

// All visitors share one read-only connection to the same public feed used by the site.
type publicSite struct {
	http     *http.Client
	snapshot atomic.Pointer[runner.Snapshot]
	mu       sync.Mutex
	pages    map[string]cachedPage
	slots    chan struct{}
}

func newPublicSite() *publicSite {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 8 * time.Second
	transport.MaxConnsPerHost = 6
	transport.MaxResponseHeaderBytes = 32 << 10
	return &publicSite{
		http:  &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		pages: make(map[string]cachedPage), slots: make(chan struct{}, 4),
	}
}

func publicPath(path string) bool {
	switch path {
	case "/api/content/blog/list", "/api/content/portfolio/list", "/api/content/directory/blog", "/api/content/directory/portfolio", "/api/content/resume":
		return true
	}
	// Revalidate at the HTTP boundary, even for paths built by a virtual command.
	const prefix = "/api/content/file?path="
	if !strings.HasPrefix(path, prefix) || len(path) > 1024 || strings.ContainsAny(path, "&#") {
		return false
	}
	file, err := url.QueryUnescape(path[len(prefix):])
	dir, name, ok := strings.Cut(file, "/")
	return err == nil && ok && (dir == "blog" || dir == "portfolio") && len(name) > 3 && strings.HasSuffix(name, ".md") &&
		!strings.ContainsAny(name, "/\\%") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (s *publicSite) get(ctx context.Context, path, kind string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", kind)
	req.Header.Set("User-Agent", "JavaDevJT-Portfolio/1.0")
	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	media, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if res.StatusCode != http.StatusOK || !strings.EqualFold(strings.TrimSpace(media), kind) {
		res.Body.Close()
		return nil, errors.New("public site unavailable")
	}
	return res.Body, nil
}

func (s *publicSite) fetch(ctx context.Context, path string) ([]byte, error) {
	if !publicPath(path) {
		return nil, errors.New("unknown public content path")
	}
	s.mu.Lock()
	page := s.pages[path]
	s.mu.Unlock()
	if time.Now().Before(page.until) {
		return page.data, nil
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, errors.New("site is busy")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	body, err := s.get(ctx, path, "application/json")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	const maxPage = 256 << 10
	data, err := io.ReadAll(io.LimitReader(body, maxPage+1))
	if err != nil || len(data) > maxPage {
		return nil, errors.New("invalid content response")
	}
	s.mu.Lock()
	if len(s.pages) >= 64 {
		for k := range s.pages {
			delete(s.pages, k)
			break
		}
	}
	s.pages[path] = cachedPage{data, time.Now().Add(time.Minute)}
	s.mu.Unlock()
	return data, nil
}

func (s *publicSite) follow(ctx context.Context) {
	for ctx.Err() == nil {
		// The public service rotates connections every five minutes.
		readCtx, cancel := context.WithTimeout(ctx, 320*time.Second)
		body, err := s.get(readCtx, "/api/runner-stats/stream", "text/event-stream")
		if err == nil {
			s.readStream(body)
			body.Close()
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *publicSite) readStream(r io.Reader) {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 4096), 16<<10)
	event, data := "", ""
	for in.Scan() {
		line := in.Text()
		switch {
		case line == "":
			if event == "snapshot" {
				next, err := runner.Parse([]byte(data))
				previous := s.snapshot.Load()
				if err == nil && next != nil && !next.ReportedAt.After(time.Now().Add(time.Minute)) &&
					(previous == nil || next.ReportedAt.After(previous.ReportedAt)) {
					s.snapshot.Store(next)
				}
			}
			event, data = "", ""
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			if len(data)+len(line) > 16<<10 {
				return
			}
			data += strings.TrimSpace(line[5:]) + "\n"
		}
	}
}
