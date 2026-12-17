"""Prepare consistent database exports before Backrest takes a snapshot."""

import os
from pathlib import Path
import shutil
import sqlite3
import stat
import subprocess
import tempfile
import time
from contextlib import closing

SOURCE = Path("/source")
WORK = Path("/state/work")
DB_SUFFIXES = {".db", ".sqlite", ".sqlite3"}
SKIP_DIRS = {"cache", "log", "logs", "tmp", "transcodes", "jellyfin-cache", "backups"}
ADGUARD_STATS = Path("opt/homelab/admin/data/adguardhome/work/data/stats.db")
ADGUARD_SESSIONS = Path("opt/homelab/admin/data/adguardhome/work/data/sessions.db")
DB_ROOTS = (
    "opt/homelab/admin/data/dockge",
    "opt/homelab/admin/data/beszel/hub",
    "opt/homelab/admin/data/uptime-kuma",
    "opt/homelab/admin/data/npm",
    "opt/homelab/admin/data/wg-easy",
    "opt/homelab/admin/data/adguardhome",
    "opt/homelab/admin/data/matterbridge",
    "opt/homelab/freeflix/config",
    "opt/homelab/services/data/pufferpanel/config",
    "opt/homelab/bookorbit/data/app",
    "opt/homelab/services/data/pufferpanel/data",
)
REQUIRED_SQLITE = {
    "opt/homelab/admin/data/dockge/dockge.db",
    "opt/homelab/admin/data/beszel/hub/data.db",
    "opt/homelab/admin/data/beszel/hub/auxiliary.db",
    "opt/homelab/admin/data/uptime-kuma/kuma.db",
    "opt/homelab/admin/data/npm/data/database.sqlite",
    "opt/homelab/admin/data/wg-easy/wg-easy.db",
    "opt/homelab/freeflix/config/jellyfin/data/jellyfin.db",
    "opt/homelab/freeflix/config/prowlarr/prowlarr.db",
    "opt/homelab/freeflix/config/radarr/radarr.db",
    "opt/homelab/freeflix/config/seerr/db/db.sqlite3",
    "opt/homelab/freeflix/config/sonarr/sonarr.db",
    "opt/homelab/services/data/pufferpanel/data/pufferpanel.db",
}


def check_media_mask():
    mount = "/source/opt/homelab/freeflix/data"
    with open("/proc/self/mountinfo") as table:
        entries = [line.split(" - ", 1) for line in table]
    types = {after.split()[0] for before, after in entries if before.split()[4] == mount}
    if "tmpfs" not in types:
        raise RuntimeError("The media mount is not masked from the backup container")


def database_paths():
    def fail(error):
        raise error

    for relative_root in DB_ROOTS:
        root = SOURCE / relative_root
        if not root.is_dir():
            raise FileNotFoundError(relative_root)
        for directory, dirs, names in os.walk(root, onerror=fail):
            dirs[:] = [name for name in sorted(dirs) if name.lower() not in SKIP_DIRS]
            for name in sorted(names):
                path = Path(directory) / name
                if path.suffix.lower() not in DB_SUFFIXES:
                    continue
                if name.endswith(("-cache.db",)) or path.is_symlink() or not path.is_file():
                    continue
                if name in {"logs.db", "log.db"}:
                    continue
                yield path


def file_identity(path):
    info = path.stat()
    return info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns


def copy_database(source, target):
    uri = source.as_uri() + "?mode=ro"
    deadline = time.monotonic() + 120
    before = file_identity(source)
    journal_paths = [Path(str(source) + suffix) for suffix in ("-wal", "-journal")]

    def progress(_status, _remaining, _total):
        if time.monotonic() > deadline:
            raise TimeoutError(f"SQLite snapshot exceeded 120 seconds: {source.relative_to(SOURCE)}")

    def snapshot(conn, destination):
        with closing(sqlite3.connect(destination)) as output:
            conn.backup(output, progress=progress, sleep=0.1)
            if output.execute("PRAGMA quick_check").fetchall() != [("ok",)]:
                raise RuntimeError("SQLite quick_check failed")

    with closing(sqlite3.connect(uri, uri=True, timeout=5)) as database:
        try:
            database.execute("BEGIN")
            database.execute("SELECT count(*) FROM sqlite_schema").fetchone()
        except sqlite3.OperationalError:
            if any(path.exists() for path in journal_paths):
                raise
            with closing(sqlite3.connect(uri + "&immutable=1", uri=True)) as inactive:
                snapshot(inactive, target)
            if any(path.exists() for path in journal_paths) or before != file_identity(source):
                raise RuntimeError("SQLite changed during the inactive fallback")
        else:
            snapshot(database, target)

    info = source.stat()
    os.chown(target, info.st_uid, info.st_gid)
    target.chmod(stat.S_IMODE(info.st_mode))


def export_postgres(root):
    root.mkdir(mode=0o700)
    env = dict(os.environ, PGHOST="postgres", PGPORT="5432", PGCONNECT_TIMEOUT="10")
    for field in ("USER", "PASSWORD", "DB"):
        value = env[f"POSTGRES_{field}"]
        if not value:
            raise ValueError(f"POSTGRES_{field} is empty")
        env[f"PG{field if field != 'DB' else 'DATABASE'}"] = value
    dump = root / "bookorbit.dump"
    subprocess.run(
        ["pg_dump", "--no-password", "--format=custom", "--compress=none", "--file", dump],
        env=env, check=True, timeout=180, stdout=subprocess.DEVNULL,
    )
    subprocess.run(
        ["pg_dumpall", "--no-password", "--globals-only", "--file", root / "globals.sql"],
        env=env, check=True, timeout=120, stdout=subprocess.DEVNULL,
    )
    subprocess.run(["pg_restore", "--list", dump], check=True, timeout=30, stdout=subprocess.DEVNULL)


def main():
    os.umask(0o077)
    check_media_mask()
    with tempfile.TemporaryDirectory(prefix="prepare-", dir=WORK) as tmp:
        pending = Path(tmp) / "databases"
        copied = set()
        for source in database_paths():
            relative = source.relative_to(SOURCE)
            if relative == ADGUARD_SESSIONS:
                continue
            if relative == ADGUARD_STATS:
                target = pending / "files" / relative
                target.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
                before = file_identity(source)
                shutil.copy2(source, target)
                if file_identity(source) != before:
                    raise RuntimeError("AdGuard statistics changed during the copy")
                info = source.stat()
                os.chown(target, info.st_uid, info.st_gid)
                continue
            with source.open("rb") as stream:
                if stream.read(16) != b"SQLite format 3\0":
                    raise RuntimeError(f"Unrecognized database file: {relative}")
            target = pending / "sqlite" / relative
            target.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
            copy_database(source, target)
            copied.add(relative.as_posix())
        if missing := REQUIRED_SQLITE - copied:
            raise RuntimeError(f"Expected SQLite files missing: {sorted(missing)}")
        export_postgres(pending / "postgresql")
        ready = WORK / "databases"
        if ready.exists():
            shutil.rmtree(ready)
        pending.rename(ready)
    print(f"Prepared {len(copied)} SQLite snapshots and the PostgreSQL dump and roles.")


if __name__ == "__main__":
    main()
