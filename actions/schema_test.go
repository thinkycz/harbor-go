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
