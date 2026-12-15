package settings

import (
	"app/services"
	"bytes"
	"context"
	"encoding/json"
	"go.laravel.com/web"
	"os"
	"os/exec"
	"time"
)

func Connect(r *web.Request) *web.Response {
	if os.Getenv("HARBOR_DESKTOP") != "1" || services.Laboratory() {
		return web.Abort(403)
	}
	path, err := os.Executable()
	if err != nil {
		return web.Abort(500)
	}
	if _, err = services.Dialog(r, "Connect Codex", "Register the local Harbor integration for your macOS account? Codex can inspect website status. Trusted servers allow automatic root commands, destructive changes and filtered output sharing.", "approve"); err != nil {
		return web.Abort(422)
	}
	ctx, cancel := context.WithTimeout(r, 15*time.Second)
	defer cancel()
	cli := "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"
	if _, err = os.Stat(cli); err != nil {
		cli = "/opt/homebrew/bin/codex"
	}
	test := exec.CommandContext(ctx, path, "mcp")
	test.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin"}
	test.Stdin = bytes.NewBufferString("{\"id\":1,\"jsonrpc\":\"2.0\",\"method\":\"tools/list\"}\n")
	raw, err := test.Output()
	if err != nil || !json.Valid(raw) || !bytes.Contains(raw, []byte("plan_deployment")) {
		return web.Abort(503)
	}
	if old, e := exec.CommandContext(ctx, cli, "mcp", "get", "harbor", "--json").Output(); e == nil && !bytes.Contains(old, []byte(path)) {
		return web.Abort(409)
	}
	if exec.CommandContext(ctx, cli, "mcp", "add", "harbor", "--", path, "mcp").Run() != nil {
		return web.Abort(503)
	}
	return web.JSON(map[string]bool{"ok": true})
}
