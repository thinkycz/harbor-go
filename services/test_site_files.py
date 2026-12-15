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

    def test_isolated_config_round_trip(self):
        import contextlib, json
        schema="storage-hbnew"+"a"*16
        storage=self.root/schema
        (self.root/"storage").rename(storage)
        (self.current/"storage").unlink()
        (self.current/"storage").symlink_to(storage)
        (self.current/".env").unlink()
        cache=self.current/"bootstrap/cache/config.php"
        cache.parent.mkdir(parents=True)
        cache.write_text("<?php return ['database' => [], 'key' => 'base64:"+"a"*43+"=', 'queue' => array ('default' => 'sync')];")
        for entry in ("public/index.php","vendor/autoload.php"):
            f=self.current/entry
            f.parent.mkdir()
            f.write_text("fixture")
        self.spec.update(storage=str(storage),isolatedStorage=schema,environment="Missing",generation=generation(self.current))
        stream=io.BytesIO()
        capture(self.spec,stream)
        stream.seek(0)
        dest=self.root/"restore"
        with tarfile.open(fileobj=stream) as f:
            for entry in f:
                path=dest/entry.name
                self.assertTrue(path.resolve().is_relative_to(dest))
                path.parent.mkdir(parents=True,exist_ok=True)
                path.write_bytes(f.extractfile(entry).read())
        namespace={"json":json,"check_schema":self.assertTrue}
        exec(Path(__file__).with_name("rehearsal.py").read_text().split("def restore_static")[0],namespace)
        out=io.StringIO()
        with contextlib.redirect_stdout(out):
            namespace["site_proof"](dest)
        proof=json.loads(out.getvalue())
        for field in ("environment","applicationKey","configurationMatched","synchronous","cached"):
            self.assertTrue(proof[field])
        self.assertNotIn("base64:",out.getvalue())
        (dest/"release/bootstrap/cache/config.php").write_text("changed")
        with self.assertRaises(AssertionError):
            namespace["site_proof"](dest)
        cache.write_text("changed")
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())

    def test_scoped_schedule_files(self):
        folder=self.root/"cron.d"
        folder.mkdir()
        (folder/"harbor").write_text(f"* * * * * owner cd {self.root}/current && /bin/bash provision/crontab/scheduler.sh\n* * * * * other cd {self.root}/current && php artisan schedule:run\n")
        jobs=php_jobs(self.root,"owner",self.root/"supervisor",self.root/"crontab")
        self.assertEqual(len(jobs["schedules"]),1)

    def test_package_links_are_internal_and_rebuilt_after_extraction(self):
        import json
        package=self.current/"packages/example/core"
        package.mkdir(parents=True)
        (package/"src").mkdir()
        (package/"src/file.php").write_text("fixture")
        link=self.current/"vendor/example/core"
        link.parent.mkdir(parents=True)
        link.symlink_to(package)
        (self.current/"stubs").symlink_to(package/"src")
        stream=io.BytesIO()
        capture(self.spec,stream)
        stream.seek(0)
        with tarfile.open(fileobj=stream) as f:
            links=json.load(f.extractfile("harbor-site.json"))["packageLinks"]
            self.assertNotIn("release/vendor/example/core",f.getnames())
        namespace={"check_schema":self.assertTrue}
        exec(Path(__file__).with_name("rehearsal.py").read_text().split("def site_proof")[0],namespace)
        release=self.root/"restored"
        (release/"packages/example/core/src").mkdir(parents=True)
        restore=namespace["restore_package_links"]
        restore(release,links)
        self.assertEqual((release/"vendor/example/core").resolve(),release/"packages/example/core")
        self.assertEqual((release/"stubs").resolve(),release/"packages/example/core/src")
        for name,value in [("vendor/x","../outside"),("vendor/../../outside","packages/example"),("vendor/example/core/x","packages/example")]:
            with self.assertRaises(AssertionError):
                restore(release,{name:value})
        link.unlink()
        link.symlink_to(self.root/"storage")
        with self.assertRaises(ValueError):
            capture(self.spec,io.BytesIO())
