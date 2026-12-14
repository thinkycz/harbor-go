"""Compile a restricted Laravel migration grammar. Never execute repository PHP as the DDL user."""
import hashlib
import json
import re

_identifier = r"[a-z][a-z0-9_]{0,62}"
_migration = r"[0-9]{4}_[0-9]{2}_[0-9]{2}_[0-9]{6}_[a-z0-9_]{1,90}"
_types = {"string":"VARCHAR(255)", "text":"TEXT", "integer":"INT", "unsignedBigInteger":"BIGINT UNSIGNED",
          "boolean":"TINYINT(1)", "timestamp":"TIMESTAMP", "date":"DATE", "dateTime":"DATETIME", "json":"JSON",
          "bigInteger":"BIGINT","unsignedInteger":"INT UNSIGNED","uuid":"CHAR(36)","time":"TIME",
          "tinyInteger":"TINYINT","unsignedTinyInteger":"TINYINT UNSIGNED",
          "smallInteger":"SMALLINT","unsignedSmallInteger":"SMALLINT UNSIGNED",
          "mediumInteger":"MEDIUMINT","unsignedMediumInteger":"MEDIUMINT UNSIGNED",
          "mediumText":"MEDIUMTEXT","longText":"LONGTEXT","ulid":"CHAR(26)"}

class SchemaDrift(ValueError):
    pass

def check_schema(ok):
    if not ok:
        raise SchemaDrift("Verify column definitions and Laravel history before retrying")

def ident(name):
    check_schema(re.fullmatch(_identifier,name))
    return "`"+name+"`"

def parse_migration(source):
    wrapper = re.fullmatch(r"""<\?php\s+(?:declare\(strict_types=1\);\s+)?
        use\s+Illuminate\\Database\\Migrations\\Migration;\s+
        use\s+Illuminate\\Database\\Schema\\Blueprint;\s+
        (?:use\s+Illuminate\\Support\\Facades\\DB;\s+)?
        use\s+Illuminate\\Support\\Facades\\Schema;\s+
        return\s+new\s+class\s+extends\s+Migration\s*\{\s*
        (?:/\*\*[a-zA-Z0-9.*\s,-]+\*/\s*)?
        public\s+function\s+up\(\)\s*:\s*void\s*\{(.*)\}\s*\};\s*""",source,re.X|re.S|re.ASCII)
    check_schema(wrapper)
    body = re.sub(r"\}\s*public\s+function\s+down\(\)\s*:\s*void\s*\{\s*$","",wrapper[1]).strip()
    blocks=[]
    while body:
        block=re.match(r"Schema::(create|table)\('([a-z0-9_]+)',\s*(?:static\s+)?function\s*\(Blueprint\s+\$table\)\s*:\s*void\s*\{([^{}]+)\}\);",body)
        if not block:
            break
        op, table, statements=block.groups()
        check_schema(statements.strip().endswith(";"))
        parts=[s.strip() for s in statements.strip()[:-1].split(";")]
        blocks.append(dict(op=op,table=table,parts=parts))
        body=body[block.end():].strip()
    check_schema(blocks and len(blocks)<=6)
    if body:
        match=re.fullmatch(r"""DB::table\('(\w+)'\)->update\(\[\s*'(\w+)'\s*=>\s*DB::raw\('\(SELECT ROUND\(SUM\(ABS\(COALESCE\((\w+), (\w+)\)\)\), ([0-9])\) FROM (\w+) WHERE (\w+) = (\w+)\.id\)'\),?\s*\]\);""",body,re.ASCII)
        check_schema(match and match[1]==match[8] and "Facades\\DB;" in source)
        blocks.append(dict(op="sum",table=match[1],parts=list(match.groups()[1:7])))
    return blocks

LEGACY_PATH = "database/harbor-legacy-migrations.json"


class LegacyHistoryError(SchemaDrift):
    pass


def legacy_history(git, revision):
    entry = git("ls-tree", revision, "--", LEGACY_PATH)
    if not entry:
        return "", []
    try:
        mode, kind, blob, path = entry.split()
        check_schema((mode, kind, path) == ("100644", "blob", LEGACY_PATH))
        check_schema(0 < int(git("cat-file", "-s", blob)) <= 8192)

        def unique_object(pairs):
            obj = dict(pairs)
            check_schema(len(obj) == len(pairs))
            return obj

        data = json.loads(git("cat-file", "blob", blob), object_pairs_hook=unique_object)
        check_schema(isinstance(data, dict) and set(data) == {"version", "migrations"})
        check_schema(type(data["version"]) is int and data["version"] == 1)
        names = data["migrations"]
        check_schema(isinstance(names, list) and 1 <= len(names) <= 64)
        check_schema(all(isinstance(n, str) and re.fullmatch(_migration, n) for n in names))
        check_schema(len(set(names)) == len(names))
        return blob, sorted(names)
    except (ValueError, RecursionError) as err:
        raise LegacyHistoryError("Invalid legacy migration manifest") from err


