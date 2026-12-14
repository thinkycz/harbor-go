"""Optional standalone HTTPS checks for a separate, owner-operated host."""
import concurrent.futures
import http.client
import ipaddress
import json
import re
import socket
import ssl
import sys
import urllib.parse


def validate(routes):
    if not isinstance(routes, dict) or not 1 <= len(routes) <= 16:
        raise ValueError()
    for url, expected in routes.items():
        parsed = urllib.parse.urlsplit(url)
        if (not re.fullmatch(r"https://[a-z0-9.-]+(?:/[^?#\s\\]*)?", url)
                or not parsed.hostname or not url.isascii()
                or type(expected) is not int or not 200 <= expected < 400):
            raise ValueError()


def first_status(url):
    target = urllib.parse.urlsplit(url)
    host = target.hostname
    addresses = socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM)
    if not addresses or any(not ipaddress.ip_address(row[4][0]).is_global for row in addresses):
        raise ValueError()
    context = ssl.create_default_context()
    for family, kind, proto, _, addr in addresses[:3]:
        connection = http.client.HTTPSConnection(host, timeout=8, context=context)
        try:
            with socket.socket(family, kind, proto) as sock:
                sock.settimeout(8)
                sock.connect(addr)
                connection.sock = context.wrap_socket(sock, server_hostname=host)
                connection.request("GET", target.path or "/", headers={"User-Agent": "Harbor-outage-check/1"})
                return connection.getresponse().status
        except ssl.SSLError:
            raise
        except OSError:
            continue
        finally:
            connection.close()
    raise OSError()


def check(pair):
    url, expected = pair
    result = {"url": url, "expected": expected}
    try:
        code = first_status(url)
        result["observed"] = code
        result["status"] = ("healthy" if code == expected else "needs_confirmation"
                            if code in (301, 302, 303, 307, 308) else "unexpected_response")
    except ssl.SSLError:
        result["status"] = "tls_failure"
    except (OSError, http.client.HTTPException):
        result["status"] = "unreachable"
    except ValueError:
        result["status"] = "invalid_target"
    return result


def main():
    try:
        routes = json.load(sys.stdin)
        validate(routes)
    except (ValueError, TypeError):
        print('{"status":"invalid_route_list"}')
        return 2
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        results = list(pool.map(check, routes.items()))
    print(json.dumps(results))
    if any(row["status"] not in ("healthy", "needs_confirmation") for row in results):
        return 1
    return 3 if any(row["status"] == "needs_confirmation" for row in results) else 0


if __name__ == "__main__":
    sys.exit(main())
