"""Kafka хранит offset, SQLite хранит эффект, отложенные версии и карантин."""

from contextlib import contextmanager
import argparse
import json
from pathlib import Path
import sqlite3
import socket
import subprocess
import sys
import time
from uuid import uuid4

from kafka import KafkaAdminClient, KafkaConsumer, KafkaProducer, TopicPartition
from kafka.admin import NewTopic
from kafka.errors import KafkaError


def source(project):
    a, b = ("O1", "O2") if project == "shop" else ("P1", "P2")
    return [(a, 1, 5), (a, 2, "?"), (a, 3, -2), (b, 1, 7)]


def apply(db, key, version, value):
    existing = db.execute(
        "SELECT amount FROM effects WHERE owner=? AND version=?", (key, version)
    ).fetchone()
    if existing is not None:
        if existing != (value,):
            raise ValueError("conflicting version")
        return "duplicate"
    pending = db.execute(
        "SELECT amount FROM pending WHERE owner=? AND version=?", (key, version)
    ).fetchone()
    if pending is not None and pending != (value,):
        raise ValueError("conflicting pending version")
    (last,) = db.execute(
        "SELECT coalesce(max(version),0) FROM effects WHERE owner=?", (key,)
    ).fetchone()
    if version != last + 1:
        db.execute(
            "INSERT INTO pending VALUES(?,?,?) ON CONFLICT DO NOTHING", (key, version, value)
        )
        return "deferred"
    db.execute("INSERT INTO effects VALUES(?,?,?)", (key, version, value))
    if pending is not None:
        db.execute("DELETE FROM pending WHERE owner=? AND version=?", (key, version))
    return "applied"


def worker(project, root, broker, topic, crash):
    group = topic + ".projection"
    tp = TopicPartition(topic, 0)
    client = KafkaConsumer(
        bootstrap_servers=broker,
        group_id=group,
        enable_auto_commit=False,
        auto_offset_reset="earliest",
        max_poll_records=1,
    )
    try:
        client.assign([tp])
        stop = client.end_offsets([tp])[tp]
        with sqlite3.connect(root / "projection.db") as db:
            db.executescript(
                """
                CREATE TABLE IF NOT EXISTS effects(owner TEXT,version INTEGER,amount INTEGER, PRIMARY KEY(owner,version));
                CREATE TABLE IF NOT EXISTS quarantine(owner TEXT,version INTEGER,raw TEXT, PRIMARY KEY(owner,version));
                CREATE TABLE IF NOT EXISTS pending(owner TEXT,version INTEGER,amount INTEGER, PRIMARY KEY(owner,version));
            """
            )
            while client.position(tp) < stop:
                batch = client.poll(timeout_ms=15000, max_records=1)
                if not batch:
                    raise TimeoutError("empty poll before end")
                record = batch[tp][0]
                trace = dict(record.headers or []).get("traceparent")
                if trace:
                    trace = trace.decode("ascii", errors="replace")
                    print(
                        "traceparent",
                        trace,
                        "offset",
                        record.offset,
                        "received",
                        time.time_ns(),
                        flush=True,
                    )
                key, version, value = json.loads(record.value)
                if key != record.key.decode():
                    raise ValueError("wrong partition key")
                with db:
                    if type(value) is int and -(2**63) <= value < 2**63:
                        state = apply(db, key, version, value)
                    else:
                        # По контракту дельта — целое число в диапазоне INTEGER SQLite.
                        raw = record.value.decode()
                        inserted = db.execute(
                            "INSERT INTO quarantine VALUES(?,?,?) ON CONFLICT DO NOTHING",
                            (key, version, raw),
                        ).rowcount
                        if not inserted and db.execute(
                            "SELECT raw FROM quarantine WHERE owner=? AND version=?", (key, version)
                        ).fetchone() != (raw,):
                            raise ValueError("conflicting quarantined version")
                        state = "quarantine"
                if trace:
                    print(
                        "traceparent",
                        trace,
                        "offset",
                        record.offset,
                        "effect_committed",
                        state,
                        time.time_ns(),
                        flush=True,
                    )
                print("offset", record.offset, key, version, state, flush=True)
                if state == "quarantine":
                    (root / "quarantine.ns").write_text(str(time.monotonic_ns()))
                if crash:
                    return 75
                client.commit()
            print("transport_lag", stop - client.committed(tp), flush=True)
            (root / "caught-up.ns").write_text(str(time.monotonic_ns()))
    finally:
        client.close(autocommit=False)
    return 0


