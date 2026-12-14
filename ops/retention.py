"""Shared release retention, embedded in both remote runners."""
import os
import re
import shutil
import subprocess
from pathlib import Path


def prune_releases(base, active, previous, uid, postgres=False, anchor=None):
    current = base.parent / "current"
    if (base.resolve(strict=True) != base or not current.is_symlink()
            or current.resolve(strict=True) != active or active.parent != base
            or not shutil.rmtree.avoids_symlink_attacks):
        raise ValueError("Unverified release layout")
    pattern = r"[0-9]{16,20}-[a-f0-9]{12}" if postgres else r"(?:harbor-[a-f0-9]{32}|[0-9]{6,12})"
    entries = []
    for path in base.iterdir():
        if not re.fullmatch(pattern, path.name):
            continue
        if path.is_symlink() or not path.is_dir() or path.stat().st_uid != uid:
            raise ValueError("Unexpected release owner or link")
        created = int(subprocess.check_output(["stat", "-c", "%W", path]))
        if created <= 0:
            raise ValueError("Release creation date unavailable")
        entries.append((created, path))
    entries.sort(reverse=True)
    keep = {active}
    if anchor:
        keep.add(Path(anchor))
    if previous:
        keep.add(previous)
    if not keep.issubset({p for _, p in entries}):
        raise ValueError("Review recovery mapping")
    for _, path in entries:
        if len(keep) < 3:
            keep.add(path)
    expired = [p for _, p in entries if p not in keep]
    if not expired:
        return 0
    mounts = [Path(row.split()[4]) for row in Path("/proc/self/mountinfo").read_text().splitlines()]
    for path in expired:
        if any(m == path or path in m.parents for m in mounts):
            raise ValueError("Release contains a mount")
        for name in (".env", "storage", "public/storage", "public/uploads", "uploads", "backups", ".harbor-backups"):
            item = path / name
            if not item.is_symlink() and item.exists():
                raise ValueError("Review unshared data")
        if any(path.glob("database/*.sqlite*")):
            raise ValueError("Review local database")
        if not postgres and not (path / ".git").is_dir():
            raise ValueError("Unknown release")
    for path in [base.parent, *keep]:
        for link in [*path.iterdir(), path / "public/storage"]:
            if link.is_symlink() and any(link.resolve().is_relative_to(d) for d in expired):
                raise ValueError("Release still referenced")
    for path in expired:
        if current.resolve(strict=True) != active or path.resolve(strict=True) != path:
            raise ValueError("Release layout changed")
        shutil.rmtree(path)
    return len(expired)
