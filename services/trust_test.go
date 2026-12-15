package services

import (
	"app/models"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A disposable SSH peer exercises the actual native request and session framing.
func TestTrustedSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HARBOR_MODE", "")
	t.Setenv("HARBOR_DESKTOP", "1")
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(`#!/bin/sh
echo '{"user":"fixture"}'
read -r secret
if [ "$secret" != fixture ]; then echo '{"state":"denied"}'; exit; fi
echo '{"state":"ready"}'
while read -r line; do
 case "$line" in
 ZXhwaXJl) if [ ! -f "$HOME/expired" ]; then : > "$HOME/expired"; echo '{"state":"expired"}'; exit; fi;;
 bG9zdA==) echo lost >> "$HOME/attempts"; exit;;
 esac
 echo '{"output":"b2s="}'
 echo '{"state":"ok"}'
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	a := new(AdminSession)
	defer a.Lock()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first := models.Server{ID: 1, Host: "one.test", OS: "Ubuntu", RemoteUser: "fixture"}
	second := first
	second.ID = 2
	second.Host = "two.test"
	for _, s := range []models.Server{first, second} {
		a.SetTrust(ctx, SessionScope(s), "trusted")
	}
	reply := func(value string) {
		go func() {
			for ctx.Err() == nil {
				sent := false
				questions.Range(func(key, _ any) bool { Reply(key.(string), []byte(value)); sent = true; return false })
				if sent {
					return
				}
				time.Sleep(time.Millisecond)
			}
		}()
	}
	run := func(s models.Server, program string) {
		t.Helper()
		out, err := a.Run(ctx, s, []byte(program), nil)
		if err != nil || string(out) != "ok" {
			t.Fatalf("command %s: %v %q", program, err, out)
		}
	}
	reply("fixture")
	run(first, "initial")
	reply("fixture")
	run(second, "initial")
	for range 30 {
		run(first, "read")
		run(second, "read")
	}
	reply("fixture")
	run(first, "expire")
	a.Disconnect(first)
	reply("fixture")
	run(first, "reconnected")
	if _, err := a.Run(ctx, second, []byte("lost"), nil); !errors.Is(err, ErrSessionLost) {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "attempts")); string(data) != "lost\n" {
		t.Fatal("ambiguous command replayed")
	}
	changed := first
	changed.RemoteUser = "replacement"
	if a.Trust(changed) != "" || a.Status(changed) != "locked" {
		t.Fatal("trust crossed accounts")
	}
	a.Lock()
	if a.Trust(first) != "paused" || a.Status(first) != "locked" {
		t.Fatal("lock did not stop access")
	}
	a.SetTrust(ctx, SessionScope(first), "trusted")
	reply("wrong")
	if _, err := a.Run(ctx, first, nil, nil); err == nil || a.Trust(first) != "attention" {
		t.Fatal("bad credential did not suspend access")
	}
	a.SetTrust(ctx, SessionScope(first), "trusted")
	reply("fixture")
	run(first, "repaired")
	a.LockServer(first)
	if a.Trust(first) != "" || a.Status(first) != "locked" {
		t.Fatal("revocation failed")
	}
}
