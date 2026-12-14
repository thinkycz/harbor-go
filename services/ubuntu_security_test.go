package services

import (
	"app/models"
	"os/exec"
	"strings"
	"testing"
)

func TestUbuntuArchiveReview(t *testing.T) {
	program, err := adminProgram("ubuntu-security", models.Project{})
	if err != nil {
		t.Fatal(err)
	}
	body, _, found := strings.Cut(string(program), "\nadmin(*")
	if !found {
		t.Fatal("missing admin invocation")
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-IB", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(`
import sys
from unittest.mock import MagicMock
from types import SimpleNamespace
sys.modules['apt_pkg']=MagicMock()
` + body + `
source_dir = Path.cwd()
target = source_dir / "harbor.sources"
secure = lambda p: None
platform.freedesktop_os_release=lambda: dict(ID="ubuntu",VERSION_CODENAME="resolute")
entries = [SimpleNamespace(dist="resolute")]
apt_pkg.SourceList.return_value.list = entries
apt_pkg.config.find_dir.return_value=str(source_dir)
calls=[]
def execute(*args, **kwargs):
    if args==("dpkg","--print-architecture"): return "arm64"
    assert args==("apt-get","--error-on=any","update")
    calls.append(args)
def cancel(message): raise ValueError(message)
confirm=lambda message: cancel("cancelled")
try: refresh_security()
except ValueError as e: assert str(e)=="cancelled"
else: assert False
assert not target.exists() and not calls
confirm=lambda message: None
security_summary=lambda *args: cancel("no index")
try: refresh_security()
except ValueError as e: assert str(e)=="no index"
else: assert False
assert not target.exists() and len(calls)==1
security_summary=lambda *args: None
refresh_security()
content=target.read_text()
assert "ports.ubuntu.com/ubuntu-ports" in content and "Signed-By:" in content and "resolute-security" in content
entries.append(SimpleNamespace(dist="resolute-security"))
target.write_text("existing")
refresh_security()
assert len(calls)==3 and target.read_text()=="existing"
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestUbuntuPatchBoundaries(t *testing.T) {
	program, err := adminProgram("ubuntu-patches", models.Project{})
	if err != nil {
		t.Fatal(err)
	}
	body, _, found := strings.Cut(string(program), "\nadmin(*")
	if !found {
		t.Fatal("missing admin invocation")
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-IB", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(`
import sys
from unittest.mock import MagicMock
from types import SimpleNamespace as Record
sys.modules['apt_pkg']=MagicMock()
sys.modules['apt']=MagicMock()
` + body + `
apt_pkg.version_compare=lambda a,b:int(a)-int(b)
suite="resolute-security"
origin=Record(trusted=True,origin="Ubuntu",archive=suite)
v=Record(version="2",origins=[origin])
p=Record(name="tool",is_installed=True,is_upgradable=True,candidate=v,versions=[v],installed=Record(version="1"),installed_files=["/usr/bin/tool"])
assert eligible(p,suite,set())
assert not eligible(p,suite,{"tool"})
for n in ["openssh-server","openssh-client","linux-image-generic","libpam0g","nginx","systemd"]:
    p.name=n
    assert not eligible(p,suite,set())
p.name="tool"
origin.trusted=False
assert not eligible(p,suite,set())
origin.trusted=True
p.installed_files=["/usr/lib/systemd/system/tool.service"]
assert not eligible(p,suite,set())
def execute(*args,**kwargs):
    if args[0]=="dpkg-query": return "postinst"
    assert "-s" in args
    if "bad=2" in args: return "Inst bad [1] (2 Ubuntu)\nInst ssh [1] (2 Ubuntu)"
    return "Inst tool [1] (2 Ubuntu)"
assert not archive_safe("file.deb","tool")
assert closed_set([],{"bad":"bad=2","tool":"tool=2"})=={"tool":"tool=2"}
def execute(*args,**kwargs): return "Remv daemon"
try: simulation([],["tool=2"])
except ValueError: pass
else: assert False
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
