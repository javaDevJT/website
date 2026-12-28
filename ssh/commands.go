package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/javaDevJT/website/ssh/internal/portfolio"
	"github.com/javaDevJT/website/ssh/internal/runner"
)

const connectCommand = `ssh -o "ProxyCommand=cloudflared access ssh --hostname ssh.javadevjt.tech" guest@javadevjt.tech`

const banner = `     __    ______
    / /   /_  __/   Joshua Terk
 __/ /     / /      javadevjt.tech
/___/     /_/       Developer portfolio

Welcome, guest. This terminal explores my public work.
Try  about  ·  portfolio  ·  resume  ·  runner  ·  help`

const help = `EXPLORE
  about   contact   resume [--download]   neofetch
  portfolio [--filter <technology>]   blog [--search <term>]
  runner [--activity | --queue | --history | --records | --tour | --brief]
NAVIGATE
  ls   ll   cd <dir>   pwd   tree   cat <file>   ./<file>
  grep <text>   find <file>   whoami   uname   date   echo <text>
PERSONALIZE
  theme [classic | amber | blue | hacker | synthwave | light]
  history   clear   banner   ssh   man <command>   exit
PLAY
  cowsay <message>   matrix   coffee   car   diagnostics   vtec   gm

Tab completes commands. ↑/↓ recall history. PgUp/PgDn scroll.
This is a guest portfolio. All paths and programs are virtual.`

const runnerGuide = `runner                      Open the live CI console
  --activity   Explore hourly completions and replay activity
  --queue      Adjust the target time to start
  --history    Compare 30 days of UTC activity
  --records    Explore records from complete days
  --tour       Follow a job through the fleet
  --brief      Print a concise snapshot

Use Tab or Shift+Tab to switch views and q to leave.
Only aggregate metrics from the public site are available.
For a live view over SSH use -t. Without a PTY, output is a single snapshot.`

var accents = map[string]string{
	"classic": "#70efab", "amber": "#ffb340", "blue": "#7abaef",
	"hacker": "#29f327", "synthwave": "#ff81dc", "light": "#cbcadf",
}
var localNames = []string{"help", "man", "history", "theme", "clear", "banner", "ssh", "exit", "runner", "quit", "scanlines", "turbo", "echo"}

type console struct {
	ctx                   context.Context
	site                  *publicSite
	session               *portfolio.Session
	history               []string
	historyPos            int
	draft                 string
	input                 []rune
	cursor                int
	output                string
	width, height, offset int
	theme                 string
	live                  *runner.View
	once                  bool
}

func newConsole(ctx context.Context, site *publicSite, w, h int) *console {
	return &console{ctx: ctx, site: site, session: portfolio.New(site.fetch), width: w, height: h, theme: "classic", output: banner}
}

// Only the view code may generate terminal controls. Treat even published
// documents as plain text. This also removes C1, bidi and clipboard escapes.
func clean(value string) string {
	const limit = 64 << 10
	if len(value) > limit {
		value = value[:limit] + "\n… output truncated"
	}
	value = strings.ReplaceAll(value, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r == '\n' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, value)
}

func liveCommand(line string) bool {
	fields := strings.Fields(line)
	return len(fields) > 0 && strings.EqualFold(fields[0], "runner") && !slices.Contains(fields, "--brief")
}

func (c *console) execute(line string, interactive bool) (string, uint32) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", 0
	}
	cmd, args := strings.ToLower(fields[0]), strings.Join(fields[1:], " ")
	switch cmd {
	case "echo":
		return args, 0
	case "help", "?":
		return help, 0
	case "man":
		switch args {
		case "runner":
			return runnerGuide, 0
		case "ssh":
			return connectCommand + "\nRequires cloudflared and OpenSSH. See " + origin + " for setup.", 0
		case "":
			return "Usage: man <command>", 2
		default:
			for _, line := range strings.Split(help, "\n") {
				if slices.Contains(strings.Fields(line), args) {
					return strings.TrimSpace(line), 0
				}
			}
			return "No manual entry. Try help.", 1
		}
	case "runner":
		if args == "--help" {
			return runnerGuide, 0
		}
		view, err := runner.New(args)
		if err != nil {
			return runnerGuide, 2
		}
		if interactive && args != "--brief" {
			c.live = view
			return "", 0
		}
		return view.Render(c.site.snapshot.Load(), time.Now(), 96), 0
	case "history":
		var b strings.Builder
		for i, item := range c.history {
			fmt.Fprintf(&b, "%3d  %s\n", i+1, item)
		}
		return strings.TrimSuffix(b.String(), "\n"), 0
	case "theme":
		if args == "" {
			return "classic · amber · blue · hacker · synthwave · light\nCurrent theme: " + c.theme, 0
		}
		if _, ok := accents[args]; !ok {
			return "Unknown theme. Type theme to see the options.", 2
		}
		c.theme = args
		return "Theme: " + c.theme, 0
	case "clear", "exit", "quit", "logout":
		return "", 0
	case "banner":
		return banner, 0
	case "ssh":
		return connectCommand, 0
	case "turbo":
		return "SSH replies are always instant.", 0
	case "scanlines":
		return "CRT scan lines are available in the browser at " + origin + ".", 0
	}
	if text, known := c.session.Run(c.ctx, line); known {
		return text, 0
	}
	return "Unknown portfolio command. Type help to explore.", 127
}

func (c *console) complete() {
	line := string(c.input)
	candidates := c.session.Complete(line)
	if strings.HasPrefix(line, "runner ") {
		for _, flag := range []string{"--activity", "--queue", "--history", "--records", "--tour", "--brief"} {
			if strings.HasPrefix("runner "+flag, line) {
				candidates = append(candidates, "runner "+flag)
			}
		}
	}
	for _, name := range localNames {
		if strings.HasPrefix(name, line) {
			candidates = append(candidates, name)
		}
	}
	for name := range accents {
		if strings.HasPrefix("theme "+name, line) {
			candidates = append(candidates, "theme "+name)
		}
	}
	slices.Sort(candidates)
	candidates = slices.Compact(candidates)
	if len(candidates) == 1 && safeLine(candidates[0]) {
		c.setInput(candidates[0])
	} else if len(candidates) > 1 {
		c.output = clean(strings.Join(candidates, "  "))
		c.offset = 0
	}
}
