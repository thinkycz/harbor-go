package actions

import (
	"app/ops"
	_ "embed"
	"strings"
	"testing"
)

//go:embed remote/schema_test.py
var schemaTest string

func TestMigrationReview(t *testing.T) {
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		t.Fatal(err)
	}
	python(t, string(db)+"\n"+ops.Migrations+"\n"+schemaTest)
	plan := ReleasePlan{Migrations: `{"review":["sales.notes"]}`}
	if !strings.Contains(plan.MigrationSummary(), "sales.notes") || (ReleasePlan{}).MigrationSummary() != "" {
		t.Fatal("incorrect review summary")
	}
}

func TestRebuildLimits(t *testing.T) {
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		t.Fatal(err)
	}
	python(t, string(db)+"\n"+rebuildRunner+"\n"+`
def table(name, body):
    return "CREATE TABLE "+chr(96)+name+chr(96)+" (\n  "+body+"\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci"
ident=chr(96)+"id"+chr(96)
column=ident+" int NOT NULL"
recipe={"tables":{"migrations":table("migrations",column),"users":table("users",column)}}
assert len(rebuild_tables(recipe))==2
for invalid in [column+"; DELETE FROM users",column+" AS SELECT password",column+" /* sql */",column+"\n) ENGINE=InnoDB",column+" DEFAULT (RAND())"]:
    recipe["tables"]["users"]=table("users",invalid)
    try:
        rebuild_tables(recipe)
    except ValueError:
        continue
    raise AssertionError("accepted arbitrary DDL")
`)
}

func TestStorageFollowsRebuiltDatabase(t *testing.T) {
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		t.Fatal(err)
	}
	python(t, string(db)+"\n"+rebuildRunner+"\n"+`
root = Path.cwd()
owner = "fixture"
schema = "hbnew0123456789abcdef"
old, new = root/"old", root/"new"
for release, directory in ((old, root/"shared"), (new, root/("storage-"+schema))):
    release.mkdir()
    directory.mkdir()
    (release/"storage").symlink_to(directory)
record = dict(root=str(root), owner=owner, schema=schema, state="verified", storage=storage_identity(new),
              previousSchema="legacy", previousStorage=storage_identity(old))
prior, candidate = old, new
verify_rebuild_storage(schema,"legacy",schema,record)
prior, candidate = new, old
verify_rebuild_storage(schema,schema,"legacy",record)
for release in (old,new):
    link = release/"storage"
    original = link.resolve()
    link.unlink()
    link.symlink_to(root/"shared" if release==new else root/("storage-"+schema))
    try:
        verify_rebuild_storage(schema,schema,"legacy",record)
    except ValueError:
        pass
    else:
        raise AssertionError("Mismatched storage was accepted")
    link.unlink()
    link.symlink_to(original)
`)
}

func TestLegacyRollbackPreflightAndActivationGuard(t *testing.T) {
	db, err := ops.Assets.ReadFile("database.py")
	if err != nil {
		t.Fatal(err)
	}
	python(t, string(db)+"\n"+rebuildRunner+"\n"+`
root = Path.cwd()
old, new = root/"releases"/"old", root/"releases"/"new"
schema = "hbnew0123456789abcdef"
for release, directory in ((old, root/"storage"), (new, root/("storage-"+schema))):
    release.mkdir(parents=True)
    directory.mkdir()
    (release/"storage").symlink_to(directory)
(root/"current").symlink_to(new)
key = identity(str(root), schema)
record = dict(root=str(root), owner=new.owner(), schema=schema, state="verified",
              runtime=[key], migration=[key+"_ddl"])
def storage_receipt(s):
    assert s == schema
    return record.copy()
args = dict(root=str(root), owner=new.owner(), current=str(new), rollback=str(old),
            schema=schema, target="legacy", sourceRevision="b"*40, switchRevision="a"*40,
            legacyAnchor=str(old), legacy=True)
import contextlib, io
out = io.StringIO()
with contextlib.redirect_stdout(out):
`+"    "+strings.ReplaceAll(strings.TrimSpace(storagePreflight), "\n", "\n    ")+`
cfg["storagePin"] = json.loads(out.getvalue())
check_storage_pair()
assert "previousSchema" not in record
def reject(fn):
    try:
        fn()
    except (ValueError, KeyError):
        return
    raise AssertionError("Unsafe rollback accepted")
reject(lambda: rollback_storage_pin(record, False))
modern = dict(record, previousSchema="legacy", storage=storage_identity(new), previousStorage=storage_identity(old))
legacy_pin = cfg["storagePin"]
cfg["storagePin"] = rollback_storage_pin(modern, False)
record, saved = modern, record
check_storage_pair()
record = saved
reject(check_storage_pair)
cfg["storagePin"] = legacy_pin
for k,v in (("previousSchema","other"), ("previousSchema","legacy"), ("storage",[]), ("state","pending")):
    record[k] = v
    reject(check_storage_pair)
    del record[k]
    record["state"] = "verified"
for k in ("switchRevision", "legacyAnchor", "storagePin"):
    original = cfg[k]
    cfg[k] = "c"*40
    reject(check_storage_pair)
    cfg[k] = original
check_storage_pair()
(root/"storage").rename(root/"original")
(root/"storage").mkdir()
reject(check_storage_pair)
(old/"storage").unlink()
(old/"storage").symlink_to(root/("storage-"+schema))
reject(check_storage_pair)
`)
}
