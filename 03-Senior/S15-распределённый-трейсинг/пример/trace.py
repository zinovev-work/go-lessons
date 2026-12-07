"""Python 3.9+ и kafka-python. Один локальный брокер на опыт, независимые процессы HTTP и SQL."""

import http.client
import json
import os
from pathlib import Path
import secrets
import socket
import sqlite3
import subprocess
import sys
import time
import uuid
from http.server import BaseHTTPRequestHandler, HTTPServer

from kafka import KafkaConsumer, KafkaProducer
from kafka.errors import KafkaError

project, mode, directory = sys.argv[1:4]
out = Path(directory).resolve()
if project not in ("shop", "invest") or mode not in ("base", "queue", "sql", "broken"):
    raise SystemExit("trace.py shop|invest base|queue|sql|broken НОВАЯ_ПАПКА")
event, owner, delta = ("e7", "O7", -2) if project == "shop" else ("d1", "P1", 70)
initial = 5 if project == "shop" else 0


def ident():
    return secrets.token_hex(8)


def span(name, trace, parent, sid, start, finish, **attrs):
    return dict(
        name=name,
        trace=trace,
        parent=parent,
        span=sid,
        start_ns=start,
        finish_ns=finish,
        event=event,
        **attrs,
    )


def consume(broker, topic, phase):
    consumer = KafkaConsumer(
        topic,
        bootstrap_servers=broker,
        group_id=topic + "-ledger",
        auto_offset_reset="earliest",
        enable_auto_commit=False,
        max_poll_records=1,
        session_timeout_ms=6000,
        heartbeat_interval_ms=1500,
    )
    try:
        # Вступление в группу и запуск процесса происходят до замера управляемой паузы.
        deadline = time.monotonic() + 45
        while not consumer.assignment():
            consumer.poll(timeout_ms=200)
            if time.monotonic() > deadline:
                raise TimeoutError("назначение раздела")
        for partition in consumer.assignment():
            consumer.seek(partition, consumer.committed(partition) or 0)
        (out / (phase + ".ready")).touch()
        if mode == "queue" and phase == "first":
            while not (out / "published").exists():
                time.sleep(0.005)
            time.sleep(0.25)
        batch = consumer.poll(timeout_ms=30000, max_records=1)
        if not batch:
            raise TimeoutError("ожидание события")
        rec = next(iter(batch.values()))[0]
        received = time.time_ns()
        msg = json.loads(rec.value)
        carrier = dict(rec.headers).get("traceparent")
        if carrier:
            _, trace, parent, _ = carrier.decode().split("-")
        else:
            trace, parent = secrets.token_hex(16), None
        attempt = ident()
        with sqlite3.connect(out / "ledger.db") as db:
            db.execute(
                "CREATE TABLE IF NOT EXISTS inbox (id TEXT PRIMARY KEY, owner TEXT, delta INTEGER)"
            )
            db.execute(
                "CREATE TABLE IF NOT EXISTS balance (owner TEXT PRIMARY KEY, amount INTEGER)"
            )
            start = time.time_ns()
            with db:
                n = db.execute(
                    "INSERT INTO inbox VALUES (?,?,?) ON CONFLICT DO NOTHING",
                    (msg["id"], msg["owner"], msg["delta"]),
                ).rowcount
                if n:
                    db.execute(
                        "INSERT INTO balance VALUES (?,?)", (owner, initial + msg["delta"])
                    )
                if mode == "sql":
                    time.sleep(0.25)
            finish = time.time_ns()
        spans = [
            span(
                "consume", trace, parent, attempt, received, finish, offset=rec.offset, changed=n
            ),
            span("transaction", trace, attempt, ident(), start, finish),
        ]
        (out / (phase + ".json")).write_text(json.dumps(spans))
        if phase == "first":
            # Транзакция закрыта. Процесс завершается до записи offset в Kafka.
            os._exit(7)
        consumer.commit()
    finally:
        consumer.close(autocommit=False)


if len(sys.argv) > 4:
    consume(*sys.argv[4:])
    raise SystemExit(0)

out.mkdir(parents=True, exist_ok=False)
name = "s15-" + uuid.uuid4().hex[:12]
topic = name + "-" + project
with socket.socket() as probe:
    probe.bind(("127.0.0.1", 0))
    port = probe.getsockname()[1]
broker = f"127.0.0.1:{port}"


def worker(phase):
    return subprocess.Popen(
        [sys.executable, __file__, project, mode, str(out), broker, topic, phase]
    )


with sqlite3.connect(out / "outbox.db") as db:
    db.execute(
        "CREATE TABLE outbox(id TEXT PRIMARY KEY, owner TEXT, delta INTEGER, trace TEXT, parent TEXT)"
    )

ingress = []


