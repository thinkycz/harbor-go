package services

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Connection struct {
	Host, Username, KeyPath string
	Port                    int
}

type Identity struct {
	User string
	OS   string
	Sudo bool
}

const probe = `set -e
[ "$(uname -s)" = Linux ] || exit 2
PRETTY_NAME=$(sed -n 's/^PRETTY_NAME=//p' /etc/os-release 2>/dev/null | tr -d '"' | head -1)
PRETTY_NAME=${PRETTY_NAME:-Linux}
printf 'harbor:%s\n%s\n' "$(id -un)" "$PRETTY_NAME"
if sudo -n -l >/dev/null 2>&1; then echo available; else echo limited; fi`

func ProbeSSH(ctx context.Context, c Connection) (Identity, error) {
	return probeSSH(ctx, c, os.Getenv("HARBOR_SSH_CONFIG"))
}

func probeSSH(ctx context.Context, c Connection, configFile string) (Identity, error) {
	output, err := runSSH(ctx, c, configFile, probe, "", 15*time.Second)
	if err != nil {
		return Identity{}, err
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 3 {
		return Identity{}, errors.New("Could not verify the remote Linux identity.")
	}
	lines = lines[len(lines)-3:]
	name, ok := strings.CutPrefix(lines[0], "harbor:")
	if !ok || name == "" || lines[1] == "" || (lines[2] != "limited" && lines[2] != "available") {
		return Identity{}, errors.New("Unexpected response from the server.")
	}
	return Identity{name, lines[1], lines[2] == "available"}, nil
}

func sshFailure(message string) error {
	switch {
	case strings.Contains(message, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return errors.New("Host key changed. Verify the fingerprint independently before reconnecting.")
	case strings.Contains(message, "Host key verification failed"):
		return unknownHost
	case strings.Contains(message, "Permission denied"):
		if os.Getenv("SSH_AUTH_SOCK") == "" {
			return errors.New("Access denied. Start your SSH agent or check the selected key and user.")
		}
		return errors.New("Access denied. Check your username, agent or key file.")
	case strings.Contains(message, "timed out"):
		return errors.New("Connection timed out. Check the host and port.")
	case strings.Contains(message, "Could not resolve"):
		return errors.New("Cannot resolve this hostname or SSH alias.")
	case strings.Contains(message, "Connection refused"):
		return errors.New("Connection refused. Check the SSH port.")
	}
	return errors.New("SSH check failed. Verify the connection and Linux permissions.")
}

func runSSH(ctx context.Context, c Connection, configFile, command, input string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args, err := sshOptions(ctx, c, configFile)
	if err != nil {
		return nil, err
	}
	args = append(args, "--", c.Host, command)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil {
			return nil, errors.New("Connection timed out. Check the host and port.")
		}
		if errors.As(err, &exit) {
			return nil, sshFailure(string(exit.Stderr))
		}
		return nil, errors.New("Cannot start OpenSSH. Check that ssh is installed.")
	}
	return output, nil
}

func sshOptions(ctx context.Context, c Connection, configFile string) ([]string, error) {
	args := []string{
		"-T",
		"-oBatchMode=yes",
		"-oStrictHostKeyChecking=yes",
		"-oUpdateHostKeys=no",
		"-oConnectTimeout=8",
		"-oConnectionAttempts=1",
		"-oClearAllForwardings=yes",
		"-oForwardAgent=no",
		"-oPermitLocalCommand=no",
		"-oControlPath=none",
		"-oControlMaster=no",
		"-oRemoteCommand=none",
		"-oPreferredAuthentications=publickey",
	}
	if Laboratory() {
		lab, e := labSSH(c)
		if e != nil {
			return nil, e
		}
		return append(args, lab...), nil
	}
	if configFile != "" {
		args = append(args, "-F", configFile)
	}
	if c.Port != 0 {
		args = append(args, "-p", strconv.Itoa(c.Port))
	}
	if c.KeyPath != "" {
		path := c.KeyPath
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, errors.New("Cannot locate your home directory.")
			}
			path = filepath.Join(home, path[2:])
		}
		if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n%$") {
			return nil, errors.New("Use an absolute key path or a path starting with ~/.")
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("Private key file unavailable. Check the path.")
		}
		args = append(args, "-oIdentitiesOnly=yes", "-oIdentityAgent=none", "-i", path)
	}
	if c.Username != "" {
		args = append(args, "-l", c.Username)
	}
	return args, nil
}

func ManagementOS(osName string)bool{
 return osName=="Ubuntu"||strings.HasPrefix(osName,"Ubuntu ")||osName=="Debian"||strings.HasPrefix(osName,"Debian ")
}
