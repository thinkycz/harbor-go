package actions

import (
	"app/models"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGitOrigins(t *testing.T) {
	for _, host := range []string{"gitlab.com", "gitlab.company.com", "github.com", "git.local"} {
		path := "group/team/app.git"
		ssh := "git@" + host + ":" + path
		for _, origin := range []string{"https://" + host + "/" + path, ssh, "ssh://git@" + host + "/" + path} {
			if Repository(origin) != ssh || !SameRepository(origin, strings.TrimSuffix(ssh, ".git")) {
				t.Fatal(origin)
			}
		}
	}
	for _, raw := range []string{"https://key@host/group/repo", "git@host:org/../repo", "git@host:group//repo", "ssh://root@host/group/repo", "git@.host:org/repo", "git@host:org/repo#ref", "git@host:org/app;id", "git@host:org/.git", "git@host:org/./repo", "git@host:org/-option"} {
		if Repository(raw) != "" || SameRepository(raw, raw) {
			t.Fatal(raw)
		}
	}
}
func TestStagingCheckout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "Developer", "web")
	write := func(name, value string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for file, value := range map[string]string{
		".git/config": "[remote \"origin\"]\n url = https://gitlab.com/group/team/web.git\n", ".git/HEAD": "ref: refs/heads/main", ".git/refs/heads/main": strings.Repeat("a", 40),
		"artisan": "php", "composer.json": `{"require":{"laravel/framework":"*","php":"^8.3","ext-gd":"*"}}`,
		"package.json": `{"packageManager":"pnpm@10.0.0","engines":{"node":">=22"}}`, "pnpm-lock.yaml": "lockfileVersion: 9", ".nvmrc": "v22",
		".env.staging.example": "PAYMENT_KEY=\nPAYMENT_SECRET=sensitive\nAPP_KEY=\nBAD=$(id)\n", "harbor.yaml": "version: 1\nenvironment: staging\nmeilisearch: true\n",
	} {
		write(file, value)
	}
	d, err := Detect(root, 1, "web.test")
	if err != nil || !ValidSite(d.Spec) || d.Spec.Node != "22" || d.Spec.PHP != "8.3" || d.Provider != "GitLab" || d.Spec.PackageManager != "pnpm" || !d.Spec.Mailpit || !d.Spec.Meilisearch || strings.Join(d.MissingKeys, ",") != "PAYMENT_KEY" {
		t.Fatal(d, err)
	}
	p, cfg := newProject(d.Spec)
	if !strings.Contains(cfg["build"], "pnpm install --frozen-lockfile") || p.Links.V["managed:harbor-web-mailpit.service"] != "exclusive" {
		t.Fatal(cfg)
	}
	write("yarn.lock", "bad")
	if _, err = Detect(root, 1, "web.test"); err == nil {
		t.Fatal("conflicting package managers")
	}
	write("yarn.lock", "")
	write("harbor.yaml", "version: 1\nenvironment: production\nmailpit: true")
	if _, err = Detect(root, 1, "web.test"); err == nil {
		t.Fatal("production mailpit")
	}
}
func TestServiceRestrictions(t *testing.T) {
	for _, spec := range []models.Plan{{Environment: "staging", Kind: "Static site", Mailpit: true}, {Environment: "production", Meilisearch: true}, {PackageManager: "npm; id"}, {Node: "22/../bin"}, {Environment: "development", Kind: "Laravel PHP", Database: false}} {
		if validRuntime(spec) {
			t.Fatal(spec)
		}
	}
	p, _ := newProject(models.Plan{Owner: "example", Meilisearch: true, Mailpit: true})
	p.Settings.V["provision"] = strings.Repeat("a", 32)
	for _, v := range []struct {
		name, action, class string
		ok                  bool
	}{{"mailpit", "clear", "", true}, {"meilisearch", "clear", "", false}, {"meilisearch", "reindex", `App\Models\Product`, true}, {"meilisearch", "reindex", ";id", false}, {"other", "stop", "", false}} {
		if _, e := ServiceReview(p, v.name, v.action, v.class); (e == nil) != v.ok {
			t.Fatal(v, e)
		}
	}
}
func TestServerSetupPrograms(t *testing.T) {
	definitions, _, _ := strings.Cut(softwareScript, "\ntry:\n    print(json.dumps(setup()))")
	python(t, definitions+`
assert "php8.3-fpm" in resolve("php8.3")
assert not set(base).intersection({"php","mysql","nodejs","postgresql","redis-server"})
for invalid in ("node;id","php8.4 -y","/bin/sh"):
    try:
        resolve(invalid)
        raise AssertionError()
    except KeyError:
        pass
`)
	python(t, addonScript+`
assert len(set(ports(4)))==4
for tag,amd,arm in releases.values():
    assert tag.startswith("v") and len(amd)==len(arm)==64
`)
}

