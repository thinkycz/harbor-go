import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import forge_retirement as retirement


class RetirementTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()

    def test_retains_scheduler_and_worker_logs(self):
        folder = self.root / ".forge"
        folder.mkdir()
        target = folder / "provision-123.sh"
        for path in [target, folder/"worker-2.log", folder/"scheduled-5.log", folder/"custom.sh"]:
            path.touch()
        files = retirement.retired_files(self.root)
        self.assertEqual(list(files), [target])
        target.write_text("changed")
        with self.assertRaises(ValueError):
            retirement.checked_dir(target,files[target])

    def test_no_following_symlinks(self):
        folder = self.root / ".letsencrypt-renew"
        folder.mkdir()
        (folder/"321").symlink_to(self.root)
        with self.assertRaises(ValueError):
            retirement.retired_files(self.root)

    def test_fingerprint_must_match_both_halves(self):
        (self.root/"id_rsa").touch()
        (self.root/"id_rsa.pub").write_bytes(b"ssh-rsa YWJj")
        expected = retirement.fingerprint(b"ssh-rsa YWJj")
        with patch.object(retirement.subprocess,"check_output",return_value=b"ssh-rsa ZGVm"):
            self.assertEqual(retirement.paired_key(self.root,"other"),{})
            with self.assertRaises(ValueError):
                retirement.paired_key(self.root,expected)

    def test_requires_shared_release_and_replacement_certificate(self):
        enabled = self.root/"sites-enabled"
        available = self.root/"sites-available"
        enabled.mkdir()
        available.mkdir()
        for name in ("former.on-forge.com","site.test","other.on-forge.com"):
            root = "other" if name.startswith("other") else "app"
            (available/name).write_text(f"server_name {name};\nroot /srv/{root}/current/public;")
            (enabled/name).symlink_to(available/name)
        self.assertEqual(retirement.legacy_aliases(enabled,{}),{})
        self.assertEqual(retirement.legacy_aliases(enabled,{"site.test": []}),
                         {enabled/"former.on-forge.com":"site.test"})
