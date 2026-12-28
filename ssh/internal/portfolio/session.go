// Package portfolio implements a read-only virtual shell for the SSH app.
// It never accesses the host filesystem or executes operating-system commands.
package portfolio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Fetch retrieves one relative API path. Session supplies allowlisted content
// API paths; callers own the HTTP transport.
type Fetch func(ctx context.Context, path string) ([]byte, error)

const (
	homePath          = "/home/visitor"
	maxCommandBytes   = 4 << 10
	maxResponseBytes  = 1 << 20
	maxOutputBytes    = 64 << 10
	maxDirectoryFiles = 1000
	maxMetadataItems  = 1000
)

type Session struct {
	mu          sync.Mutex
	fetch       Fetch
	currentPath string
	directories map[string][]string
	portfolio   []portfolioItem
	portfolioOK bool
	blogs       []blogItem
	blogsOK     bool
	resume      string
	resumeOK    bool
	secrets     map[string]bool
}

type portfolioItem struct {
	Filename     string   `json:"filename"`
	Title        string   `json:"title"`
	Technologies []string `json:"technologies"`
	Company      string   `json:"company"`
	Year         string   `json:"year"`
	Excerpt      string   `json:"excerpt"`
}

type blogItem struct {
	Filename  string   `json:"filename"`
	Title     string   `json:"title"`
	Published string   `json:"published"`
	Tags      []string `json:"tags"`
	Excerpt   string   `json:"excerpt"`
}

// New creates a session at the virtual visitor home directory.
func New(fetch Fetch) *Session {
	return &Session{fetch: fetch, currentPath: homePath, directories: map[string][]string{}, secrets: map[string]bool{}}
}

// Prompt returns the prompt for the current virtual directory.
func (s *Session) Prompt() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return "guest@javadevjt.tech:" + displayPath(s.currentPath) + "$ "
}

// Complete returns full-line completions from cache; it never fetches data.
func (s *Session) Complete(line string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	line = sanitize(line)
	if len(line) > maxCommandBytes {
		return nil
	}
	commands := []string{"about", "blog", "car", "cat", "cd", "coffee", "contact", "cowsay", "cv", "date", "diagnostics", "find", "gm", "grep", "hack", "konami", "ll", "ls", "matrix", "neofetch", "portfolio", "pwd", "resume", "secrets", "sudo", "tree", "uname", "vtec", "whoami"}
	if strings.HasPrefix(line, "./") {
		return s.completeEntries("./", strings.TrimPrefix(line, "./"), s.currentEntries())
	}
	head, rest, hasArgs := splitHead(line)
	if !hasArgs {
		var out []string
		for _, command := range commands {
			if strings.HasPrefix(command, head) {
				out = append(out, command)
			}
		}
		return out
	}
	if head == "cd" || head == "cat" {
		return s.completeEntries(head+" ", strings.TrimLeft(rest, " \t"), s.currentEntries())
	}
	return nil
}

func (s *Session) completeEntries(prefix, partial string, entries []string) []string {
	partial = strings.Trim(unquote(partial), " \t\"")
	var out []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry, ".md")
		if strings.HasPrefix(strings.ToLower(name), strings.ToLower(partial)) {
			out = append(out, prefix+name)
		}
	}
	return out
}

