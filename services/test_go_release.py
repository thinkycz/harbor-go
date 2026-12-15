import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("go_release", Path(__file__).with_name("go_release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        release.root = release.state = release.units = root
        release.prefix = "harbor-example-"
        release.user = "example"
        release.domain = "example.org"
        release.shared = root / "shared"
        release.site = root / "site"
        release.enabled = root / "enabled"
        release.current = root / "current"
        self.old = root / "old"
        self.old.mkdir()
        release.current.symlink_to(self.old)

    def test_bad_readiness_keeps_the_live_web_process(self):
        release.releases=release.root
        release.port=18141
        self.old.rename(release.root/("1"*19+"-"+"a"*12))
        self.old=release.root/("1"*19+"-"+"a"*12)
        release.current.unlink()
        release.current.symlink_to(self.old)
        candidate=release.root/("2"*19+"-"+"b"*12)
        candidate.mkdir()
        for d in (candidate,self.old):
            (d/"app").touch()
        release.site.write_text(f"root {release.current}/public; proxy_pass http://127.0.0.1:18141;")
        release.enabled.symlink_to(release.site)
        with patch.object(release,"ready",side_effect=RuntimeError()),patch.object(release,"run"),patch.object(release,"activate") as activate:
            with self.assertRaises(RuntimeError):
                release.publish(candidate)
            activate.assert_not_called()
            self.assertEqual(release.current.resolve(),self.old)
            self.assertFalse((release.units/"harbor-example-web-candidate.service").exists())

    def test_provision_refuses_existing_or_partial_site(self):
        release.root=release.state/"home"/"example"
        release.check_initial()
        for path in (release.state/"domain",release.state/"password",release.root.parent,release.site,release.enabled):
            path.symlink_to("missing")
            with self.assertRaises(SystemExit):
                release.check_initial()
            path.unlink()

    def test_existing_database_never_claimed(self):
        with patch.object(release,"query",return_value="example"),patch.object(release,"sql") as sql:
            with self.assertRaises(SystemExit):
                release.database()
            sql.assert_not_called()

    def test_failed_restore_drops_only_scratch_database(self):
        with patch.object(release,"sql") as sql,patch.object(release,"run",side_effect=[None,RuntimeError()]):
            with self.assertRaises(RuntimeError):
                release.verify_restore()
            created,dropped=[x.args[0] for x in sql.call_args_list]
            self.assertRegex(created,r'^CREATE DATABASE "harbor_check_[a-f0-9]{16}" OWNER "example";$')
            self.assertEqual(dropped,"DROP DATABASE "+created.split()[2]+";")

    def test_monitor_uses_stable_services_and_only_enabled_backup_timer(self):
        for enabled in (True, False):
            with patch.object(release, "monitor_deployment", create=True) as setup, \
                 patch.object(release.subprocess, "run") as systemctl:
                systemctl.return_value.returncode = 0 if enabled else 1
                release.monitor()
                units = ["postgresql.service", "harbor-example-web.service",
                         "harbor-example-worker-0.service", "harbor-example-schedule.timer"]
                if enabled:
                    units.append("harbor-example-backup.timer")
                setup.assert_called_once_with("example.org", ("/up", 200), units, True)
