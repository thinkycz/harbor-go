from pathlib import Path
import unittest
from takeover import candidate


class TakeoverTests(unittest.TestCase):
    def test_exact_site_preserves_unrelated_configuration(self):
        old = """server {
    server_name demo.test;
    ssl_certificate /etc/nginx/ssl/1/server.crt;
    ssl_certificate_key /etc/nginx/ssl/1/server.key;
    include site.conf;
}
"""
        new = candidate(old, Path("/etc/letsencrypt/live/demo.test"), ["demo.test"])
        self.assertIn("fullchain.pem", new)
        self.assertIn("privkey.pem", new)
        self.assertIn("include site.conf", new)
        for ambiguous in [old+old, old.replace("demo.test;", "demo.test www.demo.test;"), new]:
            with self.assertRaises(ValueError):
                candidate(ambiguous, Path("/etc/letsencrypt/live/demo.test"), ["demo.test"])

    def test_require_new_matching_switch_evidence(self):
        from unittest.mock import Mock, patch
        from takeover import check_receipt
        with patch("takeover.trusted"):
            path = Mock()
            path.read_text.return_value = '{"switched":"now","fingerprint":"leaf","failure":""}'
            check_receipt(path, "before", "leaf")
            with self.assertRaises(ValueError):
                check_receipt(path, "now", "leaf")
            with self.assertRaises(ValueError):
                check_receipt(path, "before", "other")

    def test_www_redirect_requires_same_certificate_and_canonical_target(self):
        from takeover import redirect_candidate
        site = """server {
    server_name demo.test;
    ssl_certificate /etc/nginx/ssl/1/server.crt;
    ssl_certificate_key /etc/nginx/ssl/1/server.key;
}
"""
        alias = site.replace("demo.test;", "www.demo.test;\n    return 301 https://demo.test$request_uri;")
        http = "server {\n    listen 80;\n    server_name .demo.test;\n    return 301 https://$host$request_uri;\n}\n"
        args = site, Path("/etc/letsencrypt/live/demo.test"), ["demo.test", "www.demo.test"]
        switched = redirect_candidate(alias, *args)
        self.assertIn("fullchain.pem", switched)
        self.assertIn("privkey.pem", switched)
        self.assertEqual(redirect_candidate(http + alias, *args), http + switched)
        for ambiguous in (alias + alias, alias.replace("www.", "shop."), alias.replace("/1/", "/2/"),
                          alias.replace("https://demo.test", "https://other.test")):
            with self.assertRaises(ValueError):
                redirect_candidate(ambiguous, *args)