def migration_manifest(git, old, new):
    def tree(rev):
        result = {}
        for line in git("ls-tree","-r",rev,"--","database/migrations").splitlines():
            mode, kind, digest, path = line.split()
            check_schema(mode=="100644" and kind=="blob")
            result[path]=digest
        return result
    before, after = tree(old), tree(new)
    prior_blob, prior_legacy = legacy_history(git, old)
    blob, legacy = legacy_history(git, new)
    if not set(prior_legacy).issubset(legacy) or any(path.split("/")[-1][:-4] in legacy for path in after if path.endswith(".php")):
        raise LegacyHistoryError("Legacy entries cannot be removed or represented by migration files")
    if before==after and blob==prior_blob:
        return ""
    check_schema(before.items() <= after.items() and len(after)-len(before)<=6)
    ledger = sorted(f.split("/")[-1][:-4] for f in before if f.endswith(".php"))
    check_schema(ledger and len(ledger)==len(set(ledger)))
    ledger = sorted(ledger + legacy)
    files=[]
    for path in sorted(after.keys()-before.keys()):
        check_schema(re.fullmatch(r"database/migrations/"+_migration+r"\.php",path))
        name=path.split("/")[-1][:-4]
        check_schema(name>ledger[-1] and int(git("cat-file","-s",after[path]))<=8192)
        blocks=parse_migration(git("cat-file","blob",after[path]))
        files.append(dict(name=name,blob=after[path],blocks=blocks))
    plan=dict(previous=old,revision=new,files=files,ledger=hashlib.sha256("\n".join(ledger).encode()).hexdigest())
    plan["review"]=[entry[1] for entry in compile_schema(plan)]
    if legacy:
        plan["legacy"] = dict(blob=blob, names=legacy, changed=prior_blob!=blob,
                              expectedBefore=len(ledger), expectedAfter=len(ledger)+len(files))
        label = "Approve legacy migration history" if prior_blob!=blob else "Declared legacy history"
        summary = f"{label} · {len(legacy)} database-only entries. Require exactly {len(ledger)} before and {len(ledger)+len(files)} after. Never replay these entries."
        if prior_blob!=blob:
            summary += "\n"+"\n".join(legacy)
        plan["review"].insert(0,summary)
    if len("\n".join(plan["review"]))>1200 and legacy:
        raise LegacyHistoryError("Split the review into smaller changes")
    check_schema(len("\n".join(plan["review"]))<=1200)
    return json.dumps(plan,sort_keys=True,separators=(",",":"))

