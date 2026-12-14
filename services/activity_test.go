package services

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveMilestones(t *testing.T) {
	ctx := Begin(t.Context(), 9876, 345, "Codex", "Deploy")
	Stage(ctx, "Check repository")
	Stage(Begin(t.Context(), 9876, 345, "Codex", "Deploy"), "Check repository")
	Milestone(ctx, "waiting", "Review")
	rows := Tasks(9876, 345, true)
	if len(rows) != 1 || len(rows[0].Events) != 3 || rows[0].Actor != "Codex" || len(Tasks(9877, 345, false)) != 0 {
		t.Fatal(rows)
	}
	Finish(ctx, errors.New("private text"))
	Stage(ctx, "Late write")
	if len(Tasks(9876, 345, true)) != 0 || len(rows[0].Events) != 3 {
		t.Fatal("not a snapshot")
	}
	last := Tasks(9876, 345, false)[0].Events[3]
	if last.Status != "failed" || strings.Contains(last.Stage, "private") {
		t.Fatal(last)
	}
}
func TestReviewExactHostKey(t *testing.T) {
	question := "The authenticity of host 'demo' can't be established.\nED25519 key fingerprint is SHA256:" + strings.Repeat("x", 43) + ".\nAre you sure you want to continue connecting (yes/no/[fingerprint])? "
	if !validQuestion(question) || validQuestion("Enter password") {
		t.Fatal("prompt classification")
	}
	path := filepath.Join(t.TempDir(), "question")
	t.Setenv("HARBOR_QUESTION", path)
	run := func(prompt string) bool {
		data, err := exec.Command("sh", "-c", askHost, "ask", prompt).Output()
		return err == nil && string(data) == "yes\n"
	}
	t.Setenv("HARBOR_VERIFY", "no")
	if run(question) {
		t.Fatal("unreviewed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_VERIFY", "yes")
	if run(question+"changed") || run("password") || !run(question) {
		t.Fatal("must match original key exactly")
	}
}
func TestDiscoveryScope(t *testing.T) {
	for _, os := range []string{"Debian GNU/Linux 13 (trixie)", "Ubuntu 24.04 LTS"} {
		if !ManagementOS(os) {
			t.Fatal(os)
		}
	}
	for _, os := range []string{"", "Fedora", "DebianLike", "Arch Linux"} {
		if ManagementOS(os) {
			t.Fatal(os)
		}
	}
}

func TestNewLabHost(t *testing.T) {
	if !Laboratory() || os.Getenv("HARBOR_LAB_TEST") != "1" {
		t.Skip("requires disposable lab")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	content, err := os.ReadFile(filepath.Join(os.Getenv("LIMA_HOME"), "harbor-lab-recovery", "ssh.config"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "Hostname 127.0.0.1") {
		t.Fatal("expected local fixture")
	}
	known := filepath.Join(dir, "known_hosts")
	if err = os.WriteFile(cfg, append([]byte("UserKnownHostsFile "+known+"\nGlobalKnownHostsFile /dev/null\n"), content...), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_SSH_CONFIG", cfg)
	t.Setenv("HARBOR_MODE", "")
	t.Setenv("HARBOR_DESKTOP", "1")
	c := Connection{Host: "lima-harbor-lab-recovery"}
	if _, err = ProbeSSH(t.Context(), c); !NeedsReview(err) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			questions.Range(func(k, v any) bool { Reply(k.(string), []byte("approve")); return false })
			time.Sleep(10 * time.Millisecond)
		}
	}()
	identity, err := ReviewHost(ctx, c)
	if err != nil || !ManagementOS(identity.OS) {
		t.Fatal(err, identity)
	}
	if _, err = ProbeSSH(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestDebianDiscovery(t *testing.T) {
	if !Laboratory() || os.Getenv("HARBOR_DEBIAN_TEST") != "1" {
		t.Skip("requires disposable Debian")
	}
	cfg := filepath.Join(os.Getenv("LIMA_HOME"), "debian", "ssh.config")
	content, err := os.ReadFile(cfg)
	if err != nil || !strings.Contains(string(content), "Hostname 127.0.0.1") {
		t.Fatal("expected local fixture")
	}
	t.Setenv("HARBOR_SSH_CONFIG", cfg)
	t.Setenv("HARBOR_MODE", "")
	c := Connection{Host: "lima-debian"}
	identity, err := ProbeSSH(t.Context(), c)
	if err != nil || !strings.HasPrefix(identity.OS, "Debian ") {
		t.Fatal(identity, err)
	}
	for _, test := range []struct{ script, want string }{
		{discovery, "ready"},
		{strings.Replace(discovery, "/usr/bin/python3", "/nonexistent", 1), `"basic"`},
	} {
		out, e := runSSH(t.Context(), c, cfg, test.script, "print('ready')", 10*time.Second)
		if e != nil || !strings.Contains(string(out), test.want) {
			t.Fatal("discovery", e)
		}
	}
}

func TestCancelOnlyBeforeExecution(t *testing.T) {
	ctx := Begin(t.Context(), 991, 0, "Harbor", "Test")
	done := make(chan bool, 1)
	go func() { done <- AwaitStart(ctx, time.Second) }()
	for range 100 {
		if CancelQueued(ActivityID(ctx)) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if <-done || CancelQueued(ActivityID(ctx)) || Tasks(991, 0, false)[0].State() != "cancelled" {
		t.Fatal("cancel failed")
	}
	ctx = Begin(t.Context(), 991, 0, "Harbor", "Start")
	if !AwaitStart(ctx, 0) || CancelQueued(ActivityID(ctx)) {
		t.Fatal("late cancel")
	}
	Finish(ctx, nil)
}

func TestBackgroundScansAndConcurrentActivity(t *testing.T) {
	scan := BeginScan(t.Context(), 987654, 201, "Server inventory")
	one := Begin(t.Context(), 987654, 202, "Harbor", "Deploy A")
	two := Begin(t.Context(), 987654, 203, "Harbor", "Deploy B")
	Stage(one, "Building")
	Stage(two, "Installing")
	rows := Tasks(987654, 0, true)
	if len(rows) != 3 || !rows[2].Background || rows[0].Background || rows[1].Background {
		t.Fatal(rows)
	}
	Milestone(scan, "warning", "Check access")
	Finish(one, nil)
	if active := Tasks(987654, 0, true); len(active) != 1 || active[0].Operation != 203 {
		t.Fatal(active)
	}
	Finish(two, errors.New("failed"))
	if len(Tasks(987654, 0, true)) != 0 || Tasks(987654, 201, false)[0].Next != "" {
		t.Fatal("finished tasks or retry advice leaked")
	}
}

func TestInterruptibleCommandAndReservation(t *testing.T) {
	release, ok := ReserveServer(6767)
	if !ok {
		t.Fatal("reservation")
	}
	defer release()
	if _, ok = ReserveServer(6767); ok {
		t.Fatal("duplicate reservation")
	}
	ctx := Begin(t.Context(), 6767, 6767, "Codex", "Custom SSH")
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := InterruptibleCommand(ctx, cancel)
	if !CancelQueued(ActivityID(ctx)) || run.Err() == nil || CancelQueued(ActivityID(ctx)) {
		t.Fatal("cancellation failed")
	}
	stop()
	Milestone(ctx, "unknown", "Inspect remote state")
	if len(Tasks(6767, 6767, true)) != 0 {
		t.Fatal("ended task still active")
	}
}