@contextmanager
def broker_for(project):
    topic = "senior-" + project + "-" + uuid4().hex[:10]
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    broker = f"127.0.0.1:{port}"
    env = {
        "KAFKA_ADVERTISED_LISTENERS": "PLAINTEXT://" + broker,
        "KAFKA_LISTENERS": "PLAINTEXT://:9092,CONTROLLER://:9093",
        "KAFKA_CONTROLLER_LISTENER_NAMES": "CONTROLLER",
        "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP": "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
        "KAFKA_PROCESS_ROLES": "broker,controller",
        "KAFKA_NODE_ID": "1",
        "KAFKA_CONTROLLER_QUORUM_VOTERS": "1@localhost:9093",
        "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR": "1",
    }
    subprocess.run(
        [
            "docker",
            "run",
            "--rm",
            "-d",
            "--name",
            topic,
            "-p",
            broker + ":9092",
            *(arg for k, v in env.items() for arg in ("-e", f"{k}={v}")),
            "apache/kafka:4.0.2",
        ],
        check=True,
        stdout=subprocess.DEVNULL,
    )
    try:
        for _ in range(60):
            try:
                admin = KafkaAdminClient(bootstrap_servers=broker, request_timeout_ms=3000)
                break
            except KafkaError:
                time.sleep(0.25)
        else:
            raise TimeoutError("broker not ready")
        try:
            admin.create_topics([NewTopic(topic, 1, 1)])
        finally:
            admin.close()
        yield broker, topic
    finally:
        subprocess.run(["docker", "stop", topic], check=True, stdout=subprocess.DEVNULL)


def run(project, root, broken):
    root.mkdir()
    with broker_for(project) as (broker, topic):
        producer = KafkaProducer(bootstrap_servers=broker, acks="all")
        try:
            for key, version, value in source(project):
                producer.send(
                    topic, key=key.encode(), value=json.dumps((key, version, value)).encode()
                ).get(timeout=15)
        finally:
            producer.close()
        for crash in [True, False]:
            cmd = [sys.executable, __file__, project, str(root), "--worker", broker, topic]
            if crash:
                cmd.append("--crash")
            code = subprocess.run(cmd).returncode
            if code != (75 if crash else 0):
                raise RuntimeError(f"consumer exit={code}")
        a, b = (row[0] for row in (source(project)[0], source(project)[-1]))
        with sqlite3.connect(root / "projection.db") as db:
            print("before replay", db.execute("SELECT * FROM effects ORDER BY 1,2").fetchall())
            with db:
                q = db.execute("SELECT owner,version,raw FROM quarantine").fetchall()
                if len(q) != 1 or json.loads(q[0][2]) != [a, 2, "?"]:
                    raise ValueError("wrong quarantine")
                apply(db, a, 2, 3)
                db.execute("DELETE FROM quarantine WHERE owner=? AND version=2", (a,))
                for row in db.execute("SELECT * FROM pending ORDER BY owner,version").fetchall():
                    if broken:
                        db.execute("DELETE FROM pending WHERE owner=? AND version=?", row[:2])
                    elif apply(db, *row) != "applied":
                        raise ValueError("gap remains")
            got = db.execute("SELECT * FROM effects ORDER BY owner,version").fetchall()
            totals = dict(db.execute("SELECT owner,sum(amount) FROM effects GROUP BY owner"))
            print("effects", got, "balances", totals, "total", sum(totals.values()))
            if got != [(a, 1, 5), (a, 2, 3), (a, 3, -2), (b, 1, 7)] or totals != {a: 6, b: 7}:
                raise ValueError("эффекты расходятся с исправленным входом")
            detected = int((root / "quarantine.ns").read_text())
            caught_up = int((root / "caught-up.ns").read_text())
            print(
                f"transport_ms={(caught_up-detected)/1e6:.1f} reconciled_ms={(time.monotonic_ns()-detected)/1e6:.1f}"
            )


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("directory", type=Path)
    cli.add_argument("--broken", action="store_true")
    cli.add_argument("--worker", nargs=2)
    cli.add_argument("--crash", action="store_true")
    args = cli.parse_args()
    if args.worker:
        raise SystemExit(worker(args.project, args.directory, *args.worker, args.crash))
    run(args.project, args.directory, args.broken)