def compile_schema(plan):
    result=[]
    seen=set()
    for file in plan["files"]:
        check_schema(re.fullmatch(_migration,file["name"]))
        statements=[]
        review=[file["name"]]
        decimals={}
        for block in file["blocks"]:
            op, table, parts=block["op"],block["table"],block["parts"]
            check_schema(table!="migrations")
            t=ident(table)
            if op=="sum":
                field,a,b,scale,source,key=parts
                check_schema(decimals.get((table,field))==scale and source!=table and re.fullmatch("[0-9]",scale))
                expr=f"(SELECT ROUND(SUM(ABS(COALESCE({ident(a)}, {ident(b)}))), {scale}) FROM {ident(source)} WHERE {ident(source)}.{ident(key)}={t}.`id`)"
                statements.append(("sum",table,field,f"UPDATE {t} SET {ident(field)}={expr} WHERE {ident(field)} IS NULL",expr))
                review.append(f"Backfill {table}.{field} from {source} by {key} = {table}.id · sum absolute {a} falling back to {b}, rounded to {scale} places")
                continue
            check_schema(op in ("create","table") and table not in seen and 1<=len(parts)<=16)
            seen.add(table)
            create=op=="create"
            columns=[]
            indexes=[]
            fields=[]
            for stmt in parts:
                if stmt=="$table->id()" and create:
                    fields.append("id")
                    columns.append("`id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY")
                    continue
                if stmt=="$table->softDeletes()" and create:
                    fields.append("deleted_at")
                    columns.append("`deleted_at` TIMESTAMP NULL")
                    continue
                if stmt=="$table->timestamps()" and create:
                    fields.extend(["created_at","updated_at"])
                    columns.extend(["`created_at` TIMESTAMP NULL","`updated_at` TIMESTAMP NULL"])
                    continue
                fk=re.fullmatch(r"\$table->foreignId\('(\w+)'\)(->nullable\(\))?->constrained\('(\w+)'\)",stmt)
                if fk and create:
                    field,nullable,parent=fk.groups()
                    check_schema(parent not in ("migrations",table))
                    fields.append(field)
                    columns.append(ident(field)+" BIGINT UNSIGNED "+("NULL" if nullable else "NOT NULL"))
                    indexes.append(f"FOREIGN KEY ({ident(field)}) REFERENCES {ident(parent)} (`id`)")
                    continue
                multi=re.fullmatch(r"\$table->(index|unique)\(\[\s*('\w+'(?:,\s*'\w+'){1,3})\s*\]\)",stmt)
                if multi and create:
                    keys=re.findall(r"'(\w+)'",multi[2])
                    check_schema(len(keys)==len(set(keys)) and all(k in fields for k in keys))
                    label=ident(table+"_"+"_".join(keys)+"_"+multi[1])
                    indexes.append(("UNIQUE " if multi[1]=="unique" else "")+"INDEX "+label+" ("+", ".join(ident(k) for k in keys)+")")
                    continue
                idx=re.fullmatch(r"\$table->index\('(\w+)'\)",stmt)
                if idx:
                    check_schema(idx[1] in fields)
                    indexes.append(f"INDEX {ident(table+'_'+idx[1]+'_index')} ({ident(idx[1])})")
                    continue
                col=re.fullmatch(r"\$table->([a-zA-Z]+)\('(\w+)'(?:,\s*([0-9]{1,3})(?:,\s*([0-9]{1,2}))?)?\)(->nullable\(\)|->default\(0\))?(->unique\(\)|->index\(\))?",stmt)
                check_schema(col)
                kind,field,n,m,mode,idx=col.groups()
                fields.append(field)
                check_schema(create or mode)
                if kind=="decimal":
                    check_schema(n and m and 0<=int(m)<=min(30,int(n)) and 1<=int(n)<=65)
                    typ=f"DECIMAL({int(n)},{int(m)})"
                    if mode=="->nullable()" and not create and not idx:
                        decimals[table,field]=m
                elif kind in ("char","string") and n and not m:
                    check_schema(1<=int(n)<=255)
                    typ=("CHAR" if kind=="char" else "VARCHAR")+f"({int(n)})"
                else:
                    check_schema(not n and not m and kind in _types)
                    typ=_types[kind]
                check_schema(mode!="->default(0)" or kind in ("integer","unsignedBigInteger","boolean","bigInteger","unsignedInteger"))
                suffix="NULL" if mode=="->nullable()" else "NOT NULL"+(" DEFAULT 0" if mode else "")
                columns.append(f"{ident(field)} {typ} {suffix}")
                if idx:
                    unique=idx=="->unique()"
                    check_schema(create or not unique or mode=="->nullable()")
                    label=table+"_"+field+("_unique" if unique else "_index")
                    indexes.append(("UNIQUE " if unique else "")+f"INDEX {ident(label)} ({ident(field)})")
            check_schema(fields and len(fields)==len(set(fields)))
            if create:
                ddl=f"CREATE TABLE {t} ("+", ".join(columns+indexes)+") ENGINE=InnoDB"
            else:
                ddl=f"ALTER TABLE {t} "+", ".join("ADD COLUMN "+c for c in columns)+", ALGORITHM=INSTANT"
            statements.append((op,table,fields,ddl,indexes))
            review.append(("Create " if create else "Extend ")+table+" · "+", ".join(columns+indexes).replace("`",""))
        result.append((file["name"],"\n".join(review),statements))
    return result

class LedgerMismatch(SchemaDrift):
    pass


