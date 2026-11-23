"""Два писателя и два читателя одной цены в переходный период."""

from concurrent.futures import ThreadPoolExecutor
from threading import Barrier
import argparse
import json
from pathlib import Path
import sys
import psycopg

sys.path.insert(0, str(next(Path(__file__).resolve().parents[1].glob("S05-*"))))
from postgres_lab import database


def write(conn, message):
    # V1 записывала только старые столбцы. Такие процессы ещё работают после expand.
    if "currency" in message:
        conn.execute(
            "INSERT INTO prices(id,minor,currency) VALUES(%s,%s,%s)",
            (message["id"], message["minor"], message["currency"]),
        )
    else:
        conn.execute(
            "INSERT INTO prices(id,minor) VALUES(%s,%s)", (message["id"], message["minor"])
        )


def read(amount, currency, reader, legacy_rub):
    if reader == "v1":
        return (amount, "RUB")
    if currency is None and not legacy_rub:
        return "unknown_currency"
    return (amount, currency or "RUB")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("--broken", action="store_true", help="разрешить новую валюту до вывода v1")
    args = cli.parse_args()
    known = args.project == "shop"
    with database() as (_, dsn), psycopg.connect(dsn, autocommit=True) as conn:
        conn.execute("CREATE TABLE prices(id text PRIMARY KEY, minor bigint NOT NULL)")
        old = {"id": "old", "minor": 12500}
        write(conn, old)
        conn.execute("ALTER TABLE prices ADD COLUMN currency text")
        new = {"id": "new", "minor": 12500, "currency": "USD" if args.broken else "RUB"}
        start = Barrier(2, timeout=10)

        def persist(session, message):
            start.wait()
            write(session, message)

        with psycopg.connect(dsn, autocommit=True) as legacy_session, ThreadPoolExecutor(
            2
        ) as workers:
            legacy = workers.submit(persist, legacy_session, dict(old, id="after_expand"))
            candidate = workers.submit(persist, conn, new)
            legacy.result(timeout=15)
            candidate.result(timeout=15)
        for writer, needle in [("v1", "after_expand"), ("v2", "new")]:
            amount, currency = conn.execute(
                "SELECT minor,currency FROM prices WHERE id=%s", (needle,)
            ).fetchone()
            for reader in ["v1", "v2"]:
                # Устаревший клиент игнорирует незнакомые поля JSON. Новый декодирует currency.
                wire = json.loads(
                    json.dumps({"minor": amount, **({"currency": currency} if currency else {})})
                )
                value = read(wire["minor"], wire.get("currency"), reader, known)
                print(writer, reader, needle, value)
                expected = (
                    (amount, new["currency"])
                    if writer == "v2"
                    else ((amount, "RUB") if known or reader == "v1" else "unknown_currency")
                )
                if value != expected:
                    raise ValueError("клиент при откате меняет валюту цены")
        if known:
            conn.execute("UPDATE prices SET currency='RUB' WHERE currency IS NULL")
        original = conn.execute("SELECT minor,currency FROM prices WHERE id='old'").fetchone()
        print(
            "replay",
            read(old["minor"], old.get("currency"), "v2", known),
            "stored",
            read(*original, "v2", known),
        )
        assert read(old["minor"], None, "v2", known) == read(*original, "v2", known)
        # Contract — только после остановки прежнего писателя и последнего backfill.
        if known:
            conn.execute("ALTER TABLE prices ALTER COLUMN currency SET NOT NULL")
        else:
            conn.execute(
                "ALTER TABLE prices ADD historical_unknown boolean NOT NULL DEFAULT false"
            )
            conn.execute("UPDATE prices SET historical_unknown=true WHERE currency IS NULL")
            conn.execute(
                "ALTER TABLE prices ADD CHECK (currency IS NOT NULL OR historical_unknown)"
            )
        try:
            write(conn, dict(old, id="late"))
        except psycopg.IntegrityError as error:
            print("contract old_writer", error.sqlstate)
        else:
            raise AssertionError("старый писатель неожиданно принят после contract")
        write(conn, dict(new, id="after_contract"))
        print(
            "contract new_writer",
            conn.execute("SELECT minor,currency FROM prices WHERE id='after_contract'").fetchone(),
        )


if __name__ == "__main__":
    main()
