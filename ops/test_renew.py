import unittest
from pathlib import Path
from unittest.mock import patch
import renew


class RenewalTest(unittest.TestCase):
    @patch("renew.subprocess.run")
    def test_outside_enrollment_never_reloads(self, run):
        renew.deploy(Path("/etc/letsencrypt/live/demo.test"), ["demo.test"], {})
        with self.assertRaises(ValueError):
            renew.deploy(Path("/etc/letsencrypt/live/demo.test"), ["other.test"], {"demo.test":["demo.test"]})
        run.assert_not_called()

    @patch("renew.publish")
    @patch("renew.subprocess.run", side_effect=RuntimeError())
    @patch("renew.ssl.PEM_cert_to_DER_cert", return_value=b"demo")
    @patch("renew.Path.read_text", return_value="cert")
    def test_bad_config_preserves_running_nginx(self, read, pem, run, publish):
        with self.assertRaises(RuntimeError):
            renew.deploy(Path("/etc/letsencrypt/live/demo.test"), ["demo.test"], {"demo.test":["demo.test"]})
        self.assertEqual(run.call_count, 1)
        publish.assert_called_once_with("demo.test", "", "nginx configuration test failed")

    def test_failed_reload_retains_prior_verification(self):
        import json
        import tempfile
        with tempfile.TemporaryDirectory() as tmp, patch.object(renew, "STATUS", Path(tmp)):
            renew.publish("demo.test", "abc", "")
            renew.publish("demo.test", "", "nginx reload failed")
            row = json.loads((Path(tmp) / "tls-demo.test.json").read_text())
            self.assertEqual(row["fingerprint"], "abc")
            self.assertEqual(len(row["history"]), 2)
            self.assertEqual(row["history"][-1][1], "nginx reload failed")

    def test_only_timer_replacement_counts(self):
        import json
        import tempfile
        with tempfile.TemporaryDirectory() as tmp, patch.object(renew, "STATUS", Path(tmp)):
            file = Path(tmp) / "tls-demo.test.json"
            def event(fp, invocation=""):
                renew.publish("demo.test", fp, "", invocation, ["start","end"])
                return json.loads(file.read_text())
            self.assertFalse(event("first","a"*32)["verified"])
            self.assertFalse(event("manual")["verified"])
            self.assertFalse(event("manual","b"*32)["verified"])
            row = event("next","c"*32)
            self.assertTrue(row["verified"])
            self.assertEqual(row["scheduled"]["previous"],"manual")
            self.assertEqual(event("next")["verified"],row["verified"])
            self.assertFalse(event("forced")["verified"])

    @patch("renew.os.getppid", return_value=22)
    @patch("renew.Path.read_bytes")
    @patch("renew.subprocess.check_output")
    def test_exclude_manual_forced_and_simulated(self, output, read, pid):
        for extra in [b"",b"--dry-run\0",b"--force-renewal\0"]:
            output.side_effect=["22","200","190","f"*32]
            read.return_value=b"/usr/bin/python3\0/usr/bin/certbot\0-q\0renew\0--no-random-sleep-on-renew\0"+extra
            self.assertEqual(renew.timer_invocation(),"" if extra else "f"*32)
        output.side_effect=["22","200","0"]
        self.assertFalse(renew.timer_invocation())
