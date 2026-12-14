import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import continuity


class ContinuityTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.state = Path(temp.name)
        self.config = {"routes": {"https://demo.test/": 302}, "webhook": "https://sink.test/events"}
        (self.state / "backup-ok").touch()

    @patch("continuity.notify")
    @patch("continuity.request")
    def test_expiry_delivery_retries_and_recovery(self, request, notify):
        request.return_value = (302, 20)
        notify.side_effect = OSError()
        with self.assertRaises(OSError):
            continuity.monitor(self.config, self.state)
        self.assertFalse((self.state / "monitor").exists())
        notify.side_effect = None
        for _ in range(2):
            with self.assertRaises(RuntimeError):
                continuity.monitor(self.config, self.state)
        self.assertEqual(notify.call_count, 2)
        self.assertIn("20 days", notify.call_args.args[1])
        request.return_value = (302, 50)
        continuity.monitor(self.config, self.state)
        self.assertIn("recovered", notify.call_args.args[1])

    @patch("continuity.notify")
    @patch("continuity.request", side_effect=TimeoutError())
    def test_stale_backup_and_unavailable_route(self, request, notify):
        os.utime(self.state / "backup-ok", (1, 1))
        with self.assertRaises(RuntimeError):
            continuity.monitor(self.config, self.state)
        message = notify.call_args.args[1]
        self.assertIn("36 hours", message)
        self.assertIn("unavailable", message)

    @patch("continuity.subprocess.run", side_effect=RuntimeError())
    def test_dump_failure_never_publishes_success(self, run):
        (self.state / "backup-ok").unlink()
        with self.assertRaises(RuntimeError):
            continuity.backup({"paths": [str(self.state)], "mysql": ["proof"]}, self.state)
        self.assertFalse(list(self.state.iterdir()))

    def test_rejects_insecure_delivery(self):
        with self.assertRaises(ValueError):
            continuity.check_url("http://demo.test/")

    @patch("continuity.subprocess.run")
    def test_retention_ignores_changing_dump_paths(self, run):
        continuity.retain()
        args = run.call_args.args[0]
        for option, value in (("--tag", "harbor"), ("--group-by", "host"), ("--keep-daily", "7"),
                              ("--keep-weekly", "4"), ("--keep-monthly", "6")):
            self.assertEqual(args[args.index(option)+1], value)
        self.assertIn("--host", args)

    @patch("continuity.subprocess.check_output", return_value=b"[]")
    def test_restore_refuses_unrelated_snapshot(self, output):
        with self.assertRaises(ValueError):
            continuity.verify({}, self.state, "a"*64)

    def test_observation_resets_after_gap_failure_or_configuration_change(self):
        config = dict(self.config, heartbeat="https://demo.test/beat")
        prior = dict(since=100, history=[[1000, 25, 50, 0]])
        since = lambda: continuity.healthy_since(config, self.state, prior, 1200, False)
        self.assertEqual(since(), 1200)
        self.assertEqual(since(), 100)
        self.assertEqual(continuity.healthy_since(config, self.state, prior, 1200, True), 0)
        self.assertEqual(continuity.healthy_since(config, self.state, prior, 2000, False), 2000)
        config["workers"] = ["new"]
        self.assertEqual(since(), 1200)
        del config["heartbeat"]
        self.assertEqual(since(), 0)

    @patch("continuity.subprocess.run")
    @patch("continuity.shutil.disk_usage")
    @patch("continuity.Path.read_text")
    def test_host_pressure_missing_worker_and_scheduler(self, read, usage, run):
        read.return_value = "MemTotal: 100 kB\nMemAvailable: 4 kB"
        usage.return_value.total, usage.return_value.used = 100, 96
        run.return_value.stdout = "jobs:0 RUNNING\njobs:1 STOPPED"
        config = dict(workers=["jobs:0", "jobs:1"], schedulers={"demo": str(self.state / "missing")})
        failures = []
        continuity.host_checks(config, [[0, 88, 98, 0], [300, 90, 99, 0]], failures)
        self.assertEqual(len(failures), 4)
        self.assertIn("Worker unavailable: jobs:1", failures)
        self.assertIn("Scheduler overdue: demo", failures)

    def test_snapshot_metadata_excludes_paths(self):
        meta = continuity.snapshot_metadata(dict(id="a"*64, time="today", paths=["secret"], summary=dict(
            total_bytes_processed=1024, backup_start="2026-01-01T10:00:00Z", backup_end="2026-01-01T10:00:03Z")))
        self.assertEqual(meta["seconds"], 3)
        self.assertEqual(meta["bytes"], 1024)
        self.assertNotIn("secret", str(meta))

    @patch("continuity.subprocess.run")
    @patch("continuity.shutil.disk_usage")
    @patch("continuity.subprocess.check_output")
    def test_restore_reserves_disk_space(self, read, usage, run):
        snapshot = "b"*64
        read.side_effect = ['[{"id":"' + snapshot + '"}]', '{"total_size":3000}']
        usage.return_value.total, usage.return_value.free = 50*1024**3, 1024**3
        with self.assertRaisesRegex(RuntimeError, "Insufficient space"):
            continuity.verify({}, self.state, snapshot)
        run.assert_not_called()

    @patch("continuity.notify",side_effect=AssertionError("local must not notify"))
    @patch("continuity.request",return_value=(200,60))
    @patch("continuity.host_checks",return_value=(40,25))
    @patch("continuity.cpu_percent",return_value=9)
    def test_local_mode_needs_no_backup_or_external_receiver(self,cpu,host,request,notify):
        import json
        (self.state/"backup-ok").unlink()
        cfg=dict(mode="local",routes={"https://demo.test/":200},observationEnabled=False)
        with patch.object(continuity,"STATUS",self.state/"reports"),patch.object(continuity.Path,"read_text",autospec=True,side_effect=self.read_fixture):
            def check(stamp):
                with patch("continuity.time.time",return_value=stamp):
                    continuity.monitor(cfg,self.state)
                    return json.loads((self.state/"reports/monitor.json").read_bytes())
            self.assertEqual(check(1000)["since"],0)
            cfg["observationEnabled"]=True
            self.assertEqual(check(1300)["since"],1300)
            self.assertEqual(check(1600)["since"],1300)
            self.assertEqual(check(2700)["since"],2700)
            request.return_value=(503,60)
            failed=check(3000)
            self.assertEqual(failed["since"],0)
            self.assertEqual(failed["routeStats"]["https://demo.test/"][:2],[5,4])
            request.return_value=(200,60)
            self.assertEqual(check(3300)["incidents"][-1],[3300,0])
            self.assertEqual(request.call_count,6)
            notify.assert_not_called()

    def read_fixture(self,path):
        if str(path)=="/proc/loadavg":
            return "0.40 0.1 0.1"
        return path.read_bytes().decode()

    @patch("continuity.request", return_value=(302, 60))
    @patch("continuity.host_checks", return_value=(40, 25))
    @patch("continuity.cpu_percent", return_value=9)
    def test_redirect_review_is_per_url_and_preserves_tls_and_http_errors(self, cpu, host, request):
        import json
        root = "https://demo.test/"
        path = root + "account"
        cfg = dict(mode="local", routes={root: 200, path: 302}, observationEnabled=True)
        with patch.object(continuity, "STATUS", self.state/"reports"), patch.object(
                continuity.Path, "read_text", autospec=True, side_effect=self.read_fixture):
            def check(stamp):
                with patch("continuity.time.time", return_value=stamp):
                    continuity.monitor(cfg, self.state)
                    return json.loads((self.state/"reports/monitor.json").read_bytes())
            first = check(1000)
            self.assertEqual(first["reviews"], [root])
            self.assertEqual(first["checks"][root], [302, 200])
            self.assertEqual(first["failures"], [])
            self.assertEqual(first["since"], 0)
            self.assertEqual(check(1300)["incidents"], [])
            cfg["routes"][root] = 302
            approved = check(1600)
            self.assertEqual(approved["reviews"], [])
            self.assertEqual(approved["routeStats"][root][:2], [3, 1])
            self.assertEqual(approved["since"], 1600)
            request.return_value = (500, 4)
            self.assertEqual(len(check(1900)["failures"]), 4)
