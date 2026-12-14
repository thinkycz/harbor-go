import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import admin


class AdminTests(unittest.TestCase):
    def test_change_restores_failed_activation(self):
        with tempfile.TemporaryDirectory() as d:
            folder = Path(d)
            target = folder / 'worker.conf'
            target.write_bytes(b"# Harbor managed\nold")
            before = target.read_bytes()
            restored = []
            with patch('admin.secure'), patch('admin.confirm'), patch('admin.Path', side_effect=lambda name: folder if name == '/etc/harbor/history' else Path(name)):
                with self.assertRaises(RuntimeError):
                    admin.change(target,b'# Harbor managed\nnew',lambda: self.fail_activation(),lambda:restored.append(target.read_bytes()))
            self.assertEqual(restored,[before])

    def fail_activation(self):
        raise RuntimeError("rejected by service")

    def test_unmanaged_and_symlink_refused(self):
        with tempfile.TemporaryDirectory() as d, patch('admin.secure'):
            target = Path(d) / 'worker.conf'
            target.write_bytes(b"existing")
            link = Path(d) / 'link.conf'
            link.symlink_to(target)
            for path in (link,target):
                with self.assertRaises(ValueError):
                    admin.change(path,None,None,None)
            self.assertEqual(target.read_bytes(),b"existing")

class RuntimeTests(unittest.TestCase):
    def test_only_versioned_system_php_is_allowed(self):
        with patch('admin.secure') as secure, patch('admin.os.access',return_value=True):
            for value in ('php', '/tmp/php8.4', '/usr/bin/php8.4;echo', '/usr/bin/php8.4 -r'):
                with self.assertRaises(ValueError):
                    admin.verify_runtime(value)
            admin.verify_runtime('/usr/bin/php8.4')
            secure.assert_called_once_with(Path('/usr/bin/php8.4'))
