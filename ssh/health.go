package main

import (
	"net"
	"net/http"
	"regexp"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Set at build time, never inferred from the requested version or runtime env.
var sourceCommit string

func healthServer(address string, key ssh.PublicKey, commit string) *http.Server {
	return &http.Server{
		Addr:                         "127.0.0.1:8081",
		Handler:                      healthHandler(commit, func() bool { return checkGuest(address, key) }),
		ReadHeaderTimeout:            2 * time.Second,
		ReadTimeout:                  3 * time.Second,
		WriteTimeout:                 5 * time.Second,
		IdleTimeout:                  10 * time.Second,
		MaxHeaderBytes:               4096,
		DisableGeneralOptionsHandler: true,
	}
}

func healthHandler(commit string, probe func() bool) http.Handler {
	valid := regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit)
	// Collapse simultaneous requests and cap how often public traffic can
	// consume SSH admission slots. Cache failures for the same short interval.
	var mu sync.Mutex
	var until time.Time
	var healthy bool
	check := func() bool {
		mu.Lock()
		defer mu.Unlock()
		if !time.Now().Before(until) {
			healthy = probe()
			until = time.Now().Add(3 * time.Second)
		}
		return healthy
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.EscapedPath() != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !valid || !check() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("X-Release-Version", commit)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(commit + "\n"))
	})
}

// Neither the destination nor the command comes from the HTTP request.
func checkGuest(address string, key ssh.PublicKey) bool {
	deadline := time.Now().Add(2 * time.Second)
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.Dial("tcp4", address)
	if err != nil {
		return false
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return false
	}
	c, channels, requests, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{
		User: "guest", HostKeyCallback: ssh.FixedHostKey(key),
	})
	if err != nil {
		return false
	}
	client := ssh.NewClient(c, channels, requests)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return false
	}
	defer session.Close()
	out, err := session.Output("whoami")
	return err == nil && string(out) == "guest@javadevjt.tech\n"
}
