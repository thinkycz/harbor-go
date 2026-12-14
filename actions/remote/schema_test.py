import os, subprocess, tempfile
from pathlib import Path
from unittest.mock import patch

source = r"""<?php
declare(strict_types=1);
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration {
    public function up(): void {
        Schema::table('sales', static function (Blueprint $table): void {
            $table->string('notes')->nullable();
            $table->unsignedBigInteger('version')->default(0);
        });
    }
};"""
with tempfile.TemporaryDirectory() as repo:
    def git(*args):
        return subprocess.check_output(["git","-c","maintenance.auto=false","-c","gc.auto=0","-c","core.hooksPath=/dev/null","-c","commit.gpgSign=false","-c","user.email=test@example.com","-c","user.name=Harbor",*args],cwd=repo,text=True).strip()
    def commit():
        git("add",".")
        git("commit","-qm","fixture")
        return git("rev-parse","HEAD")
    git("init","-q","-b","main")
    db=Path(repo)/"database/migrations"
    db.mkdir(parents=True)
    first=db/"2025_01_01_000000_start.php"
    first.write_text("<?php")
    old=commit()
    assert migration_manifest(git,old,old)==""
    new=db/"2026_12_14_000001_add_columns.php"
    new.write_text(source)
    revision=commit()
    plan=json.loads(migration_manifest(git,old,revision))
    assert "ALGORITHM=INSTANT" in compile_schema(plan)[0][2][0][3]
    for invalid in [source.replace("nullable()","drop()"),source.replace("nullable()","default(9)"),
                    source.replace("sales","sales`;DROP"),source+"system('whoami');",source.replace("Schema::","DB::")]:
        new.write_text(invalid)
        try:
            migration_manifest(git,old,commit())
        except ValueError:
            continue
        raise AssertionError("unsafe migration accepted")
    new.unlink()
    new.symlink_to(first)
    try:
        migration_manifest(git,old,commit())
    except ValueError:
        pass
    else:
        raise AssertionError("symlink accepted")
    first.unlink()
    try:
        migration_manifest(git,old,commit())
    except ValueError:
        pass
    else:
        raise AssertionError("deletion accepted")
with patch("__main__.sql") as mock:
    try:
        with migration_access({"migration":["fixture"]}):
            raise RuntimeError()
    except RuntimeError:
        pass
    assert mock.call_count==2 and mock.call_args.args[0].endswith("ACCOUNT LOCK")

more = source.replace("table('sales'","create('invoices'").replace("$table->string('notes')->nullable();",
    "$table->id(); $table->foreignId('sale_id')->constrained('sales'); $table->timestamps(); $table->string('ref', 32)->index();")
plan["files"].append(dict(name="2026_12_14_000002_new_table",blocks=parse_migration(more)))
compiled=compile_schema(plan)
assert len(compiled)==2 and "FOREIGN KEY" in compiled[1][1] and "INDEX invoices_ref_index" in compiled[1][1]

for invalid in [more.replace("->constrained('sales')","->constrained('sales')->cascadeOnDelete()"),
                more.replace("timestamps()","raw('a')"), more.replace("invoices","migrations")]:
    try:
        compile_schema(dict(files=[dict(name=plan["files"][0]["name"],blocks=parse_migration(invalid))]))
    except ValueError:
        continue
    raise AssertionError("unapproved DDL accepted")

def partial(stmt):
    if stmt.startswith("SELECT CONCAT"):
        return "x"+b"2025_01_01_000000_start".hex().upper()
    if "triggers" in stmt:
        return "0"
    if "MAX(batch)" in stmt:
        return "1"
    if "engine" in stmt:
        return "InnoDB"
    if "columns" in stmt:
        return "1"
    raise AssertionError("wrote to a partially applied schema")
try:
    apply_schema(plan,partial)
except SchemaDrift:
    pass
else:
    raise AssertionError("schema drift accepted")

def offline(stmt):
    raise ConnectionError()
try:
    apply_schema(plan,offline)
except ConnectionError:
    pass
else:
    raise AssertionError("unavailable database accepted")

composite=more.replace("$table->timestamps();","$table->timestamps(); $table->softDeletes(); $table->ulid('tracking'); $table->unsignedSmallInteger('priority'); $table->unique(['tracking', 'priority']);")
def compile_new(text):
    return compile_schema(dict(files=[dict(name=plan["files"][0]["name"],blocks=parse_migration(text))]))[0][1]
