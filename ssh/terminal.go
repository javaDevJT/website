package main

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/ssh"
)

type activityReader struct {
	io.Reader
	timer  *time.Timer
	cancel context.CancelFunc
}

func (r activityReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if n > 0 {
		r.timer.Reset(idleTimeout)
	}
	if err != nil {
		r.cancel()
	}
	return n, err
}

func (c *console) interactive(ch ssh.Channel, resize <-chan size, initial string) uint32 {
	if initial != "" {
		output, status := c.execute(initial, true)
		if c.live == nil {
			io.WriteString(ch, strings.ReplaceAll(clean(output), "\n", "\r\n")+"\r\n")
			return status
		}
		c.once = true
	}
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	c.ctx = ctx
	timer := time.AfterFunc(idleTimeout, cancel)
	defer timer.Stop()
	// Bound the cumulative input, including unterminated escape/paste sequences.
	input := activityReader{io.LimitReader(ch, 64<<10), timer, cancel}
	p := tea.NewProgram(c, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(ch),
		tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignalHandler(), tea.WithoutSignals(),
		tea.WithColorProfile(colorprofile.ANSI256), tea.WithFPS(20), tea.WithWindowSize(c.width, c.height))
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case sz := <-resize:
				w, h := sz.dimensions()
				p.Send(tea.WindowSizeMsg{Width: w, Height: h})
			}
		}
	}()
	if _, err := p.Run(); err != nil {
		return 1
	}
	return 0
}

type frame time.Time

func nextFrame() tea.Cmd {
	return tea.Tick(time.Second/2, func(t time.Time) tea.Msg { return frame(t) })
}

func (c *console) Init() tea.Cmd { return nextFrame() }

func (c *console) setInput(line string) {
	c.input = []rune(line)
	c.cursor = len(c.input)
}

func (c *console) insert(text string) {
	if text == "" || !safeLine(text) || len(text)+len(string(c.input)) > maxLine {
		return
	}
	runes := []rune(text)
	c.input = slices.Insert(c.input, c.cursor, runes...)
	c.cursor += len(runes)
}

func (c *console) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = max(24, min(m.Width, 200)), max(6, min(m.Height, 80))
		c.offset = 0
	case frame:
		if c.live != nil {
			c.live.Tick()
		}
		return c, nextFrame()
	case tea.PasteMsg:
		if c.live == nil {
			c.insert(m.Content)
		}
	case tea.KeyPressMsg:
		key := m.String()
		switch key {
		case "ctrl+d":
			return c, tea.Quit
		case "pgup", "ctrl+b":
			c.offset = max(0, c.offset-c.height+4)
			return c, nil
		case "pgdown", "ctrl+f":
			c.offset = min(c.offset+c.height-4, c.maxOffset())
			return c, nil
		}
		if c.live != nil {
			c.offset = 0
			switch key {
			case "esc", "q", "ctrl+c":
				if c.once {
					return c, tea.Quit
				}
				c.live = nil
				c.output = "Runner console closed. Type runner to reconnect."
			default:
				c.live.Key(key)
			}
			return c, nil
		}
		switch key {
		case "enter":
			line := strings.TrimSpace(string(c.input))
			if line == "" {
				return c, nil
			}
			if line == "exit" || line == "quit" || line == "logout" {
				return c, tea.Quit
			}
			if len(c.history) >= 64 {
				c.history = c.history[1:]
			}
			c.history = append(c.history, line)
			response, _ := c.execute(line, true)
			c.output = clean(response)
			c.offset, c.historyPos, c.draft = 0, len(c.history), ""
			c.setInput("")
		case "tab":
			c.complete()
		case "up", "down":
			if c.historyPos == len(c.history) {
				c.draft = string(c.input)
			}
			if key == "up" {
				c.historyPos = max(c.historyPos-1, 0)
			} else {
				c.historyPos = min(c.historyPos+1, len(c.history))
			}
			if c.historyPos == len(c.history) {
				c.setInput(c.draft)
			} else {
				c.setInput(c.history[c.historyPos])
			}
		case "ctrl+c", "ctrl+u", "esc":
			c.setInput("")
			c.historyPos = len(c.history)
		case "ctrl+l":
			c.output = ""
			c.offset = 0
		case "home", "ctrl+a":
			c.cursor = 0
		case "end", "ctrl+e":
			c.cursor = len(c.input)
		case "left":
			c.cursor = max(0, c.cursor-1)
		case "right":
			c.cursor = min(len(c.input), c.cursor+1)
		case "backspace", "ctrl+h":
			if c.cursor > 0 {
				c.cursor--
				c.input = slices.Delete(c.input, c.cursor, c.cursor+1)
			}
		case "delete":
			if c.cursor < len(c.input) {
				c.input = slices.Delete(c.input, c.cursor, c.cursor+1)
			}
		case "space":
			c.insert(" ")
		default:
			c.insert(m.Text)
		}
	}
	return c, nil
}

func (c *console) lines() []string {
	text := c.output
	if c.live != nil {
		text = clean(c.live.Render(c.site.snapshot.Load(), time.Now(), c.width))
	}
	return strings.Split(ansi.Hardwrap(text, c.width, true), "\n")
}
func (c *console) maxOffset() int { return max(0, len(c.lines())-(c.height-3)) }

func (c *console) View() tea.View {
	style := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(accents[c.theme]))
	lines := c.lines()
	available := c.height - 3
	start := min(c.offset, max(0, len(lines)-available))
	end := min(start+available, len(lines))
	heading := "◆  javadevjt.tech   /   guest"
	hint := "help · Tab complete · ↑↓ history · Ctrl+D exit"
	footer := ""
	if c.live != nil {
		heading = "◆  javadevjt.tech   /   runner"
		hint = "Tab switch · ←→ explore · q back"
		footer = "Read-only fleet aggregates"
	} else {
		prompt := ansi.Truncate(clean(c.session.Prompt()), c.width/2, "…") + " "
		before, after := string(c.input[:c.cursor]), string(c.input[c.cursor:])
		room := c.width - ansi.StringWidth(prompt) - 2
		if extra := ansi.StringWidth(before) - room; extra > 0 {
			before = ansi.TruncateLeft(before, extra, "")
		}
		footer = prompt + before + "▌" + after
	}
	if len(lines) > available {
		hint = "PgUp/PgDn scroll · " + hint
	}
	content := style.Render(ansi.Truncate(heading, c.width, "")) + "\n" +
		strings.Join(lines[start:end], "\n") + strings.Repeat("\n", available-(end-start)+1) +
		ansi.Truncate(hint, c.width, "…") + "\n" + style.Render(ansi.Truncate(footer, c.width, ""))
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}
