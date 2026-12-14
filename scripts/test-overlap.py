"""Run only on a disposable Harbor Lima guest, with go_release.py beside this file."""
from pathlib import Path
import http.client
import os
import ssl
import subprocess
import threading
import time
import go_release as g

if not os.geteuid()==0 or not os.uname().nodename.startswith("lima-harbor-lab-"):
    raise SystemExit("Use the disposable Ubuntu lab")
g.root=Path("/srv/harbor-overlap")
g.state=g.root/"state"
g.current=g.root/"current"
g.shared=g.root/"shared"
g.releases=g.root/"releases"
g.user="www-data"
g.prefix="harbor-overlap-"
g.units=Path("/etc/systemd/system")
g.domain="overlap.test"
g.site=Path("/etc/nginx/sites-available",g.domain)
g.enabled=Path("/etc/nginx/sites-enabled",g.domain)
g.port=18141
g.state.mkdir(parents=True,exist_ok=True)
(g.shared/"storage").mkdir(parents=True,exist_ok=True)
g.releases.mkdir(exist_ok=True)
a,b=[g.releases/(str(1700000000000000000+i)+"-"+str(i)*12) for i in [1,2]]
for d in (a,b):
    d.mkdir(exist_ok=True)
    if os.getenv("HARBOR_OVERLAP_PG")=="1":
        import shutil
        shutil.copyfile("/tmp/overlap_fixture",d/"replacement")
        (d/"replacement").replace(d/"app")
    else:
        (d/"app").write_text("""#!/usr/bin/python3
import http.server,sys
class Handler(http.server.BaseHTTPRequestHandler):
 def do_GET(self):
  self.send_response(200)
  self.end_headers()
  self.wfile.write(b'%s')
http.server.HTTPServer(('127.0.0.1',int(sys.argv[-1].split('=')[-1])),Handler).serve_forever()
""" % d.name[-1])
    (d/"app").chmod(0o755)
g.current.unlink(missing_ok=True)
g.current.symlink_to(a)
g.unit("web",f"{g.current}/app serve --host=127.0.0.1 --port={g.port}")
g.unit("worker-0","/usr/bin/sleep infinity")
g.unit("schedule","/usr/bin/true","*-*-* *:*:00")
g.run("systemctl","daemon-reload")
g.activate(a)
cert=g.root/"test.crt"
key=g.root/"test.key"
ca=g.root/"ca.crt"
ext=g.root/"leaf.ext"
ext.write_text("authorityKeyIdentifier=keyid:always\nsubjectKeyIdentifier=hash\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:overlap.test,IP:127.0.0.1\n")
for name in ["ca","leaf"]:
    args=["openssl","req","-new","-newkey","ec","-pkeyopt","ec_paramgen_curve:prime256v1","-nodes"]
    if name=="ca":
        g.run(*args,"-x509","-subj","/CN=LabCA","-addext","subjectKeyIdentifier=hash","-addext","basicConstraints=critical,CA:TRUE","-addext","keyUsage=critical,keyCertSign,cRLSign","-keyout",g.root/"ca.key","-out",ca)
    else:
        g.run(*args,"-subj","/CN=overlap.test","-keyout",key,"-out",g.root/"test.csr")
g.run("openssl","x509","-req","-in",g.root/"test.csr","-CA",ca,"-CAkey",g.root/"ca.key","-extfile",ext,"-out",cert)
os.environ["CURL_CA_BUNDLE"]=str(ca)
g.site.write_text(f"""server {{
 listen 443 ssl;
 server_name {g.domain};
 ssl_certificate {cert};
 ssl_certificate_key {key};
 root {g.current}/public;
 location / {{ proxy_set_header Host $host; proxy_pass http://127.0.0.1:{g.port}; }}
}}
""")
if not g.enabled.exists():g.enabled.symlink_to(g.site)
g.route(g.site.read_text())
g.public_health()
context=ssl.create_default_context(cafile=str(ca))

hits=[]
errors=[]
stop=threading.Event()
def load():
    while not stop.is_set():
        try:
            c=http.client.HTTPSConnection("127.0.0.1",443,context=context,timeout=2)
            c.request("GET","/up",headers={"Host":g.domain})
            r=c.getresponse()
            assert r.status==200
            hits.append(r.read())
            c.close()
        except Exception as e:
            errors.append(str(e))
        time.sleep(0.03)
thread=threading.Thread(target=load)
thread.start()
try:
    g.publish(b)
    assert g.current.resolve()==b
    g.publish(a)
    assert g.current.resolve()==a
    real=g.activate
    def fail(target):
        real(target)
        if target==b:raise RuntimeError("Injected activation failure")
    g.activate=fail
    try:
        g.publish(b)
        raise AssertionError("Expected failed activation")
    except RuntimeError as err:
        assert str(err)=="Injected activation failure"
    assert g.current.resolve()==a
    g.public_health()
finally:
    stop.set()
    thread.join()
print("HTTPS samples",len(hits),"failures",len(errors),errors[:3])
assert set(hits)=={b"1",b"2"} and not errors
assert not (g.units/(g.prefix+"web-candidate.service")).exists()