def apply_schema(plan, query):
    compiled=compile_schema(plan)
    def rows():
        # A sentinel preserves empty values through client whitespace trimming.
        raw=query("SELECT CONCAT('x',HEX(migration)) FROM migrations").splitlines()
        if not all(re.fullmatch(r"x(?:[0-7][A-F0-9])+", row) for row in raw):
            raise LedgerMismatch()
        names=[bytes.fromhex(row[1:]).decode("ascii") for row in raw]
        if len(names)!=len(set(names)) or any("\n" in n or "\r" in n for n in names):
            raise LedgerMismatch()
        return sorted(names)
    before=rows()
    if not before or hashlib.sha256("\n".join(before).encode()).hexdigest()!=plan["ledger"]:
        raise LedgerMismatch()
    check_schema(query("SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema=DATABASE() AND event_object_table='migrations'")=="0")
    if not compiled:
        return
    batch=int(query("SELECT MAX(batch) FROM migrations"))+1
    def count(table,fields):
        names=",".join("'"+f+"'" for f in fields)
        return int(query(f"SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='{table}' AND column_name IN ({names})"))
    for name,_,steps in compiled:
        check_schema(name not in before)
        for op,table,fields,ddl,extra in steps:
            if op=="sum":
                check_schema(query(f"SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema=DATABASE() AND event_object_table='{table}'")=="0")
                check_schema(query(f"SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='{table}' AND extra LIKE '%on update%'")=="0")
            else:
                exists=query(f"SELECT engine FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='{table}'")
                check_schema((exists=="InnoDB" if op=="table" else not exists) and count(table,fields)==0)
    for name,_,steps in compiled:
        for op,table,fields,ddl,extra in steps:
            query("SET SESSION lock_wait_timeout=5; SET SESSION innodb_lock_wait_timeout=5; "+ddl)
            if op=="sum":
                check_schema(query(f"SELECT COUNT(*) FROM {ident(table)} WHERE NOT ({ident(fields)} <=> {extra})")=="0")
            else:
                check_schema(count(table,fields)==len(fields))
                if op=="table" and extra:
                    query(f"SET SESSION lock_wait_timeout=5; ALTER TABLE {ident(table)} "+", ".join("ADD "+i for i in extra)+", ALGORITHM=INPLACE, LOCK=NONE")
        query(f"INSERT INTO migrations(migration,batch) VALUES ('{name}',{batch})")
        before.append(name)
        check_schema(rows()==sorted(before))

def reviewed_schema(project, cfg, plan):
    schema = cfg["runtimeSchema"]
    key = identity(project["root"],schema)
    check_schema(key==cfg["runtimeAccount"])
    with open(VAULT/"admin.lock","a") as lock:
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        receipt=VAULT/(key+".json")
        check_schema(receipt.resolve()==receipt and not receipt.stat().st_uid and not receipt.stat().st_mode&0o077)
        record=json.loads(receipt.read_text())
        check_schema((record["state"],record["root"],record["schema"],record["owner"],record["runtime"][0],record["migration"][0])==
                     ("verified",project["root"],schema,project["owner"],key,key+"_ddl"))
        verify_accounts(record)
        # A schema-scoped login without TRIGGER cannot see every trigger.
        for _,_,steps in compile_schema(plan):
            for op,table,*_ in steps:
                if op=="sum":
                    check_schema(sql(f"SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema='{schema}' AND event_object_table='{table}'")=="0")
        check_schema(sql(f"SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema='{schema}' AND event_object_table='migrations'")=="0")
        if not plan["files"]:
            apply_schema(plan,lambda stmt:sql(f"USE `{schema}`; "+stmt,*record["runtime"]))
            return
        with migration_access(record):
            apply_schema(plan,lambda stmt:sql(f"USE `{schema}`; "+stmt,*record["migration"]))
        verify_accounts(record)

# Advisory diagnostics only. A release always requires the original full manifest.
def migration_blockers(git, old, new):
    def tree(rev):
        result={}
        for line in git("ls-tree","-r",rev,"--","database/migrations").splitlines():
            mode, kind, digest, path=line.split()
            check_schema(mode=="100644" and kind=="blob")
            result[path]=digest
        return result
    before, after=tree(old),tree(new)
    errors=[]
    def add(code,path=""):
        if len(errors)>=24:
            return
        safe=path if re.fullmatch(r"database/migrations/"+_migration+r"\.php",path) else ""
        errors.append(dict(code=code,path=safe))
    for path in sorted(before):
        if after.get(path)!=before[path]:
            add("history_changed" if path in after else "history_removed",path)
    added=sorted(after.keys()-before.keys())
    if len(added)>6:
        add("too_many_migrations")
    for path in added[:6]:
        if not re.fullmatch(r"database/migrations/"+_migration+r"\.php",path):
            add("migration_filename")
            continue
        if path<=max((p for p in before if p.endswith(".php")),default=""):
            add("migration_order",path)
        if int(git("cat-file","-s",after[path]))>8192:
            add("migration_size",path)
            continue
        source=git("cat-file","blob",after[path])
        try:
            compile_schema(dict(files=[dict(name=path.split("/")[-1][:-4],blocks=parse_migration(source))]))
        except ValueError:
            count=len(errors)
            if re.search(r"->constrained\(\s*\)",source):
                add("implicit_foreign_key",path)
            if re.search(r"->(?:cascadeOnDelete|cascadeOnUpdate|onDelete|onUpdate)\(",source):
                add("foreign_key_action",path)
            if re.search(r"function\s+down\(\)\s*:\s*void\s*\{\s*[^}\s]",source):
                add("rollback_body",path)
            if len(errors)==count:
                add("unsupported_migration",path)
    return errors or [dict(code="migration_batch",path="")]
