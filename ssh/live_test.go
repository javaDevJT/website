package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Optional read-only contract check. The SSH server and its test key stay local.
func TestPublicWebsite(t *testing.T) {
	if os.Getenv("CHECK_PUBLIC_WEBSITE") != "1" {
		t.Skip("requires the public website")
	}
	addr, key, site := fixture(t)
	site.snapshot.Store(nil)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	go site.follow(ctx)
	for site.snapshot.Load() == nil {
		select {
		case <-ctx.Done():
			t.Fatal("no valid snapshot from the public runner feed")
		case <-time.After(250 * time.Millisecond):
		}
	}
	for _, tc := range []struct{ cmd, match string }{
		{"runner --brief", "COMPLETED"}, {"blog", "BLOG POSTS"}, {"portfolio", "PORTFOLIO PROJECTS"}, {"resume", "terk"},
	} {
		session, err := dial(t, addr, key).NewSession()
		if err != nil {
			t.Fatal(err)
		}
		out, err := session.Output(tc.cmd)
		if err != nil || !strings.Contains(strings.ToLower(string(out)), strings.ToLower(tc.match)) {
			t.Errorf("%s: failed public contract, %d output bytes (%v)", tc.cmd, len(out), err)
		}
	}
}
