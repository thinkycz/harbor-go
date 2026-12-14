package actions

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// A review may copy one exact trusted public key. Never send the Mac's host list.
type GitHost struct{ entry, fingerprint string }

func (h GitHost) Review() string {
	if h.entry == "" {
		return "\nVerify the Git host in the new website account before deployment. No trusted Ed25519 key was found on this Mac."
	}
	return "\nSet up Git host verification for the new account using the Mac’s known_hosts entry for " + strings.Fields(h.entry)[0] + " · " + h.fingerprint + ". Existing keys must match."
}

func TrustedGitHost(ctx context.Context, repo string) GitHost {
	host, _, ok := strings.Cut(strings.TrimPrefix(Repository(repo), "git@"), ":")
	if !ok {
		return GitHost{}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return GitHost{}
	}
	file := filepath.Join(home, ".ssh", "known_hosts")
	if os.Getenv("HARBOR_MODE") == "lab" {
		file = filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "known_hosts")
	}
	if st, e := os.Lstat(file); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 4<<20 {
		return GitHost{}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/bin/ssh-keygen", "-F", host, "-f", file).Output()
	if err != nil {
		return GitHost{}
	}
	var pin GitHost
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || strings.HasPrefix(fields[0], "@") {
			return GitHost{}
		}
		if fields[1] != "ssh-ed25519" || !(fields[0] == host || strings.HasPrefix(fields[0], "|1|")) {
			continue
		}
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(fields[1] + " " + fields[2]))
		if err != nil || key.Type() != ssh.KeyAlgoED25519 {
			return GitHost{}
		}
		entry := host + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
		if pin.entry != "" && pin.entry != entry {
			return GitHost{}
		}
		pin = GitHost{entry, ssh.FingerprintSHA256(key)}
	}
	return pin
}
