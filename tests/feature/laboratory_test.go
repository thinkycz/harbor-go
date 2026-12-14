package feature_test

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestUbuntuReleaseRecovery(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_LAB_TEST") != "1" {
		t.Skip("requires scripts/fixture.sh")
	}
	c := tests.New(t)
	ctx := c.Context()
	const root = "/srv/harbor-lab"
	const alias = "harbor-lab-primary"
	id, err := services.ProbeSSH(ctx, services.Connection{Host: alias})
	if err != nil {
		t.Fatal(err)
	}
	s := models.Server{Name: "Disposable", Host: alias, RemoteUser: id.User, CheckedAt: date.Now(ctx)}
	if err = model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	admin := services.From(ctx).Administrator
	if err := admin.Unlock(ctx, s, []byte("disposable-nopasswd")); err != nil {
		t.Fatal(err)
	}
	defer admin.Lock()
	p := models.Project{Name: "fixture", ServerID: s.ID, Kind: "Static site", Domain: "app.test", Owner: id.User, Root: root, Repo: root + "/source", Branch: "main",
		Links: db.NewJSON(map[string]string{"nginx:app.test": "exclusive"}), Settings: db.NewJSON(models.Resource{"current": root + "/releases/initial", "workflow": "static-release", "trigger": "none"})}
	if err = model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	run := func(rollback bool, want string) {
		t.Helper()
		p, err = model.Find[models.Project](ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		var nonce [16]byte
		rand.Read(nonce[:])
		token := hex.EncodeToString(nonce[:])
		req := map[string]any{"token": token, "confirm": true, "scheme": "http", "health": "/", "instances": 1}
		if want == "failed" || rollback {
			target := ""
			if rollback {
				target = root + "/releases/initial"
			}
			c.PostJSON("/projects/1/deploy-now", map[string]any{"rollback": rollback, "target": target}).AssertOK().AssertJSONPath("message", "")
			latest, e := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
			if e != nil || latest.Status != "queued" {
				t.Fatal(e, latest.Status)
			}
			token = latest.RequestID
		} else {
			rev, e := actions.Inspect(ctx, p, "revision")
			if e != nil {
				t.Fatal(e)
			}
			req["reviewedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
			req["expectedRevision"] = rev
			c.PostJSON("/projects/1/deployment-previews", req).AssertOK().AssertSee(rev)
			c.PostJSON("/projects/1/deployments", req).AssertInertia("Operation")
		}
		for range 35 {
			if err := actions.Deployments(ctx); err != nil {
				t.Fatal(err)
			}
			d, err := model.Query[models.Deployment]().WhereEq("request_id", token).First(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if d.Status == "success" || d.Status == "failed" {
				op, err := model.Find[models.Operation](ctx, d.OperationID)
				if err != nil || d.Status != want || want == "failed" && !strings.Contains(op.Summary, "restored and verified") {
					t.Fatal(d.Status, op.Summary, err)
				}
				t.Log(op.Summary)
				return
			}
			time.Sleep(400 * time.Millisecond)
		}
		t.Fatal("remote deployment timed out")
	}
	run(false, "success")
	c.Get("/projects/1/checks?source=releases").AssertOK().AssertSee("Live · harbor-").AssertSee("Retained · initial")
	run(true, "success")
	c.Get("/projects/1/checks?source=releases").AssertOK().AssertSee("Live · initial")
	remote := services.From(ctx).Remote
	const change = `import subprocess
def git(*args):
 subprocess.run(['git','-C','/srv/harbor-lab/source',*args],check=True,capture_output=True)
if args['broken']:
 git("rm","index.html")
 git("-c","user.email=lab@example.test","-c","user.name=Lab","commit","-m","Missing index")
else:
 git("-c","user.email=lab@example.test","-c","user.name=Lab","revert","--no-edit","HEAD")
`
	if _, err := remote(ctx, s, change, map[string]bool{"broken": true}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := remote(ctx, s, change, map[string]bool{"broken": false}); err != nil {
			t.Error(err)
		}
	}()
	run(false, "failed")
	out, err := remote(ctx, s, `import pathlib
print(pathlib.Path('/srv/harbor-lab/current/index.html').read_text().strip())`, nil)
	if err != nil || strings.TrimSpace(string(out)) != "original" {
		t.Fatal(string(out), err)
	}
}
