import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import retention


class RetentionTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.base = self.root / "releases"
        self.base.mkdir()
        self.paths = [self.base / name for name in ("000000", "63782918", "harbor-" + "f"*32, "harbor-" + "a"*32)]
        for p in self.paths:
            p.mkdir()
            (p/".git").mkdir()
            (p/"storage").symlink_to(self.root/"shared")
        (self.root/"shared").mkdir()
        (self.root/"current").symlink_to(self.paths[-1])

    def prune(self, previous=2):
        def stat(argv):
            return str(self.paths.index(argv[-1])+1)
        with patch.object(retention.subprocess, "check_output", side_effect=stat), patch.object(Path,"read_text",return_value=""):
            return retention.prune_releases(self.base,self.paths[-1],self.paths[previous],os.getuid())

    def test_orders_by_creation_and_preserves_shared_target(self):
        (self.base/"manual").mkdir()
        self.assertEqual(self.prune(),1)
        self.assertFalse(self.paths[0].exists())
        self.assertTrue((self.base/"manual").exists())
        self.assertTrue((self.root/"shared").exists())
        self.assertEqual(self.prune(),0)

    def test_prior_is_protected_after_rollback(self):
        self.prune(previous=0)
        self.assertTrue(self.paths[0].exists())
        self.assertFalse(self.paths[1].exists())

    def test_local_data_prevents_removal(self):
        (self.paths[0]/".env").touch()
        with self.assertRaises(ValueError):
            self.prune()
        self.assertTrue(self.paths[0].exists())

    def test_linked_directory_is_rejected(self):
        (self.base/"888888").symlink_to(self.root/"shared")
        with self.assertRaises(ValueError):
            self.prune()

    def test_live_drift_does_not_prune(self):
        (self.root/"current").unlink()
        (self.root/"current").symlink_to(self.paths[0])
        with self.assertRaises(ValueError):
            self.prune()
