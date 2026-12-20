"""Copy-only v1 snapshot. Database names, SQL and object names come from the reviewed local baseline."""
from hashlib import sha256
import json
import re
import shutil

from catalogue import FORMAT, digest, dumps, tables
from checks import aggregates, ancestry

ROW_LIMIT = 5000
FILE_LIMIT = 40
MANIFEST = "snapshot.v1.json"


def identifiers(objects):
    for name, obj in objects["relation"].items():
        if not re.fullmatch(r"[a-z_][a-z0-9_]*", name):
            raise ValueError("unreviewed table identifier")
        if obj["kind"] not in ("r", "S", "v") or obj.get("parents") or any(
                "generated" in c for c in obj["columns"]):
            raise ValueError(f"{name}: new relation strategy needs an explicit migration rule")
        yield name, obj["kind"]


def measure(path):
    h = sha256()
    rows = 0
    with path.open("rb") as f:
        for line in f:
            if not line.endswith(b"\n") or line.rstrip(b"\r\n") == b"\\.":
                raise ValueError("invalid COPY record boundary")
            h.update(line)
            rows += 1
    return {"rows": rows, "sha256": h.hexdigest()}


def capture(db, database, schema, origin, objects, dest):
    """Single frozen snapshot, sorted independently of physical heap layout."""
    dest.mkdir(parents=True)
    names = list(identifiers(objects))
    sql = [f'BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY; SET LOCAL search_path TO "{schema}";']
    for name, kind in names:
        if kind == "r":
            sql.append(f"""\\copy (SELECT q.* FROM "{name}" AS q ORDER BY q::text COLLATE "C") TO '{name}.copy'""")
        elif kind == "S":
            sql.append(f"""SELECT json_build_array('{name}',last_value,is_called) FROM "{name}";""")
    raw = db.sql(database, "\n".join(sql + ["COMMIT;"]), cwd=dest)
    sequences = {name: [value, called] for name, value, called in map(json.loads, raw.splitlines())}
    return {"schema": digest(objects), "tables": {n: measure(dest / (n + ".copy")) for n in tables(objects)},
            "sequences": sequences,
            "finance": aggregates(db, database, schema, origin, objects),
            "inventory": ancestry(db, database, schema, origin)}


def validate(meta, objects, folder):
    names = dict(identifiers(objects))
    if (set(meta) != {"schema", "tables", "sequences", "finance", "inventory"} or meta["schema"] != digest(objects) or
            set(meta["tables"]) != set(tables(objects)) or
            set(meta["sequences"]) != {name for name, kind in names.items() if kind == "S"}):
        raise ValueError("wrong snapshot structure or origin")
    for name, state in meta["sequences"].items():
        seq = objects["relation"][name]["sequence"]
        if (len(state) != 2 or type(state[0]) is not int or type(state[1]) is not bool or
                not seq["min"] <= state[0] <= seq["max"]):
            raise ValueError(f"{name}: invalid sequence state")
    expected = {name + ".copy" for name in meta["tables"]}
    if {p.name for p in folder.iterdir()} != expected:
        raise ValueError("missing or extra table files")
    for name, report in meta["tables"].items():
        if measure(folder / (name + ".copy")) != report:
            raise ValueError(f"{name}: COPY checksum or count mismatch")


def save(dest, spec, sources):
    meta = {"format": FORMAT, "catalogue": digest(spec), "origins": sources}
    (dest / MANIFEST).write_text(dumps(meta) + "\n", encoding="utf-8", newline="\n")
    return sha256((dumps(meta) + "\n").encode("utf-8")).hexdigest()


def read(src, dest, spec, pin):
    """Only import inert local data. Never load supplied DDL, archive commands or paths from JSON."""
    if (src / MANIFEST).stat().st_size > 2_000_000:
        raise ValueError("oversized manifest")
    text = (src / MANIFEST).read_text(encoding="utf-8")
    if sha256(text.encode("utf-8")).hexdigest() != pin:
        raise ValueError("snapshot manifest pin mismatch")
    meta = json.loads(text)
    if (set(meta) != {"format", "catalogue", "origins"} or meta["format"] != FORMAT or
            meta["catalogue"] != digest(spec) or set(meta["origins"]) != set(spec["origins"])):
        raise ValueError("snapshot version, source set or reviewed catalogue mismatch")
    if {p.name for p in src.iterdir()} != {*spec["origins"], MANIFEST}:
        raise ValueError("unexpected snapshot members")
    for origin, entity in spec["origins"].items():
        source = src / origin
        target = dest / origin
        target.mkdir(parents=True)
        for file in source.iterdir():
            if (not file.is_file() or file.is_symlink() or
                    file.name not in {k + ".copy" for k in tables(entity["objects"])}):
                raise ValueError("unexpected snapshot file")
            shutil.copyfile(file, target / file.name)
        validate(meta["origins"][origin], entity["objects"], target)
    return meta["origins"]


def batches(folder, meta, work):
    """Bound retries by both rows and tables. Never split one escaped COPY record."""
    work.mkdir(parents=True, exist_ok=True)
    items, rows = [], 0
    for name, entry in sorted(meta["tables"].items()):
        path = folder / (name + ".copy")
        if rows + entry["rows"] > ROW_LIMIT or len(items) == FILE_LIMIT:
            if items:
                yield items
            items, rows = [], 0
        if entry["rows"] <= ROW_LIMIT:
            items.append((name, path, entry["rows"]))
            rows += entry["rows"]
            continue
        with path.open("rb") as f:
            offset = 0
            while offset < entry["rows"]:
                part = work / f"{name}-{offset}.copy"
                length = min(ROW_LIMIT, entry["rows"] - offset)
                with part.open("wb") as out:
                    for _ in range(length):
                        out.write(next(f))
                offset += length
                yield [(name, part, length)]
    if items:
        yield items
