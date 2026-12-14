package services

import (
	"app/models"
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestUbuntuAuthentication(t *testing.T) {
	if !Laboratory() || os.Getenv("HARBOR_SESSION_TEST") == "" {
		t.Skip("requires disposable password fixture")
	}
	password, err := os.ReadFile(os.Getenv("HARBOR_SESSION_TEST"))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(password)
	s := models.Server{ID: 42, Name: "Password fixture", Host: "harbor-lab-password", RemoteUser: "harborprompt"}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	session := &AdminSession{}
	defer session.Lock()
	if session.Unlock(ctx, s, []byte("wrong")) == nil || session.Status(s) == "unlocked" {
		t.Fatal("failed open")
	}
	if err = session.Unlock(ctx, s, bytes.TrimSpace(password)); err != nil {
		t.Fatal(err, session.Status(s))
	}
	if bytes.Count(password, []byte{0}) < len(password)-1 {
		t.Fatal("credential was retained")
	}
	other := s
	other.RemoteUser = "other"
	if session.Status(other) != "locked" {
		t.Fatal("cross identity")
	}
	for range 2 {
		out, err := session.Run(ctx, s, []byte("import os;print(os.getuid())"), nil)
		if err != nil || string(out) != "0\n" {
			t.Fatal(err, len(out))
		}
	}
	if _, err := session.Audit(ctx, s); err != nil {
		t.Fatal(err)
	}
	asked := 0
	err = session.Task(ctx, s, "restart", models.Project{}, func(text string, ask, hidden bool) ([]byte, error) {
		if ask {
			asked++
			if asked == 1 {
				return []byte("nginx"), nil
			}
			if !strings.Contains(text, "APPLY") {
				t.Error("missing confirmation")
			}
			return []byte(""), nil
		}
		return nil, nil
	})
	if err == nil || asked != 2 {
		t.Fatal("cancel failed", asked, err)
	}
	session.mu.Lock()
	session.current.timer.Reset(10 * time.Millisecond)
	session.mu.Unlock()
	deadline := time.Now().Add(4 * time.Second)
	for session.Status(s) != "locked" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := session.Run(ctx, s, nil, nil); err != ErrLocked {
		t.Fatal(err)
	}
}