review=compile_new(composite)
assert "UNIQUE INDEX invoices_tracking_priority_unique" in review and "deleted_at TIMESTAMP NULL" in review
for key in ["missing","tracking","priority;delete"]:
    try:
        compile_new(composite.replace(", 'priority']",", '"+key+"']"))
    except ValueError:
        continue
    raise AssertionError("invalid index fields accepted")

with tempfile.TemporaryDirectory() as repo:
    git("init","-q","-b","main")
    db=Path(repo)/"database/migrations"
    db.mkdir(parents=True)
    first=db/"2025_01_01_000000_base.php"
    first.write_text(source)
    old=commit()
    first.write_text(source+"\n// Changed")
    token=db/"2026_12_14_000001_create_tokens.php"
    token.write_text(more.replace("constrained('sales')","constrained()->cascadeOnDelete()").replace("    }\n};","    }\n public function down(): void {throw new LogicException('keep');}\n};"))
    new=commit()
    try:
        migration_manifest(git,old,new)
    except SchemaDrift:
        assert [x["code"] for x in migration_blockers(git,old,new)]==["history_changed","implicit_foreign_key","foreign_key_action","rollback_body"]
    else:
        raise AssertionError("historical migrations must stay immutable")
    first.write_text(source)
    token.write_text(more)
    assert "FOREIGN KEY" in migration_manifest(git,old,commit())

# Database-only history must be exact and inert, including when only the manifest changes.
with tempfile.TemporaryDirectory() as repo:
    git("init","-q","-b","main")
    db=Path(repo)/"database/migrations"
    db.mkdir(parents=True)
    original=[f"2020_01_01_{i:06d}_existing" for i in range(43)]
    for name in original:
        (db/(name+".php")).write_text(source)
    base=commit()
    manifest=db.parent/"harbor-legacy-migrations.json"
    legacy=[f"2019_01_01_{i:06d}_historical" for i in range(6)]
    entries=original+legacy

    def declare(names):
        manifest.write_text(json.dumps(dict(version=1,migrations=names)))
        return commit()

    def must_reject(fn):
        try:
            fn()
        except SchemaDrift:
            return
        raise AssertionError("invalid legacy history accepted")

    def ledger_query(names):
        def query(stmt):
            if stmt.startswith("SELECT CONCAT"):
                return "\n".join("x"+n.encode().hex().upper() for n in names)
            if "triggers" in stmt:
                return "0"
            raise AssertionError("unexpected statement on a read-only check")
        return query

    declared=declare(legacy)
    only=json.loads(migration_manifest(git,base,declared))
    assert only["files"]==[] and only["legacy"]["changed"] and all(n in only["review"][0] for n in legacy)
    apply_schema(only,ledger_query(entries))
    for wrong in [entries[:-1],entries[1:],entries+[entries[0]],entries+["unexpected"],
                  entries[:-1]+[entries[0]],entries[:-1]+["unexpected"],entries[:-1]+[entries[-1]+" "],
                  entries[:-1]+[entries[-1]+"\n"], entries+[""]]:
        must_reject(lambda:apply_schema(only,ledger_query(wrong)))
    for invalid in [[],legacy+[legacy[0]],legacy+[original[0]],["../secret"],[True],[legacy[0]+".php"]]:
        bad=declare(invalid)
        must_reject(lambda:migration_manifest(git,base,bad))
    for raw in ['{"version":1,"version":1,"migrations":[]}', '{"version":2}',"not json"," "*8193]:
        manifest.write_text(raw)
        bad=commit()
        must_reject(lambda:migration_manifest(git,base,bad))
    manifest.unlink()
    removed=commit()
    must_reject(lambda:migration_manifest(git,declared,removed))
    manifest.symlink_to("migrations")
    linked=commit()
    must_reject(lambda:migration_manifest(git,base,linked))
    manifest.unlink()
    shortened=declare(legacy[:-1])
    must_reject(lambda:migration_manifest(git,declared,shortened))
    changed=declare(legacy)
    assert json.loads(migration_manifest(git,shortened,changed))["legacy"]["changed"]
    token="2026_01_01_000000_create_tokens"
    (db/(token+".php")).write_text(more)
    candidate=commit()
    planned=json.loads(migration_manifest(git,base,candidate))
    assert planned["legacy"]["expectedBefore"]==49 and planned["legacy"]["expectedAfter"]==50
    assert [f["name"] for f in planned["files"]]==[token]
    assert not json.loads(migration_manifest(git,declared,candidate))["legacy"]["changed"]
    overlap=declare(legacy+[token])
    must_reject(lambda:migration_manifest(git,base,overlap))
