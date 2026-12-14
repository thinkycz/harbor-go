package feature_test

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"crypto/rand"
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreshSetupStatus(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "alias", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/servers/%d/server-provisions", s.ID)
	c.Get(path).AssertStatus(200)
	c.PostJSON(path, map[string]string{"timezone": "../unsafe"}).AssertSee("timezone")
}

func TestDisposableFreshServer(t *testing.T) {
	if os.Getenv("HARBOR_FRESH_VM") != "1" {
		t.Skip("requires disposable harbor-bootstrap Lima VM")
	}
	home := os.Getenv("LIMA_HOME")
	if !strings.HasPrefix(home, "/tmp/harbor-check.") || filepath.Clean(home) != home || filepath.Base(home) != "vms" {
		t.Fatal("expected isolated fixture")
	}
	config := filepath.Join(home, "harbor-bootstrap", "ssh.config")
	t.Setenv("HARBOR_SSH_CONFIG", config)
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "test", Host: "lima-harbor-bootstrap", OS: "Ubuntu 24.04", RemoteUser: "root", Username: "root", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p, err := actions.PlanSetup(ctx, s, "", "UTC")
	if err != nil || p.Software != "bootstrap" {
		t.Fatal(p, err)
	}
	secret := rand.Text()
	script, err := os.ReadFile("../../services/fresh.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ssh", "-F", config, "-oControlPath=none", "-oControlMaster=no", "-l", "root", s.Host, "sh -c '"+strings.ReplaceAll(string(script), "'", "'\\''")+"' harbor root")
	cmd.Stdin = strings.NewReader("harboradmin:" + secret + "\n")
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("bootstrap %v %s", e, out)
	}
	s.Username = "harboradmin"
	s.RemoteUser = s.Username
	if err = model.Save(ctx, &s); err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	defer admin.Lock()
	if err = admin.Unlock(ctx, s, []byte(secret)); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"refresh", "base", "reboot"} {
		plan, e := actions.PlanSetup(ctx, s, "", "UTC")
		if e != nil && stage == "reboot" && strings.Contains(e.Error(), "already complete") {
			break
		}
		if e != nil || plan.Software != stage {
			t.Fatal(stage, e)
		}
		t.Log("reviewed", stage)
		msg, e := actions.ApplySetup(ctx, s, plan)
		if e != nil {
			t.Fatal(msg, e)
		}
		t.Log(msg)
		if _, err := actions.ApplySetup(ctx, s, plan); err == nil || !strings.Contains(err.Error(), "Another setup ran") {
			t.Fatal("Stale setup review", err)
		}
	}
	history, e := actions.ServerHistory(ctx, s.ID)
	if e != nil || len(history) < 2 || history[0].Status != "success" {
		t.Fatal(e)
	}
}
