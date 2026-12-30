package portfolio

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func fixtureFetcher(t *testing.T) (Fetch, *[]string) {
	t.Helper()
	responses := map[string]string{
		"/api/content/directory/portfolio":                                   `{"path":"portfolio","contents":["DTE Rates for Home Assistant.md","toolkit.md"]}`,
		"/api/content/directory/blog":                                        `{"path":"blog","contents":["Safe SSH.md"]}`,
		"/api/content/file?path=portfolio%2FDTE+Rates+for+Home+Assistant.md": `{"path":"portfolio/DTE Rates for Home Assistant.md","content":"A public integration.\u001b[31m red\u001b[0m\n"}`,
		"/api/content/portfolio/list":                                        `[{"filename":"DTE Rates for Home Assistant.md","title":"DTE integration","technologies":["Python","Home Assistant"],"company":"","year":"","excerpt":"Residential rates"},{"filename":"toolkit.md","title":"Tool Kit","technologies":["Go"],"company":"Example","year":"2026","excerpt":"A small toolkit"}]`,
		"/api/content/blog/list":                                             `[{"filename":"Safe SSH.md","title":"Safe SSH","published":"2026-12-01","tags":["Go","security"],"excerpt":"A read-only shell"}]`,
		"/api/content/resume":                                                `{"text":"Joshua Terk\nSenior Software Engineer","downloadUrl":"/api/content/resume/download"}`,
	}
	var calls []string
	return func(_ context.Context, path string) ([]byte, error) {
		calls = append(calls, path)
		response, ok := responses[path]
		if !ok {
			return nil, errors.New("unexpected path: " + path)
		}
		return []byte(response), nil
	}, &calls
}

func TestVirtualDirectoryAndFilenameWithSpaces(t *testing.T) {
	fetch, calls := fixtureFetcher(t)
	s := New(fetch)
	if got := s.Prompt(); got != "guest@javadevjt.tech:~$ " {
		t.Fatalf("Prompt() = %q", got)
	}

	if out, known := s.Run(context.Background(), "cd portfolio"); !known || !strings.Contains(out, "portfolio") {
		t.Fatalf("cd: (%q, %v)", out, known)
	}
	if got := s.Complete("./DTE"); len(got) != 1 || got[0] != "./DTE Rates for Home Assistant" {
		t.Fatalf("completion = %#v", got)
	}
	if got := s.Complete("cat DTE"); len(got) != 1 || got[0] != "cat DTE Rates for Home Assistant" {
		t.Fatalf("cat completion = %#v", got)
	}

	out, known := s.Run(context.Background(), "./DTE Rates for Home Assistant")
	if !known || !strings.Contains(out, "A public integration. red") || strings.Contains(out, "\x1b") {
		t.Fatalf("file output = (%q, %v)", out, known)
	}
	if len(*calls) != 2 || (*calls)[1] != "/api/content/file?path=portfolio%2FDTE+Rates+for+Home+Assistant.md" {
		t.Fatalf("API calls = %#v", *calls)
	}
}

func TestMetadataFilteringUsesListAPIs(t *testing.T) {
	fetch, calls := fixtureFetcher(t)
	s := New(fetch)
	out, known := s.Run(context.Background(), "portfolio --filter home assistant")
	if !known || !strings.Contains(out, "DTE integration") || strings.Contains(out, "Tool Kit") {
		t.Fatalf("portfolio filter output = (%q, %v)", out, known)
	}
	out, known = s.Run(context.Background(), "blog --search SECURITY")
	if !known || !strings.Contains(out, "Safe SSH") {
		t.Fatalf("blog search output = (%q, %v)", out, known)
	}
	if len(*calls) != 2 || (*calls)[0] != "/api/content/portfolio/list" || (*calls)[1] != "/api/content/blog/list" {
		t.Fatalf("API calls = %#v", *calls)
	}
}

func TestTraversalIsRejectedAndUnknownCommandFallsThrough(t *testing.T) {
	fetch, calls := fixtureFetcher(t)
	s := New(fetch)
	out, known := s.Run(context.Background(), "cd ../../../../etc")
	if !known || !strings.Contains(out, "No such directory") {
		t.Fatalf("traversal result = (%q, %v)", out, known)
	}
	if s.Prompt() != "guest@javadevjt.tech:~$ " || len(*calls) != 0 {
		t.Fatalf("traversal changed state or fetched data: prompt=%q calls=%#v", s.Prompt(), *calls)
	}
	if out, known = s.Run(context.Background(), "echo hello"); known || out != "" {
		t.Fatalf("outer command result = (%q, %v)", out, known)
	}
}

func TestResumeCachingAndDownloadLink(t *testing.T) {
	fetch, calls := fixtureFetcher(t)
	s := New(fetch)
	if out, known := s.Run(context.Background(), "resume --download"); !known || !strings.Contains(out, "https://javadevjt.tech/api/content/resume/download") {
		t.Fatalf("download result = (%q, %v)", out, known)
	}
	for i := 0; i < 2; i++ {
		if out, known := s.Run(context.Background(), "cv"); !known || !strings.Contains(out, "Senior Software Engineer") {
			t.Fatalf("cv result = (%q, %v)", out, known)
		}
	}
	if len(*calls) != 1 || (*calls)[0] != "/api/content/resume" {
		t.Fatalf("API calls = %#v", *calls)
	}
}

func TestTerminalSanitizationAndOutputBound(t *testing.T) {
	s := New(nil)
	out, known := s.Run(context.Background(), "cowsay hello\x1b[2J\x1b]0;spoof\a")
	if !known || strings.Contains(out, "\x1b") || strings.Contains(out, "spoof") || !strings.Contains(out, "hello") {
		t.Fatalf("sanitized output = (%q, %v)", out, known)
	}
	large := boundedOutput(strings.Repeat("界", maxOutputBytes))
	if len(large) > maxOutputBytes || !strings.HasSuffix(large, "[output truncated]") {
		t.Fatalf("output not bounded: len=%d", len(large))
	}
}