// Run executes a virtual command. known is false for commands handled by the
// outer SSH shell or for commands this package does not implement.
func (s *Session) Run(ctx context.Context, line string) (text string, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line = strings.TrimSpace(sanitize(line))
	if line == "" {
		return "", false
	}
	if len(line) > maxCommandBytes {
		return "Input too long.", true
	}
	if strings.HasPrefix(line, "./") {
		return s.runFile(ctx, unquote(strings.TrimSpace(strings.TrimPrefix(line, "./"))))
	}
	command, args, hasArgs := splitHead(line)
	command = strings.ToLower(command)
	args = strings.TrimSpace(args)
	var out string
	switch command {
	case "pwd":
		out = s.currentPath
	case "cd":
		out = s.changeDirectory(ctx, unquote(args))
	case "ls":
		out = s.listDirectory(ctx, false)
	case "ll":
		out = s.listDirectory(ctx, true)
	case "tree":
		out = s.tree(ctx)
	case "cat":
		if !hasArgs {
			out = "Usage: cat <file>"
		} else {
			out = s.cat(ctx, unquote(args))
		}
	case "find":
		if !hasArgs {
			out = "Usage: find <filename>"
		} else {
			out = s.find(ctx, unquote(args))
		}
	case "grep":
		if !hasArgs {
			out = "Usage: grep <search term>"
		} else {
			out = s.grep(ctx, unquote(args))
		}
	case "portfolio":
		out = s.runPortfolio(ctx, args)
	case "blog":
		out = s.runBlog(ctx, args)
	case "resume", "cv":
		out = s.runResume(ctx, args)
	case "about":
		out = aboutText
	case "contact":
		out = contactText
	case "whoami":
		out = "guest@javadevjt.tech"
	case "uname":
		out = "WebTerminal 1.0.0 (Joshua Terk Portfolio)\nPlatform: virtual SSH session\nSystem: read-only portfolio shell"
	case "date":
		out = time.Now().Format(time.UnixDate)
	case "neofetch":
		out = neofetchText
	case "cowsay":
		if !hasArgs {
			out = "Usage: cowsay <message>"
		} else {
			out = cowsay(unquote(args))
		}
	case "car":
		s.unlock("automotive_enthusiast")
		out = carText
	case "diagnostics":
		s.unlock("mechanic")
		out = diagnosticsText
	case "vtec":
		s.unlock("vtec_kicked_in")
		out = "VTEC just kicked in, yo! 🏁"
	case "gm":
		s.unlock("gm_employee")
		out = gmText
	case "konami":
		s.unlock("konami_code")
		out = "↑ ↑ ↓ ↓ ← → ← → B A\nTurbo mode enabled. Nice sequence!"
	case "hack":
		s.unlock("hacker")
		out = "[ ACCESS GRANTED ]\nJust kidding. This is a portfolio terminal."
	case "coffee":
		s.unlock("coffee_break")
		out = " ( (\n  ) )\n┌─────┐\n│ ☕  │  Coffee break!\n└─────┘"
	case "matrix":
		out = "Wake up, Neo...\nThere is no shell here. Type 'clear' to leave the matrix."
	case "sudo":
		s.unlock("tried_sudo")
		out = "Nice try! 😄 This is a portfolio site, not a real terminal."
	case "secrets":
		out = s.listSecrets()
	default:
		return "", false
	}
	return boundedOutput(out), true
}

const aboutText = "About Joshua Terk:\n\nI am a passionate backend engineer with expertise in building scalable, high-performance systems.\nI am a Senior Software Engineer at General Motors and lead an SRE team responsible for in-vehicle cryptographic applications\nvital to the day-to-day operation of our manufacturing plants and vehicles.\n\nKey Expertise:\n• Microservices Architecture & Design Patterns\n• Performance Tuning & Optimization\n• API Design & RESTful Services\n• DevOps & Site Reliability Engineering\n• System Security & Authentication\n• Distributed Systems & Scalability\n• Spring Boot & Java Ecosystem\n\nWith a strong foundation in computer science and years of backend development,\nI specialize in turning complex business requirements into efficient, maintainable code\nthat powers modern applications."

const contactText = "Contact Information:\n\nEmail: joshterk@javadevjt.tech\nLinkedIn: https://www.linkedin.com/in/joshuaterk/\n\nLet's build something amazing."

const neofetchText = "guest@javadevjt.tech\n────────────────────────────────\nOS: Virtual portfolio terminal\nHost: javadevjt.tech\nKernel: virtual (read-only)\nShell: portfolio SSH\nArchitecture: virtual\nTerminal: SSH\nNetwork access: disabled\nFilesystem: virtual content only\nUser: guest\n████ ████ ████ ████"

const gmText = "╔════════════════════════════════════════════════════════════╗\n║                   GENERAL MOTORS                           ║\n║              Excellence Through Innovation                 ║\n╠════════════════════════════════════════════════════════════╣\n║  Current Role: Senior Software Engineer                    ║\n║  Function: SRE Team Lead                                    ║\n║  Division: In-Vehicle Product Cybersecurity                ║\n║  Focus: cryptographic systems and distributed services      ║\n╚════════════════════════════════════════════════════════════╝"

const carText = "My Dream Car: Tesla Cybertruck\n\n        ┌─────────────────────────────────────┐\n        │ Powertrain:    3 Electric Motors    │\n        │ Power:     845 HP (combined)        │\n        │ 0-60 mph:  2.6 seconds              │\n        │ Drivetrain: AWD                     │\n        └─────────────────────────────────────┘"

