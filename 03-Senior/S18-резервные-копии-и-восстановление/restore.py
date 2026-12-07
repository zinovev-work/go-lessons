"""Снимок, восстановление и чтение приложением Middle. Работает в копии проекта."""

import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import time
from zipfile import ZipFile
from urllib.request import Request, urlopen

import psycopg

sys.path.insert(0, str(next(Path(__file__).resolve().parents[1].glob("S07-*"))))
from postgres_lab import database


def endpoint():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@contextmanager
def serving(binary, port, dsn):
    proc = subprocess.Popen([binary], env={**os.environ, "DATABASE_URL": dsn})
    try:
        for _ in range(100):
            if proc.poll() is not None:
                raise RuntimeError("приложение завершилось при старте")
            try:
                with socket.create_connection(("127.0.0.1", port), 0.2):
                    break
            except OSError:
                time.sleep(0.05)
        else:
            raise TimeoutError("проверка готовности")
        yield f"http://127.0.0.1:{port}"
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)


def prepare(project, source, work):
    tree = work / "project"
    # Для магазина j29 сам является модулем, у инвестора go.mod в корне.
    if project == "shop":
        shutil.copytree(source / "labs/j29", tree)
        lab = tree
    else:
        (tree / "labs").mkdir(parents=True)
        for name in ["go.mod", "go.sum"]:
            shutil.copy(source / name, tree / name)
        lab = tree / "labs/m10"
        shutil.copytree(source / "labs/m10", lab)
    main = lab / "main.go"
    old = '":8080"' if project == "shop" else '"127.0.0.1:8082"'
    port = endpoint()
    src = main.read_text()
    if "ListenAndServe(listenAddress()," in src:
        old = "listenAddress()"
    if src.count(old) != 1:
        raise ValueError("проверь адрес ListenAndServe своей версии приложения")
    main.write_text(src.replace(old, json.dumps(f"127.0.0.1:{port}")))
    binary = work.resolve() / "app"
    subprocess.run(["go", "build", "-o", binary, "."], cwd=lab, check=True)
    return lab, binary, port


def read_state(dsn, shop):
    with psycopg.connect(dsn) as conn:
        if shop:
            orders = conn.execute(
                """SELECT a.request_key,o.id,o.quantity,p.price_kopecks
                    FROM attempts a JOIN api_orders o ON o.id=a.order_id JOIN products p ON p.sku=o.sku
                    ORDER BY a.request_key"""
            ).fetchall()
            (stock,) = conn.execute("SELECT stock FROM products WHERE sku='A'").fetchone()
            return orders, stock, sum(row[2] * row[3] for row in orders)
        ops = conn.execute(
            "SELECT account,op_id,cash_kopecks FROM imported_cash ORDER BY 1,2"
        ).fetchall()
        totals = dict(
            conn.execute(
                "SELECT account,sum(cash_kopecks)::bigint FROM imported_cash GROUP BY 1"
            ).fetchall()
        )
        return ops, totals, sum(totals.values())


