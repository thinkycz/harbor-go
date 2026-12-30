"""Keep a single MCP client alive while restarting the packaged desktop service."""
import json
import os
from pathlib import Path
import secrets
import select
import socket
import subprocess
import sys
import tempfile
import time


def request(client, number, method, **params):
    message = dict(jsonrpc="2.0", id=number, method=method, params=params)
    client.stdin.write(json.dumps(message).encode() + b"\n")
    client.stdin.flush()
    if not select.select([client.stdout], [], [], 10)[0]:
        raise TimeoutError(method)
    reply = json.loads(client.stdout.readline())
    assert reply["id"] == number and "result" in reply, reply
    return reply["result"]


def check_service(client, number, env):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    desktop = dict(env, HARBOR_DESKTOP="1", HARBOR_PORT=str(port))
    with subprocess.Popen([binary], stdin=subprocess.PIPE, env=desktop) as server:
        try:
            server.stdin.write(secrets.token_bytes(32))
            server.stdin.flush()
            deadline = time.monotonic() + 15
            while not (profile / "agent.sock").is_socket():
                if server.poll() is not None or time.monotonic() > deadline:
                    raise RuntimeError("Desktop service did not start")
                time.sleep(0.05)
            result = request(client, number, "tools/call", name="get_preferences", arguments={})
            prefs = result["structuredContent"]["preferences"]
            assert prefs["php"] == "8.4" and "incidentNotifications" not in prefs
        finally:
            server.stdin.close()
            try:
                assert server.wait(timeout=25) == 0
            except subprocess.TimeoutExpired:
                server.kill()
                raise


if not __debug__:
    raise RuntimeError("Enable assertions for the MCP test")
binary = sys.argv[1]
with tempfile.TemporaryDirectory(dir="/tmp", prefix="harbor-check.") as temp:
    profile = Path(temp) / "profile"
    env = dict(HOME=temp, PATH="/usr/bin:/bin", HARBOR_DATA_DIR=str(profile), HARBOR_MODE="lab")
    with subprocess.Popen([binary, "mcp"], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as client:
        try:
            request(client, 1, "initialize", protocolVersion="2025-06-18")
            tools = request(client, 2, "tools/list")["tools"]
            assert any(tool["name"] == "get_preferences" for tool in tools)
            check_service(client, 3, env)
            request(client, 4, "ping")
            check_service(client, 5, env)
        finally:
            client.stdin.close()
print("PASS: offline discovery and two desktop launches in one MCP session")