const diagnosticsText = "SYSTEM DIAGNOSTICS - OBD-II SCAN\n\n[✓] Engine Control Module        OK\n[✓] Transmission Control         OK\n[✓] ABS System                   OK\n[✓] Airbag System                OK\n[✓] Emission Control             OK\n\nAll systems operational. You're good to go! 🏁"

func (s *Session) unlock(name string) { s.secrets[name] = true }

func (s *Session) listSecrets() string {
	if len(s.secrets) == 0 {
		return "No easter eggs discovered yet. Try car, coffee, diagnostics, gm, hack, konami, sudo, or vtec."
	}
	keys := make([]string, 0, len(s.secrets))
	for key := range s.secrets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return "Discovered easter eggs:\n• " + strings.Join(keys, "\n• ")
}

func cowsay(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return "Usage: cowsay <message>"
	}
	runes := []rune(message)
	if len(runes) > 200 {
		message = string(runes[:200]) + "…"
		runes = []rune(message)
	}
	border := strings.Repeat("-", len(runes)+2)
	return fmt.Sprintf("\n %s\n< %s >\n %s\n        \\   ^__^\n         \\  (oo)\\_______\n            (__)\\       )\\/\\\n                ||----w |\n                ||     ||\n", border, message, border)
}

func (s *Session) runPortfolio(ctx context.Context, args string) string {
	items, err := s.getPortfolio(ctx)
	if err != nil {
		return "Error fetching portfolio projects"
	}
	filter, ok := optionValue(args, "--filter", "-f")
	if args != "" && !ok {
		return "Unknown option: " + args + "\n\nUsage:\n  portfolio               - List all projects\n  portfolio --filter <tech> - Filter by technology"
	}
	if ok {
		filtered := make([]portfolioItem, 0, len(items))
		for _, item := range items {
			for _, tech := range item.Technologies {
				if strings.Contains(strings.ToLower(tech), strings.ToLower(filter)) {
					filtered = append(filtered, item)
					break
				}
			}
		}
		items = filtered
		if len(items) == 0 {
			return fmt.Sprintf("No projects found using %q", filter)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\nProjects using %q:\n\n", filter)
		for i, item := range items {
			fmt.Fprintf(&b, "%d. %s\n", i+1, item.Title)
			if len(item.Technologies) > 0 {
				fmt.Fprintf(&b, "   Tech: %s\n", safeFields(item.Technologies))
			}
			fmt.Fprintf(&b, "   View: ./portfolio/%s\n\n", strings.TrimSuffix(item.Filename, ".md"))
		}
		return b.String()
	}
	if len(items) == 0 {
		return "No portfolio projects found."
	}
	var b strings.Builder
	b.WriteString("\n╔═══════════════════════════════════════════════════════════════╗\n║                    PORTFOLIO PROJECTS                         ║\n╠═══════════════════════════════════════════════════════════════╣\n\n")
	for i, item := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, item.Title)
		if item.Company != "" {
			fmt.Fprintf(&b, "   Company: %s", item.Company)
			if item.Year != "" {
				fmt.Fprintf(&b, " (%s)", item.Year)
			}
			b.WriteByte('\n')
		}
		if len(item.Technologies) > 0 {
			fmt.Fprintf(&b, "   Tech: %s\n", safeFields(item.Technologies))
		}
		if item.Excerpt != "" {
			fmt.Fprintf(&b, "   %s\n", item.Excerpt)
		}
		fmt.Fprintf(&b, "   View: ./portfolio/%s\n\n", strings.TrimSuffix(item.Filename, ".md"))
	}
	b.WriteString("╚═══════════════════════════════════════════════════════════════╝\n\nUsage: portfolio --filter <tech> to filter by technology")
	return b.String()
}

