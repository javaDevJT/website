package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestGuestInputAndSessionIsolation(t *testing.T) {
	site := newPublicSite()
	c := newConsole(t.Context(), site, 80, 24)
	key := func(code rune) { c.Update(tea.KeyPressMsg{Code: code}) }
	c.Update(tea.PasteMsg{Content: "theme amber\nexit"})
	c.Update(tea.PasteMsg{Content: strings.Repeat("x", maxLine+1)})
	if len(c.input) != 0 {
		t.Fatal("pasted a multi-line or oversized command")
	}
	c.setInput("theme ambe")
	key(tea.KeyTab)
	key(tea.KeyEnter)
	if c.theme != "amber" {
		t.Fatal("theme completion failed")
	}
	c.setInput("draft")
	key(tea.KeyUp)
	if string(c.input) != "theme amber" {
		t.Fatalf("unexpected history %q", string(c.input))
	}
	key(tea.KeyDown)
	if string(c.input) != "draft" {
		t.Fatal("lost draft")
	}
	c.setInput("runner --que")
	key(tea.KeyTab)
	if string(c.input) != "runner --queue" {
		t.Fatal("runner completion failed")
	}
	key(tea.KeyEnter)
	if c.live == nil || !strings.Contains(c.View().Content, "Queue") {
		t.Fatal("did not enter queue view")
	}
	key(tea.KeyEscape)
	if c.live != nil {
		t.Fatal("did not leave runner")
	}
	other := newConsole(t.Context(), site, 80, 24)
	if other.theme != "classic" || len(other.history) != 0 {
		t.Fatal("visitor session state leaked")
	}
}

func TestBoundedTerminalDimensions(t *testing.T) {
	for _, s := range []size{{}, {Columns: 1 << 31, Rows: 1 << 31}, {Columns: 40, Rows: 12}} {
		w, h := s.dimensions()
		if w < 24 || w > 200 || h < 6 || h > 80 {
			t.Fatalf("unexpected size %dx%d", w, h)
		}
		c := newConsole(t.Context(), newPublicSite(), w, h)
		c.setInput(strings.Repeat("界", 100))
		c.output = help
		c.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		lines := strings.Split(c.View().Content, "\n")
		if len(lines) > h {
			t.Fatalf("%d lines for %d rows", len(lines), h)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > w {
				t.Fatalf("overflow %d columns: %q", w, line)
			}
		}
	}
}
