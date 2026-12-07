"""Координатор и владелец квоты используют отдельные базы SQLite."""

import argparse
import sqlite3
import subprocess
import sys
from pathlib import Path


def connect(path):
    db = sqlite3.connect(path, isolation_level=None, timeout=10)
    return db


def payment_outcome(root, order, decision=None):
    with sqlite3.connect(root / "payments.db") as payments:
        payments.execute("BEGIN IMMEDIATE")
        payments.execute("CREATE TABLE IF NOT EXISTS paid(id TEXT PRIMARY KEY)")
        payments.execute("CREATE TABLE IF NOT EXISTS declined(id TEXT PRIMARY KEY)")
        previous = payments.execute(
            "SELECT 'paid' FROM paid WHERE id=? UNION ALL "
            "SELECT 'declined' FROM declined WHERE id=?", (order, order)
        ).fetchone()
        if previous:
            return previous[0]
        if decision == "paid":
            payments.execute("INSERT INTO paid VALUES(?)", (order,))
        elif decision == "declined":
            payments.execute("INSERT INTO declined VALUES(?)", (order,))
        return decision


def execute(root, project, operation, order, amount, broken):
    with connect(root / "quota.db") as quota, connect(root / "coordinator.db") as app:
        if operation == "init":
            quota.executescript(
                """
                CREATE TABLE pool(free INTEGER NOT NULL CHECK(free >= 0));
                INSERT INTO pool VALUES(10);
                CREATE TABLE holds(id TEXT PRIMARY KEY, size INTEGER, state TEXT);
            """
            )
            app.executescript(
                """
                CREATE TABLE history(step INTEGER PRIMARY KEY, id TEXT, state TEXT, UNIQUE(id,state));
                CREATE TABLE commands(id TEXT PRIMARY KEY, action TEXT);
            """
            )
            return 0
        if operation == "paid-crash":
            if payment_outcome(root, order, "paid") != "paid":
                raise ValueError("платёж уже отклонён")
            print("payment committed, reply lost", order, flush=True)
            return 75
        if operation == "resolve-payment":
            if payment_outcome(root, order) != "paid":
                raise ValueError("оплата не подтверждена")
            app.execute("INSERT OR IGNORE INTO history(id,state) VALUES(?,'paid')", (order,))
            held = quota.execute("SELECT size,state FROM holds WHERE id=?", (order,)).fetchone()
            (free,) = quota.execute("SELECT free FROM pool").fetchone()
            print("payment confirmed", order, "hold", held, "free", free)
            if held != (amount, "reserved") or free != 10 - amount:
                raise ValueError("оплаченная заявка потеряла резерв")
            return 0
        if operation == "audit":
            print(
                "history", app.execute("SELECT id,state FROM history ORDER BY id,step").fetchall()
            )
            held = quota.execute("SELECT id,size,state FROM holds ORDER BY id").fetchall()
            (free,) = quota.execute("SELECT free FROM pool").fetchone()
            print("holds", held, "free", free)
            keys = ["O7"] if project == "shop" else ["P1", "P2"]
            expected = [(key, amount, "released" if key == order else "denied") for key in keys]
            if held != expected:
                raise ValueError(f"неверные резервы: {held}, ожидались {expected}")
            states = [v[2] for v in held]
            if (
                states.count("released") != 1
                or free != 10
                or sum(v[1] for v in held if v[2] == "reserved") + free != 10
            ):
                raise ValueError("quota reconciliation failed")
            if app.execute("SELECT count(*) FROM commands").fetchone() != (0,):
                raise ValueError("command still pending")
            for key, size, status in held:
                expected = ["reserve_requested"] + (
                    ["reserved", "release_requested", "cancelled"]
                    if status == "released"
                    else ["denied"]
                )
                actual = [
                    r[0]
                    for r in app.execute(
                        "SELECT state FROM history WHERE id=? ORDER BY step", (key,)
                    )
                ]
                if actual != expected:
                    raise ValueError(f"history {key}: {actual} != {expected}")
            return 0
        if operation == "request":
            app.execute("BEGIN IMMEDIATE")
            app.execute("INSERT INTO history(id,state) VALUES(?,'reserve_requested')", (order,))
            app.execute("INSERT INTO commands VALUES(?,'reserve')", (order,))
            app.commit()
            return 0
        if operation == "refuse":
            if payment_outcome(root, order, "declined") != "declined":
                raise ValueError("оплата уже подтверждена, освобождение запрещено")
            app.execute("BEGIN IMMEDIATE")
            latest = app.execute(
                "SELECT state FROM history WHERE id=? ORDER BY step DESC LIMIT 1", (order,)
            ).fetchone()
            if latest in (("release_requested",), ("cancelled",)):
                return 0
            if latest != ("reserved",):
                raise ValueError("компенсация возможна только для подтверждённого резерва")
            app.execute("INSERT INTO history(id,state) VALUES(?,'release_requested')", (order,))
            app.execute("INSERT INTO commands VALUES(?,'release')", (order,))
            app.commit()
            return 0
        command = app.execute("SELECT action FROM commands WHERE id=?", (order,)).fetchone()
        if command is None:
            return 0
        (action,) = command
        quota.execute("BEGIN IMMEDIATE")
        hold = quota.execute("SELECT size,state FROM holds WHERE id=?", (order,)).fetchone()
        if action == "reserve":
            if hold:
                if hold[0] != amount:
                    raise ValueError("changed reservation size")
                state = hold[1]
            else:
                updated = quota.execute(
                    "UPDATE pool SET free=free-? WHERE free>=?", (amount, amount)
                ).rowcount
                state = "reserved" if updated else "denied"
                quota.execute("INSERT INTO holds VALUES(?,?,?)", (order, amount, state))
        else:
            if hold is None or hold[1] not in ("reserved", "released"):
                raise ValueError("нет резерва для освобождения")
            changed = quota.execute(
                "UPDATE holds SET state='released' WHERE id=? AND state='reserved'", (order,)
            ).rowcount
            if changed or broken:
                quota.execute("UPDATE pool SET free=free+?", (hold[0],))
            state = "cancelled"
        quota.commit()
        if operation == "crash":
            print("owner committed", order, action, state, "reply lost", flush=True)
            return 75
        app.execute("BEGIN IMMEDIATE")
        acknowledged = app.execute(
            "DELETE FROM commands WHERE id=? AND action=?", (order, action)
        ).rowcount
        if acknowledged:
            app.execute("INSERT INTO history(id,state) VALUES(?,?)", (order, state))
        app.commit()
        return 0


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("directory", type=Path)
    cli.add_argument("--broken", action="store_true")
    cli.add_argument("--paid", action="store_true", help="оплата прошла, ответ потерян")
    cli.add_argument(
        "--action",
        choices=[
            "init",
            "request",
            "refuse",
            "deliver",
            "crash",
            "audit",
            "paid-crash",
            "resolve-payment",
        ],
    )
    cli.add_argument("--order", default="O7")
    args = cli.parse_args()
    size = 4 if args.project == "shop" else 7
    if args.action:
        return execute(args.directory, args.project, args.action, args.order, size, args.broken)
    args.directory.mkdir()

    def command(action, order):
        return [sys.executable, *sys.argv, "--action", action, "--order", order]

    def call(action, order):
        code = subprocess.run(command(action, order)).returncode
        if code != (75 if action in ("crash", "paid-crash") else 0):
            raise SystemExit(code or 1)

    call("init", "")
    if args.project == "invest":
        for order in ["P1", "P2"]:
            call("request", order)
        procs = [subprocess.Popen(command("crash", o)) for o in ["P1", "P2"]]
        for p in procs:
            if p.wait() != 75:
                raise RuntimeError("reservation failed")
        for o in ["P1", "P2"]:
            call("deliver", o)
        with connect(args.directory / "quota.db") as db:
            (order,) = db.execute("SELECT id FROM holds WHERE state='reserved'").fetchone()
    else:
        order = "O7"
        call("request", order)
        call("crash", order)
        call("deliver", order)
    if args.paid:
        call("paid-crash", order)
        call("resolve-payment", order)
        return 0
    call("refuse", order)
    call("crash", order)
    call("deliver", order)
    call("audit", order)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