func (s *Session) runBlog(ctx context.Context, args string) string {
	items, err := s.getBlogs(ctx)
	if err != nil {
		return "Error fetching blog posts"
	}
	term, ok := optionValue(args, "--search", "-s")
	if args != "" && !ok {
		return "Unknown option: " + args + "\n\nUsage:\n  blog           - List all posts\n  blog --search <term> - Search posts"
	}
	if ok {
		filtered := make([]blogItem, 0, len(items))
		needle := strings.ToLower(term)
		for _, item := range items {
			haystack := strings.ToLower(strings.Join(append([]string{item.Title, item.Filename, item.Excerpt}, item.Tags...), " "))
			if strings.Contains(haystack, needle) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
		if len(items) == 0 {
			return fmt.Sprintf("No blog posts found matching %q", term)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\nSearch results for %q:\n\n", term)
		for i, item := range items {
			fmt.Fprintf(&b, "%d. %s\n", i+1, item.Title)
			if item.Excerpt != "" {
				fmt.Fprintf(&b, "   %s\n", item.Excerpt)
			}
			fmt.Fprintf(&b, "   Read: ./blog/%s\n\n", strings.TrimSuffix(item.Filename, ".md"))
		}
		return b.String()
	}
	if len(items) == 0 {
		return "No blog posts found."
	}
	var b strings.Builder
	b.WriteString("\n╔═══════════════════════════════════════════════════════════════╗\n║                        BLOG POSTS                             ║\n╠═══════════════════════════════════════════════════════════════╣\n\n")
	for i, item := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, item.Title)
		if item.Published != "" {
			fmt.Fprintf(&b, "   Published: %s\n", item.Published)
		}
		if len(item.Tags) > 0 {
			fmt.Fprintf(&b, "   Tags: %s\n", safeFields(item.Tags))
		}
		if item.Excerpt != "" {
			fmt.Fprintf(&b, "   %s\n", item.Excerpt)
		}
		fmt.Fprintf(&b, "   Read: ./blog/%s\n\n", strings.TrimSuffix(item.Filename, ".md"))
	}
	b.WriteString("╚═══════════════════════════════════════════════════════════════╝\n\nUsage: blog --search <term> to search posts")
	return b.String()
}

func optionValue(args string, options ...string) (string, bool) {
	for _, option := range options {
		if args == option {
			return "", true
		}
		if strings.HasPrefix(args, option+" ") || strings.HasPrefix(args, option+"\t") {
			return unquote(strings.TrimSpace(strings.TrimPrefix(args, option))), true
		}
	}
	return "", false
}

