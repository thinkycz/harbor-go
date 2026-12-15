import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import database
import database_owner


class AccountTests(unittest.TestCase):
    def test_isolated_names_and_schema_patterns(self):
        for bad in ("mysql", "performance_schema", "x%y", "x;bad", "pilot-one", "x`db"):
            with self.assertRaises(ValueError):
                database.identity("/home/test",bad)
        with patch("database.sql",return_value="0"):
            self.assertEqual(database.grant_target("pilot_one"),r"pilot\_one")
        with patch("database.sql",return_value="1"):
            self.assertEqual(database.grant_target("pilot_one"),"pilot_one")

    def test_reject_broader_grants(self):
        record=dict(schema="pilot",runtime=["r","example"],migration=["m","example"])
        for bad in ("GRANT ALL PRIVILEGES ON *.* TO user","GRANT DELETE, INSERT, SELECT, UPDATE ON `pilot`.* TO user WITH GRANT OPTION"):
            with patch("database.sql",return_value=bad), self.assertRaises(ValueError):
                database.verify_accounts(record)

    def test_failed_grant_locks_new_account(self):
        calls=[]
        def sql(query):
            calls.append(query)
            if query.startswith("GRANT "):
                raise ValueError()
            return ""
        with tempfile.TemporaryDirectory() as tmp, patch("database.sql",side_effect=sql):
            file=Path(tmp)/"receipt"
            record=dict(schema="pilot",runtime=["r","example"],migration=["m","example"])
            with self.assertRaises(ValueError):
                database.stage(file,record)
            self.assertEqual(file.stat().st_mode & 0o777,0o600)
            self.assertEqual(calls[-1],"ALTER USER 'r'@'localhost' ACCOUNT LOCK")

    def test_only_reviewed_fields_change(self):
        original=b'OTHER=unchanged\r\nDB_USERNAME=old\r\nDB_PASSWORD="example"\r\n'
        before=["old","example"]
        after=["new","Test123!"]
        self.assertEqual(database_owner.rewrite(original,before,after),
                         b'OTHER=unchanged\r\nDB_USERNAME="new"\r\nDB_PASSWORD="Test123!"\r\n')
        for bad in (original*2,original.replace(b'old',b'drift'),original.replace(b'PASSWORD',b'OTHER')):
            with self.assertRaises(ValueError):
                database_owner.rewrite(bad,before,after)

    def test_replacement_refuses_unexpected_contents(self):
        with tempfile.TemporaryDirectory() as tmp:
            file=Path(tmp)/"sample"
            file.write_bytes(b"modified")
            with self.assertRaises(ValueError):
                database_owner.swap(file,b"before",b"after")
            self.assertEqual(file.read_bytes(),b"modified")

    def test_rollback_preserves_only_a_plain_url(self):
        with patch("database_owner.run", return_value="https://old.example.test"):
            self.assertEqual(database_owner.rollback_url("php", Path("cache")), "https://old.example.test")
        for value in ("https://user:pass@old.example.test", "file:///tmp/source", "https://example.test?token=x"):
            with patch("database_owner.run", return_value=value), self.assertRaises(ValueError):
                database_owner.rollback_url("php", Path("cache"))

    def test_retained_checkout_requires_pinned_sibling_and_exact_shared_files(self):
        with tempfile.TemporaryDirectory() as tmp, patch("database_owner.run", return_value="abc"):
            parent = Path(tmp).resolve()
            root, legacy = parent/"release-root", parent/"shop"
            (root/"shared").mkdir(parents=True)
            (legacy/"storage").mkdir(parents=True)
            sample = parent/"sample"
            sample.touch()
            with patch.object(Path, "resolve", autospec=True, return_value=legacy):
                with self.assertRaises(ValueError):
                    database_owner.retained_checkout(dict(legacyRoot=str(root)), root, sample)
            p = dict(legacyRoot=str(legacy), owner=legacy.owner(), legacyRevision="abc")
            (root/"shared"/"storage").symlink_to(legacy/"storage")
            with self.assertRaises(ValueError):
                database_owner.retained_checkout(p, root, sample)
            with patch.object(Path, "resolve", autospec=True, side_effect=lambda path, **kw: {
                    root/"shared/.env": legacy/".env", root/"shared/storage": legacy/"storage"}.get(path,path)):
                self.assertEqual(database_owner.retained_checkout(p,root,legacy/".env"),legacy)
                p["legacyRevision"]="drift"
                with self.assertRaises(ValueError):
                    database_owner.retained_checkout(p,root,legacy/".env")

class VerificationDiagnostics(unittest.TestCase):
    def test_owner_failure_only_reports_stage(self):
        import io
        from contextlib import redirect_stdout
        output=io.StringIO()
        with redirect_stdout(output), self.assertRaises(SystemExit) as result:
            with database_owner.verification_step("previous_connection"):
                raise ValueError("private application error")
        self.assertEqual(result.exception.code, 43)
        self.assertEqual(output.getvalue(), "previous_connection\n")


class RebuildStorageTests(unittest.TestCase):
    def test_legacy_requires_matching_history_and_distinct_canonical_storage(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            project = dict(root=str(root), owner=root.owner(), revision="a"*40, previousRevision="b"*40)
            schema = "hbnew0123456789abcdef"
            new, old = root/("storage-"+schema), root/"storage"
            new.mkdir()
            old.mkdir()
            def verify(record):
                return database.verified_storage_pair(record, project, schema, "original", lambda _: None)
            with self.assertRaises(ValueError):
                verify({})
            project["legacyRebuild"] = True
            first, second = verify({})
            self.assertEqual([first[0], second[0]], [str(new), str(old)])
            for record in (dict(previousSchema="unrelated"), dict(storage=second), dict(previousStorage=first)):
                with self.assertRaises(ValueError):
                    verify(record)
            old.rmdir()
            old.symlink_to(new)
            with self.assertRaises(ValueError):
                verify({})
