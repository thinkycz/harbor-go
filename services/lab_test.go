package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaboratoryBoundary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HARBOR_DATA_DIR", dir)
	t.Setenv("HARBOR_MODE", "lab")
	for name, data := range map[string]string{"lab.json": `{"harbor-lab-one":{"user":"tester","port":24000,"http":{"app.test:80":18081}}}`, "identity": "", "known_hosts": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []Connection{{Host: "example.org"}, {Host: "127.0.0.1"}, {Host: "harbor-lab-one", Username: "root"}, {Host: "harbor-lab-one", KeyPath: "other"}, {Host: "harbor-lab-one", Port: 2222}} {
		if _, err := sshOptions(context.Background(), c, ""); err == nil {
			t.Fatal(c)
		}
	}
	args, err := sshOptions(context.Background(), Connection{Host: "harbor-lab-one"}, "")
	if err != nil || !strings.Contains(strings.Join(args, " "), "-oHostName=127.0.0.1") {
		t.Fatal(args, err)
	}
	if _, err := LabAddress("app.test", "443"); err == nil {
		t.Fatal("unregistered port")
	}
	if addr, err := LabAddress("app.test", "80"); err != nil || addr != "127.0.0.1:18081" {
		t.Fatal(addr, err)
	}
}
func TestDisposableUbuntu(t *testing.T) {
	if os.Getenv("HARBOR_LAB_TEST") != "1" || !Laboratory() {
		t.Skip("requires disposable laboratory")
	}
	for _, role := range []string{"primary", "secondary", "recovery"} {
		id, err := ProbeSSH(context.Background(), Connection{Host: "harbor-lab-" + role})
		if err != nil || !strings.Contains(id.OS, "Ubuntu") || !id.Sudo {
			t.Fatal(role, id, err)
		}
	}
}
