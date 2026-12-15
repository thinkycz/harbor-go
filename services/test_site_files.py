import io
import os
import tarfile
import tempfile
import unittest
from pathlib import Path
from site_files import capture, generation, php_jobs

class SiteFilesTest(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name).resolve()
        current=self.root/"releases"/"one"
        current.mkdir(parents=True)
        (self.root/"current").symlink_to(current)
        (self.root/"storage"/"app").mkdir(parents=True)
        (self.root/"storage"/"app"/"upload").write_text("fixture")
        (self.root/".env").write_text("APP_KEY=sample-application-key")
        (current/".env").symlink_to(self.root/".env")
        (current/"storage").symlink_to(self.root/"storage")
        (current/".git").mkdir()
        (current/".git"/"config").write_text("private git fixture")
        (current/"artisan").write_text("fixture")
        self.current=current
        self.spec=dict(owner=current.owner(),current=str(current),domain="app.test",root=str(self.root),
          generation=generation(current),environment=str(self.root/".env"),kind="Laravel PHP",
          storage=str(self.root/"storage"),binding="a"*64)
    def test_selective_export(self):
        stream=io.BytesIO()
        capture(self.spec,stream)
        stream.seek(0)
        with tarfile.open(fileobj=stream) as f:
            self.assertEqual(set(f.getnames()),{"release/artisan","shared/.env","shared/uploads/upload","harbor-site.json","units/php.json"})
    def test_job_selection(self):
        programs=self.root/"supervisor"
        programs.mkdir()
        (programs/"test.conf").write_text(f"[program:test]\nuser=owner\ndirectory={self.root}/current/\ncommand=php artisan queue:work\n")
        cron=self.root/"crontab"
        cron.write_text(f"* * * * * owner cd {self.root}/ && php artisan schedule:run\n* * * * * owner cd {self.root}-other && php artisan schedule:run\n")
        jobs=php_jobs(self.root,"owner",programs,cron)
        self.assertEqual(len(jobs["schedules"]),1)
        self.assertEqual(list(jobs["workers"]),["program:test"])
        self.assertEqual(php_jobs(self.root,"another",programs,cron),dict(workers={},schedules=[]))
    def test_changed_release_and_links(self):
        (self.current/"link").symlink_to(self.root/".env")
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())
        (self.current/"link").unlink()
        self.spec["generation"]="stale"
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())

    def test_isolated_storage_must_match_saved_rebuild(self):
        isolated = self.root / ("storage-hbnew" + "1"*16)
        (self.root/"storage").rename(isolated)
        link = self.current/"storage"
        link.unlink()
        link.symlink_to(isolated)
        self.spec.update(storage=str(isolated),generation=generation(self.current))
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())
        self.spec["isolatedStorage"]=isolated.name
        capture(self.spec,io.BytesIO())
        self.spec["isolatedStorage"]="storage-hbnew"+"2"*16
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())
