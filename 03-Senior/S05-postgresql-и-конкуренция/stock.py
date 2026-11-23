"""Проверяем владельца блокировки и эффект проигравшей заявки."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import time

import psycopg
from postgres_lab import database


def attempt(conn, key, request, mode, observed):
    if mode == "locked-read":
        (n,) = conn.execute("SELECT qty FROM stock WHERE sku=%s FOR UPDATE", (key,)).fetchone()
        if n < 1:
            return []
    if mode == "stale":
        result = conn.execute(
            "UPDATE stock SET qty=%s WHERE sku=%s RETURNING qty", (observed - 1, key)
        )
    else:
        result = conn.execute(
            "UPDATE stock SET qty=qty-1 WHERE sku=%s AND qty>0 RETURNING qty", (key,)
        )
    rows = result.fetchall()
    if rows:
        conn.execute("INSERT INTO approvals VALUES(%s)", (request,))
    return rows


def race(dsn, key, mode, rollback):
    with psycopg.connect(dsn, autocommit=True) as admin:
        admin.execute("TRUNCATE stock,approvals")
        admin.execute("INSERT INTO stock VALUES(%s,1)", (key,))
        with psycopg.connect(dsn) as a, psycopg.connect(dsn) as b, ThreadPoolExecutor(1) as pool:
            (before_a,) = a.execute("SELECT qty FROM stock WHERE sku=%s", (key,)).fetchone()
            (before_b,) = b.execute("SELECT qty FROM stock WHERE sku=%s", (key,)).fetchone()
            attempt(a, key, "r1", mode, before_a)
            started = time.monotonic()
            future = pool.submit(attempt, b, key, "r2", mode, before_b)
            deadline = started + 10
            while time.monotonic() < deadline:
                (pids,) = admin.execute(
                    "SELECT pg_blocking_pids(%s)", (b.info.backend_pid,)
                ).fetchone()
                if a.info.backend_pid in pids:
                    break
                time.sleep(0.01)
            else:
                a.rollback()
                raise TimeoutError("вторая сессия не ждала первую")
            if rollback:
                a.rollback()
            else:
                a.commit()
            future.result(timeout=10)
            b.commit()
            elapsed = time.monotonic() - started
        (qty,) = admin.execute("SELECT qty FROM stock").fetchone()
        receipts = [r[0] for r in admin.execute("SELECT id FROM approvals ORDER BY id")]
        print(
            mode,
            "rollback" if rollback else "commit",
            "blocked_by_first=True",
            "qty",
            qty,
            "receipts",
            receipts,
            f"wait_window_ms={elapsed*1000:.1f}",
        )
        if qty + len(receipts) != 1:
            raise ValueError("продано больше начального остатка")
        winner = "r2" if rollback else "r1"
        if qty != 0 or receipts != [winner]:
            raise ValueError(f"ожидалась одна подтверждённая заявка {winner} и остаток 0")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("--broken", action="store_true")
    args = cli.parse_args()
    key = "A" if args.project == "shop" else "P1/MOEX"
    with database() as (_, dsn):
        with psycopg.connect(dsn) as conn:
            conn.execute("CREATE TABLE stock(sku text PRIMARY KEY,qty integer CHECK(qty>=0))")
            conn.execute("CREATE TABLE approvals(id text PRIMARY KEY)")
        if args.broken:
            race(dsn, key, "stale", False)
        for mode in ["conditional", "locked-read"]:
            for rollback in [False, True]:
                race(dsn, key, mode, rollback)


if __name__ == "__main__":
    main()
