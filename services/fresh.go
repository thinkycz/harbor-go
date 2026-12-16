package services

import (
	"app/models"
	"context"
	_ "embed"
	"errors"
	"os"
	"strings"
	"time"
)

//go:embed fresh.sh
var freshScript string

func serverConn(s models.Server) Connection {
	return Connection{Host: s.Host, Port: s.Port, Username: s.RemoteUser, KeyPath: s.KeyPath}
}
func freshCommand(mode string) string {
	return "sh -c '" + strings.ReplaceAll(freshScript, "'", "'\\''") + "' harbor " + mode
}

type HostReadiness struct {
	HostKeys, Distribution, Version, Arch, Port, Boot, Disk, Memory string
	Bootstrap                                                       bool
}

func FreshProbe(ctx context.Context, s models.Server) (HostReadiness, error) {
	return hostProbe(ctx, s, "probe")
}

func SoftwareProbe(ctx context.Context, s models.Server) (HostReadiness, error) {
	return hostProbe(ctx, s, "software")
}

func hostProbe(ctx context.Context, s models.Server, mode string) (HostReadiness, error) {
	out, err := runSSH(ctx, serverConn(s), os.Getenv("HARBOR_SSH_CONFIG"), freshCommand(mode), "", 20*time.Second)
	f := strings.Fields(string(out))
	if len(f) == 1 {
		switch f[0] {
		case "unsupported":
			return HostReadiness{}, errors.New("Unsupported operating system for this operation. Check the Ubuntu or Debian release.")
		case "architecture":
			return HostReadiness{}, errors.New("Unsupported processor. Use amd64 or arm64.")
		case "needadmin":
			return HostReadiness{}, errors.New("Software installation requires an existing non-root administrator with Python 3 and sudo.")
		}
	}
	if len(f) == 1 && f[0] == "occupied" {
		return HostReadiness{}, errors.New("Existing workloads detected. Use Connect an existing server.")
	}
	if err != nil || len(f) != 10 || len(f[0]) != 64 || f[4] != s.RemoteUser {
		return HostReadiness{}, errors.New("Could not verify the saved SSH account, host keys and connection. Check SSH access.")
	}
	if f[9] == "needroot" {
		return HostReadiness{}, errors.New("This administrator has no sudo. Connect as root for the initial bootstrap.")
	}
	keys := f[0]
	f = f[1:]
	return HostReadiness{HostKeys: keys, Distribution: f[0], Version: f[1], Arch: f[2], Port: f[4], Boot: f[5], Disk: f[6], Memory: f[7], Bootstrap: f[8] == "bootstrap"}, nil
}

func Bootstrap(ctx context.Context, s models.Server) (models.Server, error) {
	root := s.RemoteUser == "root"
	title := "Administrator password for " + s.Name
	if root {
		title = "Set a new sudo password for harboradmin on " + s.Name
	}
	var secret []byte
	var err error
	admin := From(ctx).Administrator
	source := SessionScope(s)
	trusted := admin.Trust(s) == "trusted"
	if trusted {
		secret, err = Dialog(ctx, source, "", "credential")
	} else {
		secret, err = Dialog(ctx, title, "Enter privately to prepare Python and sudo.", "secret")
	}
	if err != nil {
		return s, err
	}
	defer clear(secret)
	if strings.ContainsAny(string(secret), "\r\n\x00:") || len(secret) > 1024 || root && len(secret) < 12 {
		return s, errors.New("Check password format and length")
	}
	if trusted && (admin.Trust(s) != "trusted" || SessionScope(s) != source) {
		return s, ErrLocked
	}
	cmd := "sudo -k -S -p '' env SSH_CONNECTION=\"$SSH_CONNECTION\" " + freshCommand("user")
	input := string(secret) + "\n"
	if root {
		cmd = freshCommand("root")
		input = "harboradmin:" + input
	}
	_, err = runSSH(ctx, serverConn(s), os.Getenv("HARBOR_SSH_CONFIG"), cmd, input, 10*time.Minute)
	if err != nil {
		return s, errors.New("Bootstrap unconfirmed. Check workloads, package state and account access before resuming")
	}
	if root {
		s.RemoteUser = "harboradmin"
		s.Username = s.RemoteUser
	}
	if _, err = FreshProbe(ctx, s); err != nil {
		return s, err
	}
	if err = admin.Unlock(ctx, s, secret); err != nil {
		return s, err
	}
	if root && trusted {
		if _, err = Dialog(ctx, source, SessionScope(s), "bootstrapVerified"); err != nil {
			admin.Disconnect(s)
			return s, errors.New("Administrator verified but trust transfer failed. Check Keychain access before resuming")
		}
	}
	return s, nil
}

func VerifyBoot(ctx context.Context, s models.Server) error {
	_, err := runSSH(ctx, serverConn(s), os.Getenv("HARBOR_SSH_CONFIG"), `set -eu
for unit in nginx cron certbot.timer apt-daily-upgrade.timer harbor-monitor.timer; do
    systemctl is-active --quiet "$unit"
done
test -z "$(dpkg --audit)"
curl --noproxy '*' --max-time 5 -fsS -o /dev/null http://127.0.0.1/`, "", 15*time.Second)
	return err
}