func (s *Session) runResume(ctx context.Context, args string) string {
	normalized := strings.ToLower(strings.TrimSpace(unquote(args)))
	if normalized == "--download" || normalized == "-d" || normalized == "download" {
		return "Resume PDF: https://javadevjt.tech/api/content/resume/download"
	}
	if normalized != "" {
		return "Unknown option: " + args + "\nUsage: resume [--download]"
	}
	if s.resumeOK {
		return s.resume
	}
	if s.fetch == nil {
		return "Unable to load resume (content API unavailable)"
	}
	body, err := s.fetch(ctx, "/api/content/resume")
	if err != nil || len(body) > maxResponseBytes {
		return "Unable to load resume (content API unavailable)"
	}
	var response struct {
		Text  string `json:"text"`
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil {
		return "Unable to load resume (invalid response)"
	}
	if response.Text != "" {
		s.resume = boundedOutput(response.Text)
		s.resumeOK = true
		return s.resume
	}
	if response.Error != "" {
		return boundedOutput(response.Error)
	}
	return "Resume data not available."
}

func (s *Session) getPortfolio(ctx context.Context) ([]portfolioItem, error) {
	if s.portfolioOK {
		return s.portfolio, nil
	}
	if s.fetch == nil {
		return nil, fmt.Errorf("content API unavailable")
	}
	body, err := s.fetch(ctx, "/api/content/portfolio/list")
	if err != nil || len(body) > maxResponseBytes {
		return nil, fmt.Errorf("content API unavailable")
	}
	var items []portfolioItem
	if err := json.Unmarshal(body, &items); err != nil || len(items) > maxMetadataItems {
		return nil, fmt.Errorf("invalid portfolio response")
	}
	clean := make([]portfolioItem, 0, len(items))
	for _, item := range items {
		if !validFilename(item.Filename) || !strings.HasSuffix(strings.ToLower(item.Filename), ".md") {
			continue
		}
		item.Title, item.Company, item.Year, item.Excerpt = safeField(item.Title), safeField(item.Company), safeField(item.Year), safeField(item.Excerpt)
		item.Technologies = cleanFields(item.Technologies)
		clean = append(clean, item)
	}
	s.portfolio, s.portfolioOK = clean, true
	return clean, nil
}

func (s *Session) getBlogs(ctx context.Context) ([]blogItem, error) {
	if s.blogsOK {
		return s.blogs, nil
	}
	if s.fetch == nil {
		return nil, fmt.Errorf("content API unavailable")
	}
	body, err := s.fetch(ctx, "/api/content/blog/list")
	if err != nil || len(body) > maxResponseBytes {
		return nil, fmt.Errorf("content API unavailable")
	}
	var items []blogItem
	if err := json.Unmarshal(body, &items); err != nil || len(items) > maxMetadataItems {
		return nil, fmt.Errorf("invalid blog response")
	}
	clean := make([]blogItem, 0, len(items))
	for _, item := range items {
		if !validFilename(item.Filename) || !strings.HasSuffix(strings.ToLower(item.Filename), ".md") {
			continue
		}
		item.Title, item.Published, item.Excerpt = safeField(item.Title), safeField(item.Published), safeField(item.Excerpt)
		item.Tags = cleanFields(item.Tags)
		clean = append(clean, item)
	}
	s.blogs, s.blogsOK = clean, true
	return clean, nil
}

func (s *Session) changeDirectory(ctx context.Context, requested string) string {
	if requested == "" || requested == "~" {
		s.currentPath = homePath
		return "Changed directory to " + s.currentPath
	}
	var candidate string
	switch {
	case strings.HasPrefix(requested, "~/"):
		candidate = homePath + "/" + requested[2:]
	case strings.HasPrefix(requested, "/"):
		candidate = requested
	default:
		candidate = s.currentPath + "/" + requested
	}
	parts := make([]string, 0, 4)
	for _, segment := range strings.Split(candidate, "/") {
		switch segment {
		case "", ".":
		case "..":
			if len(parts) > 2 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, segment)
		}
	}
	newPath := "/" + strings.Join(parts, "/")
	if newPath != homePath && !strings.HasPrefix(newPath, homePath+"/") {
		return fmt.Sprintf("cd: %s: No such directory", requested)
	}
	if newPath == homePath+"/portfolio" || newPath == homePath+"/blog" {
		if _, err := s.loadDirectory(ctx, strings.TrimPrefix(newPath, homePath+"/")); err != nil {
			return fmt.Sprintf("cd: %s: No such directory", requested)
		}
	} else if newPath != homePath {
		return fmt.Sprintf("cd: %s: No such directory", requested)
	}
	s.currentPath = newPath
	return "Changed directory to " + newPath
}

func (s *Session) listDirectory(ctx context.Context, long bool) string {
	if s.currentPath == homePath {
		_, _ = s.loadDirectory(ctx, "portfolio")
		_, _ = s.loadDirectory(ctx, "blog")
	} else if s.currentPath == homePath+"/portfolio" {
		if _, err := s.loadDirectory(ctx, "portfolio"); err != nil {
			return "ls: cannot access current directory"
		}
	} else if s.currentPath == homePath+"/blog" {
		if _, err := s.loadDirectory(ctx, "blog"); err != nil {
			return "ls: cannot access current directory"
		}
	}
	entries := s.currentEntries()
	if !long {
		lines := make([]string, 0, len(entries))
		for _, entry := range entries {
			if s.currentPath == homePath && (entry == "portfolio" || entry == "blog") {
				lines = append(lines, entry+"/")
			} else {
				lines = append(lines, strings.TrimSuffix(entry, ".md"))
			}
		}
		return strings.Join(lines, "\n")
	}
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "total %d\n", len(entries))
	for _, entry := range entries {
		if s.currentPath == homePath && (entry == "portfolio" || entry == "blog") {
			fmt.Fprintf(&b, "drwxr-xr-x  1 visitor visitor  4096 %s/\n", entry)
		} else if s.currentPath != homePath {
			fmt.Fprintf(&b, "-rwxr-xr-x  1 visitor visitor  2048 %s\n", strings.TrimSuffix(entry, ".md"))
		} else {
			fmt.Fprintf(&b, "-rw-r--r--  1 visitor visitor  1024 %s\n", entry)
		}
	}
	return b.String()
}

func (s *Session) currentEntries() []string {
	if s.currentPath == homePath {
		return []string{"about.txt", "blog", "contact.txt", "portfolio", "resume.txt"}
	}
	name := strings.TrimPrefix(s.currentPath, homePath+"/")
	entries := append([]string(nil), s.directories[name]...)
	sort.Strings(entries)
	return entries
}

