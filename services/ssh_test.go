package services

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestOpenSSHConnection(t *testing.T) {
	t.Setenv("HARBOR_MODE", "")
	dir := t.TempDir()
	write := func(name string, contents []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, contents, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	generate := func() (ssh.Signer, ed25519.PrivateKey) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return signer, key
	}
	host, _ := generate()
	client, private := generate()
	block, err := ssh.MarshalPrivateKey(private, "harbor-test")
	if err != nil {
		t.Fatal(err)
	}
	path := write("fixture key", pem.EncodeToMemory(block))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	known := write("known_hosts", fmt.Appendf(nil, "[127.0.0.1]:%d %s", port, ssh.MarshalAuthorizedKey(host.PublicKey())))
	config := write("config", fmt.Appendf(nil, "Host fixture\n HostName 127.0.0.1\n Port %d\n User operator\n UserKnownHostsFile \"%s\"\n GlobalKnownHostsFile /dev/null\n", port, known))
	server := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "operator" || !bytes.Equal(key.Marshal(), client.PublicKey().Marshal()) {
			return nil, fmt.Errorf("unexpected SSH identity")
		}
		return nil, nil
	}}
	server.AddHostKey(host)
	// Keep the socket path below the macOS Unix-domain length limit.
	socketDir, err := os.MkdirTemp("/tmp", "harbor-agent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	sock := filepath.Join(socketDir, "agent")
	socket, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	t.Setenv("SSH_AUTH_SOCK", sock)
	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: private}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			peer, err := socket.Accept()
			if err != nil {
				return
			}
			go func() { defer peer.Close(); agent.ServeAgent(ring, peer) }()
		}
	}()
	for _, keyPath := range []string{"", path} {
		done := make(chan error, 1)
		go func() { done <- serveProbe(ln, server) }()
		identity, err := probeSSH(t.Context(), Connection{Host: "fixture", KeyPath: keyPath}, config)
		if err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if identity != (Identity{User: "operator", OS: "Ubuntu 26.04", Sudo: false}) {
			t.Fatalf("wrong probe result: %+v", identity)
		}
	}
	other, _ := generate()
	write("known_hosts", fmt.Appendf(nil, "[127.0.0.1]:%d %s", port, ssh.MarshalAuthorizedKey(other.PublicKey())))
	done := make(chan error, 1)
	go func() { done <- serveProbe(ln, server) }()
	_, err = probeSSH(t.Context(), Connection{Host: "fixture", KeyPath: path}, config)
	if err == nil || !strings.Contains(err.Error(), "Host key changed") {
		t.Fatalf("expected changed host refusal, got %v", err)
	}
	if <-done == nil {
		t.Fatal("command executed on untrusted host")
	}
	_, err = runSSH(t.Context(), Connection{Host: "fixture", Username: "operator"}, config, probe, "", 250*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout, got %v", err)
	}
}

func serveProbe(ln net.Listener, config *ssh.ServerConfig) error {
	raw, err := ln.Accept()
	if err != nil {
		return err
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn, chans, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return err
	}
	defer conn.Close()
	go ssh.DiscardRequests(requests)
	ch, ok := <-chans
	if !ok || ch.ChannelType() != "session" {
		return fmt.Errorf("expected session")
	}
	session, reqs, err := ch.Accept()
	if err != nil {
		return err
	}
	defer session.Close()
	for r := range reqs {
		if r.Type != "exec" {
			r.Reply(false, nil)
			continue
		}
		var cmd struct{ Value string }
		if err := ssh.Unmarshal(r.Payload, &cmd); err != nil || cmd.Value != probe {
			return fmt.Errorf("unexpected remote command")
		}
		r.Reply(true, nil)
		fmt.Fprint(session, "harbor:operator\nUbuntu 26.04\nlimited\n")
		_, err = session.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return err
	}
	return fmt.Errorf("missing probe")
}

func TestSSHFailures(t *testing.T) {
	for text, want := range map[string]string{
		"REMOTE HOST IDENTIFICATION HAS CHANGED": "Host key changed",
		"Host key verification failed":           "Unknown host key",
		"Permission denied":                      "Access denied",
		"Connection timed out":                   "timed out",
		"Could not resolve":                      "hostname",
	} {
		message := sshFailure(text + " secret-marker").Error()
		if !strings.Contains(message, want) || strings.Contains(message, "secret-marker") {
			t.Errorf("unexpected message %q", message)
		}
	}
}

func TestContinuityJobsUseFixedUnits(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, tc := range []struct{ job, id, want string }{
		{"monitor", "", "harbor-monitor.service"}, {"backup", "", "harbor-backup.service"},
		{"verify", id, "harbor-verify@" + id + ".service"}, {"verify", id + ";id", ""}, {"verify", "latest", ""}, {"backup", id, ""}, {"restart nginx", "", ""},
	} {
		got, err := continuityUnit(tc.job, tc.id)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("invalid result %q %v", got, err)
		}
	}
}
