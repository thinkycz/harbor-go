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
    if stmt.startswith("SELECT migration"):
        return "2025_01_01_000000_start"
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
