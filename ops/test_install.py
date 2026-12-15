import hashlib
from pathlib import Path
import tempfile
import unittest

from install import check_revision


class MonitorRevisionTest(unittest.TestCase):
    def test_concurrent_replacement(self):
        with tempfile.TemporaryDirectory() as root:
            config = Path(root) / "monitor.json"
            check_revision(config, "absent")
            config.write_bytes(b"first")
            expected = hashlib.sha256(b"first").hexdigest()
            check_revision(config, expected)
            with self.assertRaises(RuntimeError):
                check_revision(config, "absent")
            config.write_bytes(b"updated")
            with self.assertRaises(RuntimeError):
                check_revision(config, expected)
            self.assertEqual(config.read_bytes(), b"updated")


class DeploymentMonitoringTest(unittest.TestCase):
    def setUp(self):
        from install import site_config
        self.build = site_config
        self.base = self.build(None, "other.test", ("/", 200), ["another.service"], True)
        self.base["routes"]["https://other.test/"] = 302
        self.base["workers"].append("existing:worker")
        self.base["schedulers"]["existing"] = "/var/lib/other/schedule"
        self.base.update(diskWarning=65, observationEnabled=True)

    def test_patch_preserves_custom_checks_and_is_idempotent(self):
        units = ["harbor-demo-redis.service", "harbor-demo-worker-0.service", "cron.service"]
        cfg = self.build(self.base, "demo.test", ("/up", 200), units, True)
        self.assertEqual(cfg, self.build(cfg, "demo.test", ("/up", 200), units, True))
        self.assertEqual(cfg["services"], ["nginx.service", "another.service", "certbot.timer", *units])
        self.assertEqual(cfg["renewals"], ["other.test", "demo.test"])
        self.assertEqual(cfg["routes"], {"https://other.test/":302, "https://demo.test/up":200})
        self.assertNotIn("https://demo.test/up", self.base["routes"])
        for key in ("workers", "schedulers", "observationEnabled", "diskWarning"):
            self.assertEqual(cfg[key], self.base[key])

    def test_conflict_keeps_previous_expectation_and_adds_independent_checks(self):
        cfg = self.build(self.base, "other.test", ("/", 200), ["php8.5-fpm.service"], True)
        self.assertEqual(cfg["routes"], self.base["routes"])
        self.assertIn("php8.5-fpm.service", cfg["services"])

    def test_private_and_http_sites(self):
        private = self.build(None, "private.test", None, [], True)
        self.assertEqual(private["routes"], {})
        self.assertEqual(private["renewals"], ["private.test"])
        http = self.build(None, "plain.test", None, ["cron.service"], False)
        self.assertEqual(http["services"], ["nginx.service", "cron.service"])
        self.assertFalse(http["renewals"])

    def test_external_or_untrusted_data_refused(self):
        for config in (dict(self.base, mode="external"), dict(self.base, extra=True), {}):
            with self.assertRaises(ValueError):
                self.build(config, "demo.test", None, [], True)
        for route in [("/up?secret=1", 200), ("/", 401), ("/", 302)]:
            with self.assertRaises(ValueError):
                self.build(self.base, "demo.test", route, [], True)
        with self.assertRaises(ValueError):
            self.build(self.base, "demo.test", None, ["bad;unit.service"], True)

    def test_more_than_sixteen_sites_and_capacity_limit(self):
        cfg = self.base
        for index in range(63):
            cfg = self.build(cfg, f"s{index}.test", ("/up", 200), [], True)
        with self.assertRaises(ValueError):
            self.build(cfg, "extra.test", ("/up", 200), [], True)
        self.assertEqual(len(cfg["routes"]), 64)