func (s *Session) loadDirectory(ctx context.Context, name string) ([]string, error) {
	if name != "portfolio" && name != "blog" {
		return nil, fmt.Errorf("invalid directory")
	}
	if entries, ok := s.directories[name]; ok {
		return entries, nil
	}
	if s.fetch == nil {
		return nil, fmt.Errorf("content API unavailable")
	}
	body, err := s.fetch(ctx, "/api/content/directory/"+name)
	if err != nil || len(body) > maxResponseBytes {
		return nil, fmt.Errorf("content API unavailable")
	}
	var response struct {
		Contents []string `json:"contents"`
	}
	if err := json.Unmarshal(body, &response); err != nil || len(response.Contents) > maxDirectoryFiles {
		return nil, fmt.Errorf("invalid directory response")
	}
	entries := make([]string, 0, len(response.Contents))
	for _, entry := range response.Contents {
		if validFilename(entry) && strings.HasSuffix(strings.ToLower(entry), ".md") {
			entries = append(entries, entry)
		}
	}
	sort.Strings(entries)
	s.directories[name] = entries
	return entries, nil
}

func (s *Session) cat(ctx context.Context, filename string) string {
	if filename == "about.txt" && s.currentPath == homePath {
		return aboutText
	}
	if filename == "contact.txt" && s.currentPath == homePath {
		return contactText
	}
	if filename == "resume.txt" && s.currentPath == homePath {
		return s.runResume(ctx, "")
	}
	if s.currentPath == homePath+"/portfolio" || s.currentPath == homePath+"/blog" {
		return s.readContentFile(ctx, strings.TrimSuffix(filename, ".md"))
	}
	return fmt.Sprintf("cat: %s: No such file", filename)
}

func (s *Session) runFile(ctx context.Context, filename string) (string, bool) {
	if s.currentPath != homePath+"/portfolio" && s.currentPath != homePath+"/blog" {
		return fmt.Sprintf("./%s: Cannot execute from this directory", filename), true
	}
	return s.readContentFile(ctx, strings.TrimSuffix(filename, ".md")), true
}

func (s *Session) readContentFile(ctx context.Context, name string) string {
	if !validFilename(name) {
		return fmt.Sprintf("./%s: No such file or directory", name)
	}
	dir := strings.TrimPrefix(s.currentPath, homePath+"/")
	entries, err := s.loadDirectory(ctx, dir)
	if err != nil {
		return "Unable to load content directory."
	}
	filename := ""
	for _, entry := range entries {
		if strings.EqualFold(strings.TrimSuffix(entry, ".md"), name) {
			filename = entry
			break
		}
	}
	if filename == "" {
		return fmt.Sprintf("./%s: No such file or directory", name)
	}
	if s.fetch == nil {
		return fmt.Sprintf("./%s: Error loading content", name)
	}
	path := "/api/content/file?path=" + url.QueryEscape(dir+"/"+filename)
	body, err := s.fetch(ctx, path)
	if err != nil || len(body) > maxResponseBytes {
		return fmt.Sprintf("./%s: Error loading content", name)
	}
	var response struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return fmt.Sprintf("./%s: Invalid content response", name)
	}
	if response.Content == "" {
		return "Content not available"
	}
	return boundedOutput(response.Content)
}

func (s *Session) find(ctx context.Context, name string) string {
	if name == "" {
		return "Usage: find <filename>"
	}
	for _, dir := range []string{"portfolio", "blog"} {
		_, _ = s.loadDirectory(ctx, dir)
	}
	needle := strings.ToLower(name)
	var results []string
	for _, fixed := range []string{"about.txt", "contact.txt", "resume.txt"} {
		if strings.Contains(strings.ToLower(fixed), needle) {
			results = append(results, homePath+"/"+fixed)
		}
	}
	for _, dir := range []string{"blog", "portfolio"} {
		for _, filename := range s.directories[dir] {
			base := strings.TrimSuffix(filename, ".md")
			if strings.Contains(strings.ToLower(filename), needle) || strings.Contains(strings.ToLower(base), needle) {
				results = append(results, homePath+"/"+dir+"/"+base)
			}
		}
	}
	if len(results) == 0 {
		return fmt.Sprintf("find: '%s': No such file or directory", name)
	}
	return strings.Join(results, "\n")
}

