package models

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApprovalBindsSSHTrust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HARBOR_MODE", "")
	t.Setenv("HARBOR_SSH_CONFIG", "")
	dir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := Server{Host: "fixture", RemoteUser: "owner"}
	stable := ConnectionDigest(s, Project{}, "sudo")
	for _, file := range []string{"known_hosts", "config"} {
		before := PlanDigest(s, Project{}, "install")
		if err := os.WriteFile(filepath.Join(dir, file), []byte("updated"), 0600); err != nil {
			t.Fatal(err)
		}
		if before == PlanDigest(s, Project{}, "install") || stable != ConnectionDigest(s, Project{}, "sudo") {
			t.Fatal(file)
		}
	}
}