class Gateway(BaseHTTPRequestHandler):
    def do_POST(self):
        start = time.time_ns()
        trace, sid = secrets.token_hex(16), ident()
        with sqlite3.connect(out / "outbox.db") as db:
            db.execute("INSERT INTO outbox VALUES(?,?,?,?,?)", (event, owner, delta, trace, sid))
        ingress.append(span("http.outbox", trace, None, sid, start, time.time_ns()))
        self.send_response(201)
        self.end_headers()

    def log_message(self, *args):
        pass


subprocess.run(
    [
        "docker",
        "run",
        "--rm",
        "-d",
        "--name",
        name,
        "-p",
        f"127.0.0.1:{port}:9092",
        "-e",
        f"KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://{broker}",
        "-e",
        "KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093",
        "-e",
        "KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
        "-e",
        "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
        "-e",
        "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0",
        "-e",
        "KAFKA_PROCESS_ROLES=broker,controller",
        "-e",
        "KAFKA_NODE_ID=1",
        "-e",
        "KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093",
        "-e",
        "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1",
        "apache/kafka:4.0.2",
    ],
    check=True,
    stdout=subprocess.DEVNULL,
)
first = None
try:
    for _ in range(50):
        try:
            producer = KafkaProducer(
                bootstrap_servers=broker, acks="all", request_timeout_ms=5000
            )
            break
        except KafkaError as exc:
            last_error = exc
            time.sleep(0.5)
    else:
        raise TimeoutError("запуск брокера") from last_error
    try:
        # Создаём тему с хоста, которому доступен advertised listener.
        from kafka.admin import KafkaAdminClient, NewTopic

        admin = KafkaAdminClient(bootstrap_servers=broker)
        try:
            admin.create_topics([NewTopic(topic, 1, 1)])
        finally:
            admin.close()
        first = worker("first")
        deadline = time.monotonic() + 60
        while not (out / "first.ready").exists():
            if first.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError("потребитель не получил раздел")
            time.sleep(0.05)
        with HTTPServer(("127.0.0.1", 0), Gateway) as server:
            import threading

            t = threading.Thread(target=server.handle_request)
            server.timeout = 5
            t.start()
            conn = http.client.HTTPConnection(*server.server_address, timeout=5)
            try:
                conn.request("POST", "/operations")
                if conn.getresponse().status != 201:
                    raise RuntimeError("постановка события")
            finally:
                conn.close()
                t.join()
        with sqlite3.connect(out / "outbox.db") as db:
            eid, key, amount, trace, parent = db.execute("SELECT * FROM outbox").fetchone()
        sid = ident()
        headers = [] if mode == "broken" else [("traceparent", f"00-{trace}-{sid}-01".encode())]
        start = time.time_ns()
        producer.send(
            topic,
            key=key.encode(),
            value=json.dumps(dict(id=eid, owner=key, delta=amount)).encode(),
            headers=headers,
        ).get(timeout=20)
        finish = time.time_ns()
        ingress.append(span("kafka.send", trace, parent, sid, start, finish))
        (out / "published").touch()
    finally:
        producer.close()
    if first.wait(timeout=40) != 7:
        raise RuntimeError("ожидали остановку после commit")
    second = worker("again")
    try:
        if second.wait(timeout=90) != 0:
            raise RuntimeError("повторная доставка")
    finally:
        if second.poll() is None:
            second.kill()
            second.wait()
    attempts = [json.loads((out / (phase + ".json")).read_text()) for phase in ("first", "again")]
    spans = ingress + attempts[0] + attempts[1]
    (out / "trace.json").write_text(json.dumps(spans, indent=2))
    with sqlite3.connect(out / "ledger.db") as db:
        rows = db.execute("SELECT * FROM inbox").fetchall()
        balance = db.execute("SELECT * FROM balance").fetchall()
    roots = len({s["trace"] for s in spans})
    print(
        "traces=%d offsets=%s changes=%s"
        % (roots, [a[0]["offset"] for a in attempts], [a[0]["changed"] for a in attempts])
    )
    print(
        "first_queue_ms=%.1f transaction_ms=%.1f"
        % (
            (attempts[0][0]["start_ns"] - start) / 1e6,
            (attempts[0][1]["finish_ns"] - attempts[0][1]["start_ns"]) / 1e6,
        )
    )
    print("inbox=%s balance=%s" % (rows, balance))
    assert rows == [(event, owner, delta)] and balance == [(owner, initial + delta)]
    assert [a[0]["offset"] for a in attempts] == [0, 0] and [
        a[0]["changed"] for a in attempts
    ] == [1, 0]
    graph_ok = len({item["span"] for item in spans}) == len(spans)
    graph_ok = graph_ok and ingress[1]["parent"] == ingress[0]["span"]
    for consumption, transaction in attempts:
        graph_ok = graph_ok and consumption["parent"] == ingress[1]["span"]
        graph_ok = graph_ok and transaction["parent"] == consumption["span"]
    if roots != 1 or not graph_ok:
        raise SystemExit("разрыв traceparent")
finally:
    if first and first.poll() is None:
        first.kill()
        first.wait()
    subprocess.run(["docker", "stop", name], check=True, stdout=subprocess.DEVNULL)
