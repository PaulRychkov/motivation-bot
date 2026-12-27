import os
import shutil
import sqlite3
import sys
import time

out = sys.argv[1]
os.makedirs(out, exist_ok=True)
appdata = os.environ["APPDATA"]


def stamp(path):
    return os.stat(path).st_mtime_ns if os.path.exists(path) else 0


def copy(source, target):
    for attempt in range(5):
        before = stamp(source)
        shutil.copyfile(source, target)
        if os.path.exists(source + "-wal"):
            shutil.copyfile(source + "-wal", target + "-wal")
        if stamp(source) == before:
            return attempt + 1
        time.sleep(2)
    raise SystemExit("main database keeps changing: " + source)


for folder, name in (("tasks-desktop", "tasks.db"), ("pomodoro", "pomodoro.db")):
    target = os.path.join(out, name)
    for leftover in (target, target + "-wal", target + "-shm"):
        if os.path.exists(leftover):
            os.remove(leftover)
    tries = copy(os.path.join(appdata, folder, name), target)
    db = sqlite3.connect(target)
    check = db.execute("pragma integrity_check").fetchone()[0]
    db.execute("pragma wal_checkpoint(truncate)")
    db.execute("pragma journal_mode=delete")
    db.close()
    if check != "ok":
        raise SystemExit(name + " copy is damaged: " + check)
    print(name, "tries", tries, "bytes", os.path.getsize(target))
