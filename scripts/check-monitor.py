"""Loopback HTTPS fixture inside a disposable guest."""
import http.server
import json
import os
from pathlib import Path
import ssl
import subprocess
import threading
import time

import continuity


class Site(http.server.BaseHTTPRequestHandler):
    status = 302

    def do_GET(self):
        self.send_response(self.status if self.path == '/account' else 200)
        if self.path == '/account' and self.status == 302:
            self.send_header("Location", "/")
        self.end_headers()

    def log_message(self, *args):
        pass


state = Path.cwd()
continuity.STATUS = state / "reports"
subprocess.run(["openssl", "req", "-x509", "-nodes", "-newkey", "rsa:2048", "-days", "90",
                "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost,IP:127.0.0.1",
                "-keyout", "key.pem", "-out", "cert.pem"], check=True, stderr=subprocess.DEVNULL)
with http.server.HTTPServer(("127.0.0.1", 0), Site) as site:
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("cert.pem", "key.pem")
    site.socket = tls.wrap_socket(site.socket, server_side=True)
    threading.Thread(target=site.serve_forever, daemon=True).start()
    root = "https://127.0.0.1:%d/" % site.server_port
    url = root + "account"
    config = dict(mode="local", routes={root: 200, url: 200}, diskWarning=98, diskCritical=99, memoryWarning=99)

    def sample():
        continuity.monitor(config, state)
        return json.loads((continuity.STATUS / "monitor.json").read_text())

    assert any("TLS verification failed" in message for message in sample()["failures"])
    os.environ["SSL_CERT_FILE"] = str(state / "cert.pem")
    assert continuity.request(url)[0] == 302
    before = sample()
    assert before["reviews"] == [url] and before["checks"][url] == [302, 200], before
    assert not before["failures"] and before["checks"][root] == [200, 200]
    time.sleep(1)
    config["routes"][url] = 302
    after = sample()
    assert not after["reviews"] and not after["failures"]
    assert after["checks"][url] == [302, 302] and after["routeStats"][url][0] >= 2
    Site.status = 500
    assert any("HTTP 500" in message for message in sample()["failures"])
    site.shutdown()
assert any("unavailable" in message for message in sample()["failures"])
print("PASS: TLS refusal, first response, per-path redirect verification, history, HTTP 500 and connection loss")
