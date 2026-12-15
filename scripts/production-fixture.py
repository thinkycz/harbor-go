
# Concatenated after production.py by the disposable Ubuntu fixture.
import tempfile
assert socket.gethostname() == "lima-harbor-bootstrap"


def run(*cmd, data=None):
    return subprocess.run(cmd, input=data, capture_output=True, check=True, text=True).stdout.strip()


def write_once(path, text):
    if path.exists():
        assert path.read_text() == text
    else:
        path.write_text(text)


with tempfile.TemporaryDirectory() as folder:
    meta = Path(folder)
    name = "fixture"
    env = dedicated_redis(meta, name, run, write_once)
    assert env == dedicated_redis(meta, name, run, write_once)
    port, password = json.loads((meta / "redis.json").read_text())
    os.environ["REDISCLI_AUTH"] = password
    assert run("redis-cli", "-p", str(port), "set", "test", "persist") == "OK"
    run("systemctl", "restart", "harbor-fixture-redis")
    time.sleep(2)
    assert run("redis-cli", "-p", str(port), "get", "test") == "persist"
    del os.environ["REDISCLI_AUTH"]
    assert run("redis-cli", "ping") == "PONG"
    rule = setup_preview(meta, name, secrets.token_hex(18), run, write_once)
    Path("/etc/nginx/conf.d/test.conf").write_text("server { listen 127.0.0.1:8081; root /var/www/html; " + rule + " }")
    run("nginx", "-t")
    run("systemctl", "reload", "nginx")
    time.sleep(1)
    args = ["-s", "-o", "/dev/null", "-w", "%{http_code}", "http://127.0.0.1:8081/index.nginx-debian.html"]
    assert run("curl", *args) == "401"
    assert run("curl", "-K", str(meta / "preview.curl"), *args) == "200"
