package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexAcrossDesktopRestarts(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "harbor-mcp-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	starts := 0
	var stop func()
	start := func() error {
		starts++
		var err error
		stop, err = agentListener(t.Context(), dir)
		return err
	}
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	const requests = `{"id":1,"method":"initialize"}
{"id":2,"method":"tools/list"}
{"id":3,"method":"tools/call","params":{"name":"list_capabilities","arguments":{}}}
{"id":4,"method":"tools/call","params":{"name":"list_capabilities","arguments":{}}}
{"id":5,"method":"tools/call","params":{"name":"list_capabilities","arguments":{}}}
`
	var out bytes.Buffer
	calls := 0
	err = serveMCP(t.Context(), bufio.NewScanner(strings.NewReader(requests)), &out, func(req []byte) (json.RawMessage, error) {
		calls++
		if calls == 3 {
			stop()
			stop = nil
		}
		return forwardTool(dir, req, start)
	})
	if err != nil || starts != 2 || calls != 3 {
		t.Fatal(err, starts, calls)
	}
	dec := json.NewDecoder(&out)
	for id := 1; id <= 5; id++ {
		var reply struct {
			ID     int
			Result json.RawMessage
		}
		if err := dec.Decode(&reply); err != nil || reply.ID != id || len(reply.Result) == 0 {
			t.Fatal(id, err)
		}
		if id >= 2 && !bytes.Contains(reply.Result, []byte("plan_deployment")) {
			t.Fatalf("missing tools in response %d", id)
		}
	}
}

func TestCodexLostReplyDoesNotRestartOrReplay(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "harbor-mcp-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "agent.key"), []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(dir, "agent.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		c, e := listener.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		scan := bufio.NewScanner(c)
		scan.Scan()
		scan.Scan()
		listener.Close()
	}()
	_, err = forwardTool(dir, []byte(`{"id":1,"method":"tools/call"}`), func() error { t.Fatal("unexpected restart"); return nil })
	if err == nil || !strings.Contains(err.Error(), "Activity") {
		t.Fatal(err)
	}
}

func TestCodexRegistration(t *testing.T) {
	cli, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("Codex CLI unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".codex", "config.toml")
	const service = "/Applications/Harbor.app/Contents/Resources/harbor-service"
	if err = ensureCodex(t.Context(), cli, service); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(before, []byte(service)) {
		t.Fatal("missing registration", err)
	}
	if err = ensureCodex(t.Context(), cli, service); err != nil {
		t.Fatal(err)
	}
	if ensureCodex(t.Context(), cli, "/other") == nil {
		t.Fatal("name conflict ignored")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("registration changed", err)
	}
}
