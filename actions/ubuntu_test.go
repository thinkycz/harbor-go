package actions

import (
	"strings"
	"testing"

	"app/models"
)

func TestUbuntuInventory(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
from types import SimpleNamespace as Record
from unittest.mock import mock_open, patch
def pkg(origin="Ubuntu", trusted=True, version="2"):
    source = Record(origin=origin, archive="release-security", trusted=trusted)
    fix = Record(version=version, origins=[source])
    return Record(is_installed=True, installed=Record(version="1"), versions=[fix, fix])
packages = [pkg(), pkg("Other"), pkg(trusted=False), pkg(version="1"), Record(is_installed=False)]
assert security_updates(packages, lambda a,b: int(a)-int(b)).startswith("1 installed")
from unittest.mock import MagicMock
import sys
apt = MagicMock()
cache = apt.Cache.return_value.__enter__.return_value
cache.__iter__.return_value = packages
config = {"APT::Periodic::Unattended-Upgrade":"1"}
pkg_api = Record(init=lambda: None, version_compare=lambda a,b:int(a)-int(b),
                 config=Record(find=config.get, value_list=lambda key:["Ubuntu:release-security"] if key.endswith("Allowed-Origins") else []))
with patch.dict(sys.modules, {"apt":apt, "apt_pkg":pkg_api}):
    cache._cache.file_list = []
    assert cached_security_versions()=="Unknown"
    with patch("subprocess.run",return_value=Record(stderr="27;4")):
        assert apt_security().startswith("4 security upgrades")
    with patch("subprocess.run",side_effect=FileNotFoundError()):
        def run(*cmd):
            return "release o=Ubuntu,a=test-security,n=test" if cmd[0]=="apt-cache" else "one/test-security,test-updates 1 arm64 [upgradable from: 0]"
        assert apt_security().startswith("1 direct security")
    Path("index").touch()
    cache._cache.file_list = [Record(archive="release-security",origin="Ubuntu",filename="index")]
    assert apt_security().startswith("1 installed")
    packages[0].name="libssl3"
    packages[0].candidate=packages[0].versions[0]
    def run(*cmd):
        assert cmd == ("/usr/bin/apt-get", "-s", "--no-remove", "upgrade")
        return "Inst libssl3:arm64 [1] (2 Ubuntu)"
    assert simulated_security().startswith("1 of 1")
    assert "crypto 1" in simulated_security()
    assert update_policy()=="Every 1 day(s)"
    assert allowed_origins().startswith("1 origin rules, 1 explicitly")
    config["APT::Periodic::Enable"]="0"
    assert update_policy()=="Periodic updates disabled"
    sources = MagicMock()
    pkg_api.SourceList = lambda: sources
    pkg_api.config.find_dir = lambda key: "."
    with patch.object(Path, "read_text", return_value="VERSION_CODENAME=resolute"):
        sources.list = []
        assert security_source_status()=="resolute-security source not found, package index not found"
        sources.list = [Record(dist="resolute-security")]
        Path("host_dists_resolute-security_main_binary-arm64_Packages.lz4").touch()
        assert security_source_status()=="resolute-security source found, package index present"
def run(*cmd):
    if cmd[0].endswith("nft"):
        return json.dumps({"nftables":[{"chain":{"family":"inet","hook":"input","policy":"drop","name":"private"}},
            {"chain":{"family":"ip","hook":"forward","policy":"accept"}}]})
    if cmd[0].endswith("aa-status"):
        return json.dumps({"profiles":{"private":"enforce","private2":"complain"}})
    return "Result=success\nExecMainExitTimestamp="
assert last_apt_run("apt-daily.service")=="Unknown"
with patch("builtins.open", mock_open(read_data=b"2026-12-01 01:02:03,000 ERROR private\n")), patch("os.fstat",return_value=Record(st_size=50)):
    rows=list(protected_security())
assert "private" not in json.dumps(rows)
assert rows[0]["state"]=="1 input chains, 1 default drop"
assert rows[1]["state"]=="2 profiles, 1 enforcing, 1 complain"
assert rows[2]["state"]=="Error · 2026-12-01 01:02:03"
def run(*cmd): raise PermissionError("private")
assert security_check("a", input_policy)["state"]=="Unknown"
`)
}

func TestUbuntuProtectedMerge(t *testing.T) {
	key := models.Resource{"name": "Authorized key 1", "owner": "forge"}
	policy := models.Resource{"name": "nftables input policy", "state": requiresSudo}
	profiles := models.Resource{"name": "AppArmor profiles", "state": requiresSudo}
	data := map[string]report{"security": {Items: []models.Resource{key, policy, profiles}}}
	mergeCatalogs(data, map[string]report{"security": {Items: []models.Resource{
		{"name": "AppArmor profiles", "state": "3 enforcing"},
		{"name": "Authorized key 1", "state": "changed"},
	}}})
	if key["state"] != "" || policy["state"] != "Unknown" || profiles["state"] != "3 enforcing" {
		t.Fatal(data)
	}
}

func TestManagedGoInventoryAndSkippedUpdates(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
from types import SimpleNamespace as Record
root=Path.cwd()
binary=root/"bin/go"
assert managed_go(root) is None
binary.parent.mkdir()
binary.write_text("not executable")
assert managed_go(root) is None
binary.chmod(0o755)
(root/"VERSION").write_text("go1.27.5\ntime 2026\n")
assert managed_go(root)==dict(name="go",state="Installed",version="1.27.5",path=str(binary))
def run(*cmd):
    if cmd[0].endswith("apt-mark"):
        return "held"
    assert "-s" in cmd
    return "Inst new-dependency (1.2 Ubuntu)"
notes=skipped_updates([Record(name="held"),Record(name="old",is_upgradable=False),Record(name="kernel",is_upgradable=True)])
assert "held · held" in notes and "old · no newer policy candidate" in notes
assert "requires new packages new-dependency" in notes
`)
}