func TestProvisionReadinessGuards(t *testing.T) {
	definitions, _, _ := strings.Cut(softwareScript, "\ntry:\n    print(json.dumps(setup()))")
	python(t, definitions+`
args={"port":"2222"}
policy="permitrootlogin no\npasswordauthentication no\npubkeyauthentication yes\nkbdinteractiveauthentication no"
rules="Status: active\n2222/tcp ALLOW Anywhere\n80/tcp ALLOW Anywhere\n443/tcp ALLOW Anywhere"
def run(*cmd):
    return {"sshd":policy,"ufw":rules,"dpkg":"interrupted package"}[cmd[0]]
verify_access()
for check in ("port","policy","package"):
    args["port"]="22" if check=="port" else "2222"
    if check=="policy":
        policy=policy.replace("permitrootlogin no","permitrootlogin yes")
    try:
        check_packages() if check=="package" else verify_access()
    except SetupBlocked:
        continue
    raise AssertionError("accepted unsafe state "+check)
`)
}

func TestRuntimeResolverPrefersCompatibleInstalledVersions(t *testing.T) {
	now := time.Now()
	inventory := models.Observation{CheckedAt: &now}
	inventory.Items.V = []models.Resource{
		{"name": "php8.1", "state": "Installed", "version": "8.1.15", "fpm": "yes"},
		{"name": "php8.3", "state": "Installed", "version": "8.3.8-1ubuntu1", "fpm": "yes", "extensions": "redis,gd"},
		{"name": "php8.4", "state": "Missing", "available": "8.4.3"},
		{"name": "node", "state": "Installed", "version": "20.1.4"},
		{"name": "node-22", "state": "Installed", "version": "22.24.0"},
	}
	d := Detection{Spec: models.Plan{Kind: "Laravel PHP", PHP: "8.2", PackageManager: "pnpm", Node: "22"}, Requirements: []string{"ext-gd", "ext-redis", "ext-gmp"}, phpConstraint: "^8.2 || ^9.0", nodeConstraint: ">=22 <23", managerConstraint: "10.34.10"}
	d.resolve(inventory)
	states := map[string]Requirement{}
	for _, r := range d.Compatibility {
		states[r.Name] = r
	}
	if d.Spec.PHP != "8.3" || states["node-22"].State != "installed" || states["ext-gd"].Install != "" || states["ext-gmp"].Install != "php8.3-gmp" || states["pnpm"].Install != "pnpm" {
		t.Fatal(d)
	}
	d.fixedPHP = true
	d.Spec.PHP = "8.1"
	d.resolve(inventory)
	if !slices.ContainsFunc(d.Compatibility, func(r Requirement) bool { return r.Name == "PHP 8.1" && r.State == "blocked" }) {
		t.Fatal(d)
	}
	d.resolve(models.Observation{})
	if len(d.Compatibility) != 1 || d.Compatibility[0].State != "unverified" {
		t.Fatal(d)
	}
}

func TestNodeSelectionChecksEachVersionFileEnginesAndBundledNPM(t *testing.T) {
	now := time.Now()
	inventory := models.Observation{CheckedAt: &now}
	inventory.Items.V = []models.Resource{{"name": "nginx", "state": "Installed", "service": "active"}}
	for _, tc := range []struct{ nvm, node, engines, manager, want string }{
		{"22.24.0", "22", "^20 || ^22", "npm@10.9.9", "22"},
		{"22", "22.24.0", "^20 || ^23", "npm@10.9.9", "blocked"},
		{"22.24.0", "22.23", "^22", "npm", "conflict"},
		{"", "", "^22 || ^24", "npm@10.9.9", "22"},
		{"", "", "^24", "npm@11.21.3", "24"},
		{"", "", "^24", "npm@10.9.9", "blocked"},
	} {
		d := Detection{Spec: models.Plan{Kind: "Static site"}}
		files := map[string]string{".nvmrc": tc.nvm, ".node-version": tc.node, "package.json": `{"packageManager":"` + tc.manager + `","engines":{"node":"` + tc.engines + `"}}`}
		err := runtimeRequirements(&d, &d.Spec, func(name string) string { return files[name] })
		if tc.want == "conflict" {
			if err == nil {
				t.Fatal(tc)
			}
			continue
		}
		if err != nil {
			t.Fatal(tc, err)
		}
		d.resolve(inventory)
		if tc.want == "blocked" {
			if d.CompatibilityStatus() != "blocked" {
				t.Fatal(tc, d.Compatibility)
			}
			continue
		}
		if d.Spec.Node != tc.want || d.CompatibilityStatus() != "requires_configuration" {
			t.Fatal(tc, d.Compatibility)
		}
	}
}
