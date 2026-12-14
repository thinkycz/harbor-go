package actions

import (
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustedGitHost(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HARBOR_DATA_DIR", dir)
	t.Setenv("HARBOR_MODE", "lab")
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(pub)
	entry := "gitlab.example.com " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	const repo = "git@gitlab.example.com:group/team/app.git"
	for _, extra := range []string{"", "@revoked " + entry, "*.example.com " + strings.SplitN(entry, " ", 2)[1]} {
		content := entry + " private comment\n" + extra + "\n"
		if strings.HasPrefix(extra, "*") {
			content = extra + "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		pin := TrustedGitHost(t.Context(), repo)
		if extra == "" && (pin.entry != entry || !strings.Contains(pin.Review(), ssh.FingerprintSHA256(key))) || extra != "" && pin.entry != "" {
			t.Fatal(pin)
		}
		if other := TrustedGitHost(t.Context(), "git@gitlab.com:a/b"); other.entry != "" {
			t.Fatal(other)
		}
	}
}
