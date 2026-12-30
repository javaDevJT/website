// This service implements the portfolio protocol only. It has no operating
// system account mapping, PTY device, subprocess, file transfer or proxy.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const (
	hostKeyPath   = "/run/secrets/ssh_host_ed25519_key"
	listenAddress = "127.0.0.1:2222"
	maxSessions   = 32
	maxLine       = 512
	maxLifetime   = 30 * time.Minute
	idleTimeout   = 5 * time.Minute
)

func loadKey(path string) (ssh.Signer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return nil, errors.New("use a private Ed25519 key file readable only by its owner")
	}
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return nil, err
	}
	key, err := ssh.ParsePrivateKey(b)
	if err != nil || key.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, errors.New("invalid Ed25519 host key")
	}
	return key, nil
}

func main() {
	signer, err := loadKey(hostKeyPath)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", listenAddress)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	context.AfterFunc(ctx, func() { listener.Close() })
	health := healthServer(listener.Addr().String(), signer.PublicKey(), sourceCommit)
	context.AfterFunc(ctx, func() { health.Close() })
	go func() {
		if err := health.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	site := newPublicSite()
	go site.follow(ctx)
	log.Printf("Portfolio SSH ready, host key %s", ssh.FingerprintSHA256(signer.PublicKey()))
	if err := serve(ctx, listener, signer, site); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, l net.Listener, key ssh.Signer, site *publicSite) error {
	cfg := &ssh.ServerConfig{
		NoClientAuth: true, // Public guest experience. Never ask for personal credentials.
		MaxAuthTries: 1, ServerVersion: "SSH-2.0-Portfolio",
	}
	cfg.AddHostKey(key)
	slots := make(chan struct{}, maxSessions)
	// The connector is local. Its IP cannot identify individual visitors.
	budget := make(chan struct{}, 16)
	for range cap(budget) {
		budget <- struct{}{}
	}
	refill := time.NewTicker(250 * time.Millisecond)
	defer refill.Stop()
	budgetCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-budgetCtx.Done():
				return
			case <-refill.C:
				select {
				case budget <- struct{}{}:
				default:
				}
			}
		}
	}()
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		select {
		case <-budget:
		default:
			conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				serveConn(ctx, conn, cfg, site)
			}()
		default:
			conn.Close()
		}
	}
}

type deadlineConn struct{ net.Conn }

func (c deadlineConn) Write(b []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

func serveConn(parent context.Context, raw net.Conn, cfg *ssh.ServerConfig, site *publicSite) {
	ctx, cancel := context.WithTimeout(parent, maxLifetime)
	defer cancel()
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	setup := time.AfterFunc(12*time.Second, func() { raw.Close() })
	defer setup.Stop()
	conn, channels, requests, err := ssh.NewServerConn(deadlineConn{raw}, cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	for next := range channels {
		if next.ChannelType() != "session" {
			next.Reject(ssh.Prohibited, "portfolio sessions only")
			continue
		}
		ch, reqs, err := next.Accept()
		if err != nil {
			return
		}
		go func() {
			for other := range channels {
				other.Reject(ssh.Prohibited, "one session per connection")
			}
		}()
		runSession(ctx, ch, reqs, setup, site)
		// OpenSSH sends its channel-close and disconnect after exit-status.
		// Closing TCP first can turn even a successful command into exit 255.
		go ssh.DiscardRequests(reqs)
		ch.Close()
		grace := time.AfterFunc(2*time.Second, func() { raw.Close() })
		conn.Wait()
		grace.Stop()
		return
	}
}

type ptyRequest struct {
	Term                         string
	Columns, Rows, Width, Height uint32
	Modes                        string
}
type size struct{ Columns, Rows, Width, Height uint32 }

func (s size) dimensions() (int, int) {
	return int(max(24, min(s.Columns, 200))), int(max(6, min(s.Rows, 80)))
}

func safeLine(line string) bool {
	return len(line) <= maxLine && utf8.ValidString(line) && strings.IndexFunc(line, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func runSession(parent context.Context, ch ssh.Channel, requests <-chan *ssh.Request, setup *time.Timer, site *publicSite) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var screen size
	havePTY, started := false, false
	finished := make(chan uint32, 1)
	resize := make(chan size, 1)
	for {
		select {
		case <-ctx.Done():
			return
		case status := <-finished:
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{status}))
			return
		case req, ok := <-requests:
			if !ok {
				return
			}
			accept := false
			switch req.Type {
			case "pty-req":
				var p ptyRequest
				if !started && !havePTY && len(req.Payload) <= 4096 && ssh.Unmarshal(req.Payload, &p) == nil && len(p.Term) <= 128 {
					screen = size{Columns: p.Columns, Rows: p.Rows}
					havePTY, accept = true, true
				}
			case "window-change":
				var sz size
				if havePTY && ssh.Unmarshal(req.Payload, &sz) == nil {
					screen = sz
					if started {
						select {
						case <-resize:
						default:
						}
						resize <- sz
					}
					accept = true
				}
			case "shell", "exec":
				if started {
					break
				}
				var cmd struct{ Line string }
				if req.Type == "exec" {
					if len(req.Payload) > maxLine+4 || ssh.Unmarshal(req.Payload, &cmd) != nil || !safeLine(cmd.Line) || strings.TrimSpace(cmd.Line) == "" {
						break
					}
				} else if !havePTY || len(req.Payload) != 0 {
					break
				}
				if !setup.Stop() {
					return
				}
				if err := req.Reply(true, nil); err != nil {
					return
				}
				started = true
				width, height := screen.dimensions()
				app := newConsole(ctx, site, width, height)
				go func(pty bool) {
					if pty && (cmd.Line == "" || liveCommand(cmd.Line)) {
						finished <- app.interactive(ch, resize, cmd.Line)
						return
					}
					output, code := app.execute(cmd.Line, false)
					fmt.Fprintln(ch, clean(output))
					finished <- code
				}(havePTY)
				continue
			}
			// Everything else (including agent, X11, env and subsystem) is denied.
			req.Reply(accept, nil)
		}
	}
}
