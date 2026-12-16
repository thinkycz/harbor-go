package feature_test

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"bytes"
	"crypto/rand"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
)

func TestSessionIsReadOnly(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "alias", RemoteUser: "owner", KeyPath: "hidden-key-path", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	c.GetJSON("/servers/1/sudo-session").AssertOK().AssertHeaderContains("Cache-Control", "no-store").AssertSee("locked").AssertDontSee("hidden-key-path")
	c.PostJSON("/servers/1/sudo-session", map[string]string{"password": "invalid"}).AssertStatus(405)
	c.GetJSON("/servers/2/sudo-session").AssertStatus(404)
}

func TestBootstrapTrustTarget(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "alias", RemoteUser: "root", Username: "root", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	target := s
	target.RemoteUser, target.Username = "harboradmin", "harboradmin"
	c.GetJSON("/servers/1/sudo-session").AssertOK().AssertSee(services.SessionScope(s)).AssertSee(services.SessionScope(target))
	s.RemoteUser, s.Username = "operator", "operator"
	if err := model.Save(ctx, &s); err != nil {
		t.Fatal(err)
	}
	c.GetJSON("/servers/1/sudo-session").AssertOK().AssertDontSee(services.SessionScope(target))
}

func TestUbuntuWebsiteSession(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_SESSION_TEST") == "" {
		t.Skip("requires disposable password fixture")
	}
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "Website fixture", Host: "harbor-lab-password", RemoteUser: "harborprompt", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	password, err := os.ReadFile(os.Getenv("HARBOR_SESSION_TEST"))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(password)
	session := services.From(ctx).Administrator
	defer session.Lock()
	if err := session.Unlock(ctx, s, bytes.TrimSpace(password)); err != nil {
		t.Fatal(err)
	}
	owner := "web" + strings.ToLower(rand.Text()[:10])
	spec := models.Plan{ServerID: s.ID, Name: owner, Domain: owner + ".test", Kind: "Static site", Root: "/var/www/" + owner + "/site", Owner: owner, Repo: "git@localhost:demo/site.git", Branch: "main", Instances: 1}
	run := func(phase string, id int64, want bool) actions.Preparation {
		t.Helper()
		res, err := actions.Provision(ctx, s, spec, id, phase)
		if err != nil || res.OK != want {
			t.Fatal(phase, res.Message, err)
		}
		return res
	}
	run("check", 0, true)
	id := run("prepare", 0, true).ID
	if !strings.Contains(run("finish", id, false).Message, "repository access") {
		t.Fatal("missing host trust accepted")
	}
	// Install the guest's own host key and restrict its throwaway deploy key to this repository.
	fixture := `from pathlib import Path
import pwd,os,socket
assert socket.gethostname()=='lima-harbor-lab-secondary'
owner='` + owner + `'
user=pwd.getpwnam(owner)
ssh=Path('/home',owner,'.ssh')
hosts=ssh/'known_hosts'
with hosts.open('x') as out:
    out.write('localhost '+Path('/etc/ssh/ssh_host_ed25519_key.pub').read_text())
os.chown(hosts,user.pw_uid,user.pw_gid)
with open('/home/git/.ssh/authorized_keys','a') as out:
    out.write('restrict,command="git-upload-pack /home/git/demo/site.git" '+(ssh/'id_ed25519.pub').read_text())
`
	if _, err := session.Run(ctx, s, []byte(fixture), nil); err != nil {
		t.Fatal(err)
	}
	run("finish", id, true)
	run("check", 0, false)
	for range 40 {
		if err := actions.Deployments(ctx); err != nil {
			t.Fatal(err)
		}
		d, err := model.Find[models.Deployment](ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if d.Status == "success" {
			out, err := services.From(ctx).Remote(ctx, s, `import subprocess
print(subprocess.check_output(["curl","-fsS","-H","Host: "+args["host"],"http://127.0.0.1/"],text=True).strip())`, map[string]string{"host": spec.Domain})
			if err != nil || strings.TrimSpace(string(out)) != "website-fixture" {
				t.Fatal("HTTP check failed", err)
			}
			p, err := model.Find[models.Project](ctx, d.ProjectID)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := actions.DeleteProject(ctx, p, actions.Deletion{Action: "preview"})
			if err != nil || !preview.OK {
				t.Fatal(preview.Message, err)
			}
			removal := actions.Deletion{Action: "delete", Confirm: p.Name, Revision: strings.Repeat("0", 64)}
			if r, err := actions.DeleteProject(ctx, p, removal); err != nil || r.OK || !strings.Contains(r.Message, "Plan changed") {
				t.Fatal("stale removal", r.Message, err)
			}
			removal.Revision = preview.Revision
			if r, err := actions.DeleteProject(ctx, p, removal); err != nil || !r.OK {
				t.Fatal("retirement", r.Message, err)
			}
			verify := `from pathlib import Path
archive=Path("/var/lib/harbor/projects/` + p.Settings.V["provision"] + `/retired")
assert (archive/"site.conf").is_file()
assert (archive/"files/releases/` + path.Base(d.Candidate) + `/index.html").read_text().strip()=="website-fixture"
assert not Path("/etc/nginx/sites-enabled/` + spec.Domain + `").is_symlink()
`
			if _, err := session.Run(ctx, s, []byte(verify), nil); err != nil {
				t.Fatal("archive", err)
			}
			session.LockServer(models.Server{ID: 99})
			if session.Status(s) != "unlocked" {
				t.Fatal("wrong session locked")
			}
			session.LockServer(s)
			if session.Status(s) != "locked" {
				t.Fatal("server lock failed")
			}
			return
		}
		if d.Status == "failed" || d.Status == "unknown" {
			op, _ := model.Find[models.Operation](ctx, d.OperationID)
			t.Fatal(d.Status, op.Summary)
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("deployment timed out")
}

func TestUbuntuInventorySession(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_SESSION_TEST") == "" || os.Getenv("HARBOR_CATALOG_TEST") != "1" {
		t.Skip("requires disposable MySQL and PostgreSQL guest")
	}
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "Catalog fixture", Host: "harbor-lab-password", RemoteUser: "harborprompt", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	session := services.From(ctx).Administrator
	defer session.Lock()
	observe := func(kind string) models.Observation {
		t.Helper()
		r, err := model.Query[models.Observation]().WhereEq("kind", kind).First(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	n := 0
	scan := func(want string) {
		t.Helper()
		n++
		c.Post("/servers/1/scans", nil).AssertRedirect("/operations/" + strconv.Itoa(n))
		c.Tick("scans")
		for _, key := range []string{"rootCron", "mysql", "postgresql"} {
			r := observe(key)
			if r.Issue != want {
				t.Fatalf("%s: got %q want %q", key, r.Issue, want)
			}
		}
	}
	scan("Requires sudo")
	password, err := os.ReadFile(os.Getenv("HARBOR_SESSION_TEST"))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(password)
	if err := session.Unlock(ctx, s, bytes.TrimSpace(password)); err != nil {
		t.Fatal(err)
	}
	scan("")
	helper := false
	for _, row := range observe("diagnostics").Items.V {
		if row["name"] == "Management helper" {
			helper = row["state"] == "Interactive only" && row["remedy"] == ""
		}
	}
	if !helper || session.Status(s) != "unlocked" {
		t.Fatal("unlocked session and unattended access were conflated")
	}
	verified := observe("mysql")
	if verified.CheckedAt == nil || len(verified.Items.V) == 0 || len(observe("postgresql").Items.V) == 0 || observe("rootCron").CheckedAt == nil {
		t.Fatal("missing verified data")
	}
	checks := 0
	for _, row := range observe("diagnostics").Items.V {
		switch row["name"] {
		case "Root crontab", "mysql", "postgresql":
			if row["state"] != "Healthy" || row["remedy"] != "" {
				t.Fatal("stale diagnostic", row["name"])
			}
			checks++
		}
	}
	if checks != 3 {
		t.Fatal("incomplete diagnostics")
	}
	session.Lock()
	scan("Requires sudo")
	cached := observe("mysql")
	if cached.CheckedAt == nil || !verified.CheckedAt.Equal(*cached.CheckedAt) || len(cached.Items.V) != len(verified.Items.V) {
		t.Fatal("lost verified data")
	}
}
