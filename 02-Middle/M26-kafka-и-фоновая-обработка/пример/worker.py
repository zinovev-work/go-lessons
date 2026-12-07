"""Один раздел и одна группа на проект. Чекпоинт хранится в Kafka, эффект в SQLite."""
import argparse
import json
import os
import sqlite3

from kafka import KafkaConsumer, KafkaProducer

parser = argparse.ArgumentParser()
parser.add_argument("project", choices=["shop", "invest"])
parser.add_argument("action", choices=["publish", "consume"])
parser.add_argument("--stop-after-commit", action="store_true")
args = parser.parse_args()
topic = args.project + ".events"
broker = os.environ.get("KAFKA_ADDR", "127.0.0.1:19092")
shop = args.project == "shop"
events = [("e7", "7", -2), ("e7", "7", -2)] if shop else [
    ("d1", "P1", 70), ("d1", "P1", 70), ("d2", "P1", 70)]
if args.action == "publish":
    producer = KafkaProducer(bootstrap_servers=broker, acks="all")
    try:
        for event in events:
            record = producer.send(topic, key=event[1].encode(), value=json.dumps(event).encode()).get(timeout=20)
            print(record.partition, record.offset, event[0])
    finally:
        producer.close()
else:
    consumer = KafkaConsumer(topic, bootstrap_servers=broker, group_id=topic + ".ledger",
                             enable_auto_commit=False, auto_offset_reset="earliest",
                             max_poll_records=1)
    try:
        with sqlite3.connect(args.project + ".db") as db:
            db.executescript("""
                CREATE TABLE IF NOT EXISTS inbox(id TEXT PRIMARY KEY, owner TEXT, delta INTEGER);
                CREATE TABLE IF NOT EXISTS balances(owner TEXT PRIMARY KEY, amount INTEGER CHECK(amount>=0));
            """)
            for _ in events:
                batch = consumer.poll(timeout_ms=30000, max_records=1)
                if not batch:
                    raise TimeoutError("нет ожидаемого события")
                record = next(iter(batch.values()))[0]
                event, owner, delta = json.loads(record.value)
                with db:
                    inserted = db.execute("INSERT INTO inbox VALUES(?,?,?) ON CONFLICT(id) DO NOTHING",
                                          (event, owner, delta)).rowcount
                    if inserted:
                        db.execute("INSERT OR IGNORE INTO balances VALUES(?,?)", (owner, 5 if shop else 0))
                        db.execute("UPDATE balances SET amount=amount+? WHERE owner=?", (delta, owner))
                    elif db.execute("SELECT owner,delta FROM inbox WHERE id=?", (event,)).fetchone() != (owner, delta):
                        raise ValueError("конфликт содержания события")
                amount, = db.execute("SELECT amount FROM balances WHERE owner=?", (owner,)).fetchone()
                print(record.offset, event, inserted, amount, flush=True)
                if args.stop_after_commit:
                    raise SystemExit("сбой после commit БД")
                consumer.commit()
    finally:
        consumer.close(autocommit=False)

