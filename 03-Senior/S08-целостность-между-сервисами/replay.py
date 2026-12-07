"""Два владельца данных и устойчивый журнал доставок. Python 3.9+."""

import argparse
from pathlib import Path
import sqlite3
import subprocess
import sys


def rows(db, query):
    return db.execute(query).fetchall()


def run(project, directory, action, broken):
    source = sqlite3.connect(directory / "source.db")
    broker = sqlite3.connect(directory / "broker.db")
    sink = sqlite3.connect(directory / "sink.db")
    try:
        if action == "init":
            source.executescript(
                """
                CREATE TABLE orders(id TEXT PRIMARY KEY, order_id TEXT NOT NULL, owner TEXT, delta INTEGER);
                CREATE TABLE outbox(id TEXT PRIMARY KEY, sent INTEGER DEFAULT 0);
            """
            )
            broker.execute(
                "CREATE TABLE log(pos INTEGER PRIMARY KEY, id TEXT, owner TEXT, delta INTEGER)"
            )
            sink.executescript(
                """
                CREATE TABLE inbox(id TEXT PRIMARY KEY, owner TEXT, delta INTEGER);
                CREATE TABLE balance(owner TEXT PRIMARY KEY, amount INTEGER);
            """
            )
            events = (
                [("e7", "A", -2)]
                if project == "shop"
                else [("P1/D1", "P1", 70), ("P1/D2", "P1", 70), ("P2/D1", "P2", 70)]
            )
            with source:
                for event in events:
                    source.execute(
                        "INSERT INTO orders VALUES(?,?,?,?)",
                        (event[0], "O7" if project == "shop" else event[0], *event[1:]),
                    )
                    source.execute("INSERT INTO outbox(id) VALUES(?)", event[:1])
            with sink:
                for owner in sorted({e[1] for e in events}):
                    sink.execute(
                        "INSERT INTO balance VALUES(?,?)", (owner, 5 if project == "shop" else 0)
                    )
        elif action.startswith("publish"):
            for event in rows(
                source,
                "SELECT id,owner,delta FROM orders JOIN outbox USING(id) WHERE NOT sent ORDER BY id",
            ):
                with broker:
                    broker.execute("INSERT INTO log(id,owner,delta) VALUES(?,?,?)", event)
                if action.endswith("crash"):
                    print("publish committed, sent=0", event[0], flush=True)
                    return 75
                with source:
                    source.execute("UPDATE outbox SET sent=1 WHERE id=?", event[:1])
        elif action.startswith("consume"):
            offset = directory / "offset"
            last = int(offset.read_text()) if offset.exists() else 0
            for pos, event, owner, delta in broker.execute(
                "SELECT * FROM log WHERE pos>? ORDER BY pos", (last,)
            ):
                with sink:
                    inserted = sink.execute(
                        "INSERT INTO inbox VALUES(?,?,?) ON CONFLICT(id) DO NOTHING",
                        (event, owner, delta),
                    ).rowcount
                    if not inserted and sink.execute(
                        "SELECT owner,delta FROM inbox WHERE id=?", (event,)
                    ).fetchone() != (owner, delta):
                        raise ValueError("содержимое события изменилось")
                    if inserted or broken:
                        changed = sink.execute(
                            "UPDATE balance SET amount=amount+? WHERE owner=?", (delta, owner)
                        ).rowcount
                        if changed != 1:
                            raise ValueError(f"нет строки баланса для {owner}")
                if action.endswith("crash"):
                    print("effect committed, offset=", last, "id=", event, flush=True)
                    return 75
                pending = directory / "offset.tmp"
                pending.write_text(str(pos))
                pending.replace(offset)
        else:
            facts = rows(source, "SELECT id,owner,delta FROM orders ORDER BY id")
            effects = rows(sink, "SELECT * FROM inbox ORDER BY id")
            balances = dict(rows(sink, "SELECT * FROM balance ORDER BY owner"))
            expected = {}
            for _, owner, delta in facts:
                expected[owner] = expected.get(owner, 5 if project == "shop" else 0) + delta
            print("deliveries", rows(broker, "SELECT id FROM log ORDER BY pos"))
            print("inbox", effects)
            print("balances", balances, "total", sum(balances.values()))
            if effects != facts or expected != balances:
                raise ValueError(f"расхождение с журналом источника: ожидались {expected}")
    finally:
        source.close()
        broker.close()
        sink.close()
    return 0


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("directory", type=Path)
    cli.add_argument(
        "--broken", action="store_true", help="повторно применить уже учтённый эффект"
    )
    cli.add_argument(
        "--action",
        choices=["init", "publish-crash", "publish", "consume-crash", "consume", "check"],
    )
    args = cli.parse_args()
    if args.action:
        return run(args.project, args.directory, args.action, args.broken)
    args.directory.mkdir()
    for action in [
        "init",
        "publish-crash",
        "publish",
        "consume-crash",
        "consume",
        "consume",
        "check",
    ]:
        result = subprocess.run([sys.executable, *sys.argv, "--action", action])
        if result.returncode != (75 if action.endswith("crash") else 0):
            return result.returncode or 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
