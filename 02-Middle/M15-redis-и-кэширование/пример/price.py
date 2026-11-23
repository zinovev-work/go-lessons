"""Чтение одной цены. Источник SQLite, кэш с TTL в учебном Redis."""
import json
import os
import sqlite3
import subprocess
import sys

def redis(*args):
    result = subprocess.run(["docker", "exec", os.environ["CACHE_CONTAINER"],
                             "redis-cli", "--json", *args],
                            check=True, timeout=2, capture_output=True, text=True)
    return json.loads(result.stdout)

def read(db, sku, currency):
    key = f"price:{sku}:{currency}"
    try:
        value = redis("GET", key)
        if value is not None:
            return int(value), "hit"
        reason = "miss"
    except (subprocess.SubprocessError, OSError):
        reason = "unavailable"

    row = db.execute("SELECT amount FROM prices WHERE sku=? AND currency=?",
                     (sku, currency)).fetchone()
    if row is None:
        return None, f"{reason}/absent"
    if reason == "miss":
        try:
            redis("SET", key, str(row[0]), "EX", "5")
        except (subprocess.SubprocessError, OSError):
            reason = "unavailable"
    return row[0], reason

if __name__ == "__main__":
    with sqlite3.connect("source.db") as db:
        price, source = read(db, *sys.argv[1:])
        print(source, "NULL" if price is None else price)