def replay(base, shop, entry, source):
    key, account, file, digest = entry
    body = (source / file).read_bytes()
    if hashlib.sha256(body).hexdigest() != digest:
        raise ValueError("архив источника повреждён")
    path = "/orders" if shop else f"/portfolios/{account}/imports"
    token = "reserve" if not shop and account == "P2" else "demo"
    headers = {
        "Authorization": "Bearer " + token,
        "Idempotency-Key": key,
        "Content-Type": "application/json" if shop else "text/csv",
    }
    with urlopen(Request(base + path, data=body, headers=headers), timeout=5) as response:
        return json.load(response)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("student_project", type=Path)
    cli.add_argument("directory", type=Path)
    cli.add_argument("--skip-last", action="store_true")
    args = cli.parse_args()
    shop = args.project == "shop"
    work = args.directory.resolve()
    work.mkdir()
    lab, binary, port = prepare(args.project, args.student_project, work)
    archive = work / "archive"
    archive.mkdir()
    entries = []
    amounts = [2, 1, 3, 1]
    for i, n in enumerate(amounts):
        file = f"input-{i}"
        account = "P2" if i == 2 else "P1"
        body = (
            json.dumps({"sku": "A", "quantity": n}).encode()
            if shop
            else (f"op_id,cash_kopecks\nD{1 if i==2 else i+1},{[70,30,70,5][i]}\n".encode())
        )
        (archive / file).write_bytes(body)
        entries.append((f"k{i+1}", account, file, hashlib.sha256(body).hexdigest()))
    manifest = archive / "journal.json"
    manifest.write_text(json.dumps(entries[:3]))
    with database() as (name, dsn):
        with psycopg.connect(dsn, autocommit=True) as conn:
            for schema in ["schema.sql", "orders.sql", "attempts.sql"] if shop else ["schema.sql"]:
                conn.execute((lab / schema).read_text())
        dump = work / "snapshot.dump"
        with serving(binary, port, dsn) as live:
            first_receipt = replay(live, shop, entries[0], archive)
            point = read_state(dsn, shop)
            with dump.open("wb") as stream:
                subprocess.run(
                    ["docker", "exec", name, "pg_dump", "-Fc", "-U", "postgres", "postgres"],
                    stdout=stream,
                    check=True,
                )
            for entry in entries[1:3]:
                replay(live, shop, entry, archive)
            expected = read_state(dsn, shop)
        backup = work / "archive.zip"
        with ZipFile(backup, "x") as zip_file:
            for filename in ["journal.json", *(entry[2] for entry in entries[:3])]:
                zip_file.write(archive / filename, arcname=filename)
        started = time.monotonic()
        recovered_files = work / "recovered-files"
        recovered_files.mkdir()
        with ZipFile(backup) as zip_file:
            for filename in ["journal.json", "input-0", "input-1", "input-2"]:
                (recovered_files / filename).write_bytes(zip_file.read(filename))

        with psycopg.connect(dsn, autocommit=True) as conn:
            conn.execute("CREATE DATABASE recovered")
        target = dsn.replace("/postgres?", "/recovered?")
        with dump.open("rb") as stream:
            subprocess.run(
                [
                    "docker",
                    "exec",
                    "-i",
                    name,
                    "pg_restore",
                    "-e",
                    "-U",
                    "postgres",
                    "-d",
                    "recovered",
                ],
                stdin=stream,
                check=True,
            )
        if read_state(target, shop) != point:
            raise ValueError("снимок расходится с состоянием до второго запроса")
        print("snapshot", point)
        with serving(binary, port, target) as restored:
            journal = json.loads((recovered_files / "journal.json").read_text())
            replay_entries = journal[:-1] if args.skip_last else journal
            for entry in replay_entries:
                receipt = replay(restored, shop, entry, recovered_files)
                if entry[0] == entries[0][0] and receipt != first_receipt:
                    raise ValueError("повтор первого запроса вернул другую квитанцию")
            got = read_state(target, shop)
            print("replayed", got)
            if got != expected:
                raise ValueError(f"расхождение с источником: {expected}")
            if shop:
                with urlopen(restored + "/products/A", timeout=5) as response:
                    product = json.load(response)
                    if product["stock"] != got[1]:
                        raise ValueError("карточка и склад расходятся")
            result = replay(restored, shop, entries[3], archive)
            final = read_state(target, shop)
            if shop:
                wanted = (expected[0] + [("k4", 4, 1, 125)], 3, 875)
            else:
                wanted = (sorted(expected[0] + [("P1", "D4", 5)]), {"P1": 105, "P2": 70}, 175)
            if final != wanted:
                raise ValueError(f"после контрольной записи ожидалось {wanted}, получено {final}")
            print("write", result, f"recovery_ms={(time.monotonic()-started)*1000:.1f}")


if __name__ == "__main__":
    main()