func (s *Session) grep(ctx context.Context, term string) string {
	if term == "" {
		return "Usage: grep <search term>"
	}
	entries := s.currentEntries()
	if s.currentPath != homePath {
		name := strings.TrimPrefix(s.currentPath, homePath+"/")
		_, _ = s.loadDirectory(ctx, name)
		entries = s.currentEntries()
	}
	var matches []string
	needle := strings.ToLower(term)
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry), needle) || strings.Contains(strings.ToLower(strings.TrimSuffix(entry, ".md")), needle) {
			matches = append(matches, entry+": matched")
		}
	}
	if len(matches) == 0 {
		return fmt.Sprintf("grep: no matches found for '%s'", term)
	}
	return strings.Join(matches, "\n")
}

func (s *Session) tree(ctx context.Context) string {
	_, _ = s.loadDirectory(ctx, "portfolio")
	_, _ = s.loadDirectory(ctx, "blog")
	var b strings.Builder
	b.WriteString(homePath + "/\n├── about.txt\n├── contact.txt\n├── resume.txt\n├── blog/\n")
	appendTree(&b, s.directories["blog"])
	b.WriteString("└── portfolio/\n")
	appendTree(&b, s.directories["portfolio"])
	return b.String()
}

func appendTree(b *strings.Builder, entries []string) {
	for i, entry := range entries {
		connector := "├── "
		if i == len(entries)-1 {
			connector = "└── "
		}
		b.WriteString("    " + connector + strings.TrimSuffix(entry, ".md") + "\n")
	}
}

func splitHead(line string) (head, rest string, hasArgs bool) {
	line = strings.TrimLeft(line, " \t")
	if line == "" {
		return "", "", false
	}
	quote := rune(0)
	for i, r := range line {
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
		} else if r == ' ' || r == '\t' {
			return unquote(line[:i]), strings.TrimLeft(line[i:], " \t"), true
		}
	}
	return unquote(line), "", false
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func validFilename(filename string) bool {
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\\x00") || strings.HasPrefix(filename, ".") {
		return false
	}
	for _, r := range filename {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return len(filename) <= 200
}

func safeField(value string) string { return sanitize(value) }

func safeFields(items []string) string { return strings.Join(cleanFields(items), ", ") }

func cleanFields(items []string) []string {
	clean := make([]string, 0, len(items))
	for _, item := range items {
		if item = safeField(item); item != "" {
			clean = append(clean, item)
		}
	}
	return clean
}

// sanitize drops terminal control sequences and unsafe control characters,
// preserving newlines, tabs, and printable Unicode.
func sanitize(input string) string {
	input = strings.ToValidUTF8(input, "�")
	var b strings.Builder
	state := byte(0) // 0 text, 1 after ESC, 2 CSI, 3 OSC, 4 OSC after ESC
	for _, r := range input {
		switch state {
		case 1:
			state = 0
			if r == '[' {
				state = 2
			} else if r == ']' || r == 'P' || r == '^' || r == '_' {
				state = 3
			}
			continue
		case 2:
			if r >= 0x40 && r <= 0x7e {
				state = 0
			}
			continue
		case 3:
			if r == '\a' {
				state = 0
			} else if r == '\x1b' {
				state = 4
			}
			continue
		case 4:
			if r == '\\' {
				state = 0
			} else {
				state = 3
			}
			continue
		}
		if r == '\x1b' {
			state = 1
			continue
		}
		if r == '\r' {
			continue
		}
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		if isBidiControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isBidiControl(r rune) bool {
	return r == '\u061c' || r == '\u200e' || r == '\u200f' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

func boundedOutput(output string) string {
	output = sanitize(output)
	if len(output) <= maxOutputBytes {
		return output
	}
	cut := maxOutputBytes - len("\n[output truncated]")
	for cut > 0 && !isUTF8Boundary(output, cut) {
		cut--
	}
	return output[:cut] + "\n[output truncated]"
}

func isUTF8Boundary(text string, index int) bool {
	return index >= len(text) || (index >= 0 && text[index]&0xc0 != 0x80)
}

func displayPath(path string) string {
	if path == homePath {
		return "~"
	}
	return "~" + strings.TrimPrefix(path, homePath)
}
