package services

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// OpenSSH decides which host and key are in use, including aliases and jump hosts.
// The second connection must present exactly the question the owner approved.
const askHost = `#!/bin/sh
set -eu
case "$1" in
 *"Are you sure you want to continue connecting"* ) ;;
 *) exit 1 ;;
esac
if [ "$HARBOR_VERIFY" = yes ]; then
 printf '%s' "$1" | /usr/bin/cmp -s - "$HARBOR_QUESTION" || exit 1
 echo yes
else
 printf '%s' "$1" > "$HARBOR_QUESTION"
 exit 1
fi
`

var unknownHost = errors.New("Unknown host key. Test the connection in Harbor to verify its fingerprint.")

func ReviewHost(ctx context.Context, c Connection) (Identity, error) {
	if Laboratory() || os.Getenv("HARBOR_DESKTOP") != "1" {
		return Identity{}, unknownHost
	}
	args, err := sshOptions(ctx, c, os.Getenv("HARBOR_SSH_CONFIG"))
	if err != nil {
		return Identity{}, err
	}
	dir, err := os.MkdirTemp("", "harbor-host-")
	if err != nil {
		return Identity{}, unknownHost
	}
	defer os.RemoveAll(dir)
	script, question := filepath.Join(dir, "ask"), filepath.Join(dir, "question")
	if os.WriteFile(script, []byte(askHost), 0700) != nil {
		return Identity{}, unknownHost
	}
	check := func(mode string) error {
		child, cancel := context.WithTimeout(ctx, 16*time.Second)
		defer cancel()
		options := []string{"-oStrictHostKeyChecking=ask", "-oBatchMode=no", "-oFingerprintHash=sha256", "-oNumberOfPasswordPrompts=0"}
		options = append(options, args...)
		cmd := exec.CommandContext(child, "ssh", append(options, "--", c.Host, "true")...)
		cmd.Env = append(os.Environ(), "SSH_ASKPASS="+script, "SSH_ASKPASS_REQUIRE=force", "HARBOR_QUESTION="+question, "HARBOR_VERIFY="+mode)
		return cmd.Run()
	}
	if check("no") == nil {
		return ProbeSSH(ctx, c)
	}
	b, err := os.ReadFile(question)
	if err != nil || !validQuestion(string(b)) {
		return Identity{}, unknownHost
	}
	if _, err = Dialog(ctx, "Trust SSH host "+c.Host+"?", "Compare this fingerprint with the provider console before approving. OpenSSH will remember it for future connections.\n\n"+string(b), "approve"); err != nil {
		return Identity{}, errors.New("Host verification cancelled.")
	}
	_ = check("yes")
	return ProbeSSH(ctx, c)
}
func validQuestion(s string) bool {
	return len(s) < 4096 && strings.HasPrefix(s, "The authenticity of host ") && strings.Contains(s, "Are you sure you want to continue connecting") && regexp.MustCompile(`key fingerprint is:? SHA256:[A-Za-z0-9+/]{43}\.?\n`).MatchString(s)
}
func NeedsReview(err error) bool { return errors.Is(err, unknownHost) }
