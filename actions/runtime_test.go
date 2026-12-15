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

func TestSideBySidePHPInstall(t *testing.T) {
	definitions, _, _ := strings.Cut(softwareScript, "\ntry:\n    print(json.dumps(setup()))")
	python(t, definitions+`
from unittest.mock import patch
default = "/usr/bin/php8.4"
query = """Name: php
Link: /usr/bin/php
Status: manual
Best: /usr/bin/php8.5
Value: /usr/bin/php8.4

Alternative: /usr/bin/php8.4
Priority: 84"""
state = "inactive"
def run(*cmd):
    if cmd == ("update-alternatives", "--query", "php"):
        return query
    if cmd == ("systemctl", "show", "-P", "ActiveState", "php8.5-fpm"):
        return state
    if cmd[:2] == ("dpkg","--compare-versions"):
        assert cmd[3] == "lt"
        if cmd[2] >= cmd[4]:
            raise subprocess.CalledProcessError(1, cmd)
        return ""
    raise AssertionError(cmd)

links = {"/usr/bin/php": "/etc/alternatives/php", "/etc/alternatives/php": default}
with patch("os.readlink", side_effect=links.__getitem__), patch("os.access", return_value=True):
    assert manual_php(default)
    links["/etc/alternatives/php"] = "/usr/bin/php8.5"
    assert not manual_php(default)
    links["/etc/alternatives/php"] = default
    query = query.replace("manual","auto")
    assert not manual_php(default)

assert resolve("php8.5-fpm") == ["php8.5-fpm"]
new = "Inst php8.5-cli (8.5.13-5 [arm64])"
upgrade = "Inst php8.5-cli:arm64 [8.5.12-1] (8.5.13-5 [arm64])"
check_install(new, "php8.5", default, True)
check_install(new, "php8.5", "", False)
check_install(upgrade + "\nInst php8.5-fpm (8.5.13-5 [arm64])", "php8.5", default, True)
def blocked(line, pinned=True):
    try:
        check_install(line, "php8.5", default, pinned)
    except SetupBlocked:
        return
    raise AssertionError(line)
blocked(new, False)
blocked(upgrade, False)
blocked("Inst php8.6-cli (8.6.1 [arm64])")
blocked("Inst apache2-bin (2.4.1 [arm64])")
blocked("Inst libapache2-mod-php8.5 (8.5.13 [arm64])")
blocked("Inst php8.4-xml (8.4.28 [arm64])")
blocked("Remv php8.4-cli [8.4.28]")
blocked(upgrade.replace("php8.5-cli", "php-common"))
blocked(upgrade.replace("8.5.13", "8.5.11"))
blocked(upgrade.replace("8.5.13", "8.6.1"))
shared = "Inst php-common [2:101] (2:108 [all])"
prefs = php_preferences("php8.5", "php-common installed 2:101\nphp-json installed 2:8.5", True)
assert "php-common" not in prefs and "Pin: version 2:8.5" in prefs
assert "apache2*" in prefs and "php8.6*" in prefs
blocked(shared)
check_install(shared + "\n" + upgrade.replace("-cli", "-phpdbg"), "php8.5", default, True, True)
def reject_shared(line, pinned=True):
    try:
        check_install(line, "php8.5", default, pinned, True)
    except SetupBlocked:
        return
    raise AssertionError(line)
reject_shared(shared, False)
reject_shared(shared.replace("2:108", "2:100"))
reject_shared(shared.replace("php-common", "php-json"))
reject_shared(shared + "\nInst php8.6-cli (8.6.1 [arm64])")
state = "active"
reject_shared(shared)
blocked(upgrade)
`)
}

func TestReviewDefaultFPMSocket(t *testing.T) {
	definitions, _, _ := strings.Cut(softwareScript, "\ntry:\n    print(json.dumps(setup()))")
	python(t, definitions+`
from unittest.mock import patch, mock_open
args = {"software":"php8.5-fpm"}
pool = "/run/php/php8.4-fpm.sock"
mode = "auto"
events = []
def run(*cmd):
    global mode
    if cmd[0] == "dpkg":
        return "arm64" if cmd[1] == "--print-architecture" else ""
    if cmd[0] == "dpkg-query":
        return "php-common installed 2:99\nphp-json installed 2:8.4\nphp8.4-cli installed 8.4.28"
    if cmd[:2] == ("update-alternatives","--query"):
        return "\n".join(["Name: php-fpm.sock","Link: " + fpm_link,"Status: " + mode,
                          "Value: " + pool,"Alternative: " + pool])
    if cmd == ("update-alternatives","--set","php-fpm.sock",pool):
        events.append("preserve")
        mode = "manual"
        return ""
    if cmd[0] == "apt-get":
        policy = Path(cmd[cmd.index("-o")+1].split("=",1)[1]).read_text()
        assert "Package: php-common\nPin: version 2:99\n" in policy
        assert "Package: php-json\nPin: version 2:8.4\n" in policy
        assert "php8.6*" in policy and "php8.5*" not in policy
        assert "apache2*" in policy and "libapache2-*" in policy
        if "-s" in cmd:
            return "Inst php8.5-fpm (8.5.13 [arm64])"
        events.append("install")
        return ""
    assert cmd == ("systemctl","is-active","php8.5-fpm"), cmd

links = {fpm_link: "/etc/alternatives/php-fpm.sock", "/etc/alternatives/php-fpm.sock": pool}
with patch("builtins.open", mock_open()), patch("fcntl.flock"), patch("os.readlink", side_effect=links.__getitem__), \
     patch.object(Path,"exists",return_value=False), patch.object(Path,"is_symlink",return_value=True), \
     patch.object(Path,"resolve",return_value=Path(pool)), patch.object(Path,"is_socket",return_value=True):
    review = setup()
    assert pool in review["summary"] and "automatic to manual" in review["summary"]
    args["digest"] = review["digest"]
    mode = "manual"
    try:
        setup()
        raise AssertionError("accepted stale review")
    except SetupBlocked as e:
        assert "plan changed" in str(e)
    assert not events
    mode = "auto"
    setup()
    assert events == ["preserve","install"]

args = {"software":"php8.5-fpm"}
attempts = []
original_run = run
def run(*cmd):
    if cmd[:2] == ("systemctl","show"):
        return "inactive"
    return original_run(*cmd)
def solver(apt, flag, cmd, prefs):
    assert "php-json" in prefs and "php8.6*" in prefs
    attempts.append(flag)
    if "php-common" in prefs:
        assert flag == "-s"
        raise subprocess.CalledProcessError(100, cmd)
    return "Inst php-common [2:99] (2:108 [all])\nInst php8.5-fpm (8.5.13 [arm64])"
install_packages = solver
manual_php = lambda path: path == "/usr/bin/php8.4"
existing_pool = lambda unit: ("","")
with patch("builtins.open", mock_open()), patch("fcntl.flock"), patch.object(Path,"exists",return_value=True), \
     patch.object(Path,"resolve",return_value=Path("/usr/bin/php8.4")), patch.object(Path,"is_socket",return_value=True):
    review = setup()
    assert "shared php-common upgrade" in review["summary"]
    assert attempts == ["-s","-s"]
    args["digest"] = review["digest"]
    setup()
    assert attempts == ["-s","-s","-s","-s","-y"]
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
