package main

import (
	"app/services"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func registerCodex(ctx context.Context) {
	service, err := os.Executable()
	if err != nil {
		log.Print(err)
		return
	}
	home := os.Getenv("HOME")
	for _, cli := range []string{
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"/Applications/Codex.app/Contents/Resources/codex",
		filepath.Join(home, "Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"),
		filepath.Join(home, "Applications/Codex.app/Contents/Resources/codex"),
		"/opt/homebrew/bin/codex", "/usr/local/bin/codex",
	} {
		if _, err := os.Stat(cli); err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := ensureCodex(ctx, cli, service); err != nil {
			log.Printf("Harbor MCP registration: %v", err)
		}
		return
	}
}

func ensureCodex(ctx context.Context, cli, service string) error {
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, cli, append([]string{"mcp"}, args...)...)
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"}
		return cmd
	}
	raw, err := command("list", "--json").Output()
	if err != nil {
		return err
	}
	var servers []struct {
		Name      string
		Transport struct {
			Command string
			Args    []string
		}
	}
	if err = json.Unmarshal(raw, &servers); err != nil {
		return err
	}
	for _, server := range servers {
		if server.Name != "harbor" {
			continue
		}
		t := server.Transport
		if t.Command == service && len(t.Args) == 1 && t.Args[0] == "mcp" {
			return nil
		}
		return errors.New("another integration already uses the name harbor")
	}
	return command("add", "harbor", "--", service, "mcp").Run()
}

func agentBridge(dir string) error {
	return serveMCP(context.Background(), bufio.NewScanner(os.Stdin), os.Stdout, func(request []byte) (json.RawMessage, error) {
		return forwardTool(dir, request, startHarbor)
	})
}

func startHarbor() error {
	if distribution != "production" || services.Laboratory() {
		return errors.New("Harbor laboratory is offline")
	}
	service, err := os.Executable()
	if err != nil {
		return err
	}
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(service)))
	if filepath.Ext(bundle) != ".app" || service != filepath.Join(bundle, "Contents/Resources/harbor-service") {
		return errors.New("invalid Harbor application path")
	}
	return exec.Command("/usr/bin/open", "-g", bundle, "--args", "--background").Run()
}

func forwardTool(dir string, request []byte, start func() error) (json.RawMessage, error) {
	dial := func() (net.Conn, error) {
		return net.DialTimeout("unix", filepath.Join(dir, "agent.sock"), time.Second)
	}
	conn, err := dial()
	if err != nil {
		if err := start(); err != nil {
			return nil, errors.New("Harbor could not start")
		}
		deadline := time.Now().Add(15 * time.Second)
		for err != nil {
			if time.Now().After(deadline) {
				return nil, errors.New("Harbor did not become ready")
			}
			time.Sleep(100 * time.Millisecond)
			conn, err = dial()
		}
	}
	defer conn.Close()
	key, err := os.ReadFile(filepath.Join(dir, "agent.key"))
	if err != nil {
		return nil, errors.New("Harbor connection key unavailable")
	}
	// A lost response can mean a destructive operation already ran. Never resend it.
	var response json.RawMessage
	if _, err = fmt.Fprintf(conn, "%s\n%s\n", key, request); err != nil || json.NewDecoder(conn).Decode(&response) != nil {
		return nil, errors.New("Harbor disconnected. Check Activity before retrying this operation")
	}
	return response, nil
}
