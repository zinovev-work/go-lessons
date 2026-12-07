"""Загрузка оригинала и восстановление квитанции. Запускай в рабочей папке опыта."""
import argparse
import hashlib
from http.client import HTTPConnection
import os
from pathlib import Path
import sqlite3
from urllib.parse import quote, urlsplit

def digest(stream):
    h = hashlib.sha256()
    size = 0
    for block in iter(lambda: stream.read(65536), b""):
        size += len(block)
        h.update(block)
    return size, h.hexdigest()

def upload(db, endpoint, job, path, stop):
    key = "/reports/" + quote(job, safe="")
    with path.open("rb") as src:
        size, expected = digest(src)
    with db:
        db.execute("INSERT OR IGNORE INTO uploads VALUES(?,?,?, 'pending')", (job, size, expected))
    saved = db.execute("SELECT size,sha FROM uploads WHERE job=?", (job,)).fetchone()
    if saved != (size, expected):
        raise ValueError("другой оригинал для существующего задания")
    conn = HTTPConnection(endpoint.hostname, endpoint.port, timeout=10)
    try:
        conn.request("HEAD", key)
        head = conn.getresponse()
        head.read()
        if head.status == 404:
            with path.open("rb") as src:
                conn.request("PUT", key, src, {"Content-Length": str(size)})
                result = conn.getresponse()
                result.read()
                if result.status != 200:
                    raise RuntimeError(f"PUT {result.status}")
        elif head.status != 200:
            raise RuntimeError(f"HEAD {head.status}")
        if stop:
            raise SystemExit("объект записан, квитанция pending")
        conn.request("GET", key)
        result = conn.getresponse()
        if result.status != 200 or digest(result) != saved:
            raise ValueError("содержимое объекта расходится с квитанцией")
        with db:
            db.execute("UPDATE uploads SET status='ready' WHERE job=?", (job,))
        print(job, size, "ready")
    finally:
        conn.close()

if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("job")
    parser.add_argument("file", type=Path)
    parser.add_argument("--stop-after-put", action="store_true")
    args = parser.parse_args()
    with sqlite3.connect("archive.db") as db:
        db.execute("CREATE TABLE IF NOT EXISTS uploads(job TEXT PRIMARY KEY,size INTEGER,sha TEXT,status TEXT)")
        upload(db, urlsplit(os.environ["S3_ENDPOINT"]), args.job, args.file, args.stop_after_put)

