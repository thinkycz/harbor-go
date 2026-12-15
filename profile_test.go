package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileIsolation(t *testing.T) {
	base := t.TempDir()
	for _, key := range []string{"HARBOR_MODE", "HARBOR_SSH_CONFIG", "HARBOR_PORT", "HARBOR_DATA_DIR"} {
		t.Setenv(key, "")
	}
	if _, err := runtimeDirectory(base); err != nil {
		t.Fatal(err)
	}
	prod := filepath.Join(base, "Harbor")
	if err := os.Mkdir(prod, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(prod, filepath.Join(base, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Harbor", "alias/nested", "harbor", "relative"} {
		dir := filepath.Join(base, name)
		if name == "relative" {
			dir = name
		}
		t.Setenv("HARBOR_DATA_DIR", dir)
		if _, err := runtimeDirectory(base); err == nil {
			t.Fatal(name)
		}
	}
}

func TestLiveProfileRequiresExistingHarbor(t *testing.T) {
	previous := distribution
	distribution = "production"
	defer func() { distribution = previous }()
	for _, key := range []string{"HARBOR_MODE", "HARBOR_DATA_DIR", "HARBOR_PORT", "HARBOR_SSH_CONFIG"} {
		t.Setenv(key, "")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "Harbor")
	if _, err := runtimeDirectory(root); err == nil {
		t.Fatal("missing production data accepted")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.key", "harbor.sqlite"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if actual, err := runtimeDirectory(root); err != nil || actual != dir {
		t.Fatal(actual, err)
	}
	if os.Getenv("HARBOR_DATA_DIR") != dir {
		t.Fatal("live readiness cannot read desktop lifecycle intervals")
	}
	t.Setenv("HARBOR_DATA_DIR", filepath.Join(root, "Harbor Dev"))
	if _, err := runtimeDirectory(root); err == nil {
		t.Fatal("accepted profile override")
	}
	t.Setenv("HARBOR_MODE", "lab")
	if actual, err := runtimeDirectory(root); err != nil || actual == dir {
		t.Fatal("smoke isolation", err)
	}
}

func TestNewLiveProfileRequiresDesktopConsentAndAbsentDirectory(t *testing.T) {
	previous := distribution
	distribution = "production"
	defer func() { distribution = previous }()
	root := t.TempDir()
	t.Setenv("HARBOR_MODE", "production")
	t.Setenv("HARBOR_DATA_DIR", "")
	t.Setenv("HARBOR_DESKTOP", "")
	t.Setenv("HARBOR_CREATE_PROFILE", "1")
	if _, err := runtimeDirectory(root); err == nil {
		t.Fatal("non-desktop creation")
	}
	t.Setenv("HARBOR_DESKTOP", "1")
	dir, err := runtimeDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("HARBOR_DATA_DIR") != dir {
		t.Fatal("new desktop profile unavailable to readiness")
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode().Perm() != 0700 {
		t.Fatal(st, err)
	}
	if _, err = runtimeDirectory(root); err == nil {
		t.Fatal("replaced existing directory")
	}
	t.Setenv("HARBOR_CREATE_PROFILE", "")
	if _, err = runtimeDirectory(root); err == nil {
		t.Fatal("partial profile")
	}
	alias := t.TempDir()
	if err = os.Symlink(dir, filepath.Join(alias, "Harbor")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_CREATE_PROFILE", "1")
	if _, err = runtimeDirectory(alias); err == nil {
		t.Fatal("redirected profile")
	}
}
