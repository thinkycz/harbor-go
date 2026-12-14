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
