package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func fixture(t *testing.T) (string, ssh.PublicKey, *publicSite) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	site := newPublicSite()
	site.readStream(strings.NewReader(event(time.Now().UTC().Truncate(time.Second), 5)))
	go serve(t.Context(), l, key, site)
	return l.Addr().String(), key.PublicKey(), site
}

func dial(t *testing.T, addr string, key ssh.PublicKey) *ssh.Client {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	c, channels, requests, err := ssh.NewClientConn(conn, addr, &ssh.ClientConfig{User: "guest", HostKeyCallback: ssh.FixedHostKey(key)})
	if err != nil {
		t.Fatal(err)
	}
	client := ssh.NewClient(c, channels, requests)
	t.Cleanup(func() { client.Close() })
	return client
}

func TestKeyPermissions(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(key, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "host")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadKey(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := loadKey(path); err == nil {
		t.Fatal("group-readable key accepted")
	}
}

func TestOpenSSH(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("OpenSSH client unavailable")
	}
	addr, key, _ := fixture(t)
	host, port, _ := net.SplitHostPort(addr)
	known := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(known, append([]byte("["+host+"]:"+port+" "), ssh.MarshalAuthorizedKey(key)...), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd, match string
		status     int
	}{
		{"about", "Joshua Terk", 0}, {"runner --brief", "RUNNER TELEMETRY", 0},
		{"help", "portfolio", 0}, {"sh -c whoami", "Unknown portfolio command", 127},
		{"scp -t file", "Unknown portfolio command", 127}, {"echo $(whoami)", "$(whoami)", 0},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		cmd := exec.CommandContext(ctx, "ssh", "-F", "none", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile="+known, "-T", "-p", port, "guest@"+host, tc.cmd)
		out, err := cmd.CombinedOutput()
		cancel()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.status || !bytes.Contains(out, []byte(tc.match)) || bytes.ContainsRune(out, '\x1b') {
			t.Fatalf("ssh %q: %q (%v)", tc.cmd, out, err)
		}
	}
}

func TestProtocolBoundary(t *testing.T) {
	addr, key, _ := fixture(t)
	client := dial(t, addr, key)
	for _, typ := range []string{"direct-tcpip", "direct-streamlocal@openssh.com", "auth-agent@openssh.com", "x11"} {
		if _, _, err := client.OpenChannel(typ, nil); err == nil {
			t.Fatalf("%s channel opened", typ)
		}
	}
	if ok, _, err := client.SendRequest("tcpip-forward", true, nil); err != nil || ok {
		t.Fatalf("port forward reply: %v %v", ok, err)
	}
	ch, requests, err := client.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(requests)
	if _, err := client.NewSession(); err == nil {
		t.Fatal("second session opened")
	}
	for _, tc := range []struct{ typ, body string }{
		{"shell", ""}, {"subsystem", "sftp"}, {"auth-agent-req@openssh.com", ""}, {"x11-req", ""},
		{"env", "INJECT"}, {"exec", "help\nexit"}, {"exec", strings.Repeat("a", maxLine+1)}, {"exec", "\x1b[31m"},
	} {
		var payload []byte
		if tc.body != "" {
			payload = ssh.Marshal(struct{ Value string }{tc.body})
		}
		if ok, err := ch.SendRequest(tc.typ, true, payload); ok || err != nil {
			t.Fatalf("%s: %v %v", tc.typ, ok, err)
		}
	}
	ch.Close()
}

func TestInteractive(t *testing.T) {
	addr, key, _ := fixture(t)
	client := dial(t, addr, key)
	session, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.RequestPty("xterm", 24, 100, ssh.TerminalModes{}); err != nil {
		t.Fatal(err)
	}
	stdin, _ := session.StdinPipe()
	stdout, _ := session.StdoutPipe()
	if err := session.Shell(); err != nil {
		t.Fatal(err)
	}
	await := func(part string) {
		t.Helper()
		var b strings.Builder
		buf := make([]byte, 2048)
		for !strings.Contains(b.String(), part) {
			n, err := stdout.Read(buf)
			b.Write(buf[:n])
			if err != nil || b.Len() > 64<<10 {
				t.Fatalf("expected %q: %.1024q (%v)", part, b.String(), err)
			}
		}
	}
	await("Welcome")
	if err := session.WindowChange(30, 112); err != nil {
		t.Fatal(err)
	}
	io.WriteString(stdin, "runner\r")
	await("RUNNER")
	io.WriteString(stdin, "\t")
	await("Queue")
	io.WriteString(stdin, "q")
	await("closed")
	io.WriteString(stdin, "exit\r")
	go io.Copy(io.Discard, stdout)
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestOneShotInvalidFlag(t *testing.T) {
	addr, key, _ := fixture(t)
	session, err := dial(t, addr, key).NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, err := session.Output("runner --wrong")
	var exit *ssh.ExitError
	if !errors.As(err, &exit) || exit.ExitStatus() != 2 || !strings.Contains(string(out), "--queue") {
		t.Fatalf("bad flag: %s, %v", out, err)
	}
}

func event(at time.Time, count int) string {
	return fmt.Sprintf("event: snapshot\ndata: "+`{"reportedAt":%q,"windowHours":24,"jobsCompleted":%d,"jobsSucceeded":%d,"jobsFailed":0,"jobSeconds":60,"meanQueueSeconds":1,"p95QueueSeconds":1}`+"\n\n", at.UTC().Format(time.RFC3339), count, count)
}
