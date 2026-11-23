"""Из корня учебника: python3 03-Senior/защита/market.py путь/marketplace новая-папка."""

import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
import importlib.util
import json
import math
from pathlib import Path
import sqlite3
import subprocess
import sys
import time
from urllib.request import Request, urlopen
from uuid import uuid4

SENIOR = Path(__file__).resolve().parents[1]
(RECOVER,) = SENIOR.glob("S07-*/recover.py")


def run(*cmd, **kwargs):
    return subprocess.run(cmd, check=True, text=True, **kwargs)


def output(*cmd, **kwargs):
    return run(*cmd, stdout=subprocess.PIPE, **kwargs).stdout.strip()


def measurements(path, label):
    rows = []
    drops = Counter()
    with path.open() as data:
        for line in data:
            item = json.loads(line)
            if item["type"] != "Point":
                continue
            pt = item["data"]
            if item["metric"] == "dropped_iterations":
                drops[pt["tags"]["scenario"]] += pt["value"]
            if item["metric"] == "http_req_duration":
                tags = pt["tags"]
                rows.append((tags["scenario"], tags["method"], int(tags["status"]), pt["value"]))
    steps = ("step0", "step1", "step2")
    if {r[0] for r in rows} != set(steps):
        raise ValueError("ожидались HTTP-измерения для каждой из трёх ступеней")
    failed = False
    for step in steps:
        part = [r for r in rows if r[0] == step]
        values = sorted(r[3] for r in part if r[1] == "POST" and r[2] == 201)
        errors = sum((method, status) not in {("POST", 201), ("GET", 200)}
                     for _, method, status, _ in part)
        failed |= bool(errors)
        if not values:
            raise RuntimeError(f"{step}: нет успешных заказов")
        print(
            label,
            step,
            "ok",
            len(part) - errors,
            "/",
            len(part),
            "errors",
            errors,
            "dropped",
            int(drops[step]),
            "orders",
            len(values),
            "p95/p99 ms",
            *(round(values[math.ceil(p * len(values)) - 1], 2) for p in (0.95, 0.99)),
        )
    if any(drops.values()) or failed:
        raise ValueError("потери или ошибки нагрузки")
    return sum(r[1] == "POST" for r in rows)


def recovery(sql, url, dest, lab, broker, topic):
    trace_ids = {"exam-1": uuid4().hex, "exam-2": uuid4().hex}
    evidence = []

    def record(stage, trace_id, **attrs):
        evidence.append(dict(stage=stage, trace=trace_id, time_ns=time.time_ns(), **attrs))

    # На владельце заказа O и намерение отправить событие фиксируются вместе.
    # Таблица compensation хранит успешный возврат в магазин после ответа склада.
    sql(
        """CREATE TABLE sale_events(id bigint PRIMARY KEY, qty bigint, created timestamptz);
        CREATE FUNCTION emit_order() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN INSERT INTO sale_events VALUES(NEW.id,NEW.quantity,clock_timestamp()); RETURN NEW; END $$;
        CREATE TRIGGER emit AFTER INSERT ON api_orders FOR EACH ROW EXECUTE FUNCTION emit_order();
        CREATE TABLE compensation(id bigint PRIMARY KEY REFERENCES api_orders);"""
    )
    stock_before = int(sql("SELECT stock FROM products WHERE sku='A'"))

    def order(key):
        data = json.dumps({"sku": "A", "quantity": 1}).encode()
        req = Request(
            url + "/orders",
            data=data,
            headers={
                "Authorization": "Bearer demo",
                "Idempotency-Key": key,
                "X-Trace-ID": trace_ids[key],
                "Content-Type": "application/json",
            },
        )
        with urlopen(req, timeout=5) as response:
            if response.status != 201:
                raise ValueError(response.status)
            ident = str(json.load(response)["order_id"])
            record(
                "HTTP acknowledged",
                trace_ids[key],
                key=key,
                order=ident,
                instance=response.headers["X-Instance"],
            )
            return ident

    first, other = order("exam-1"), order("exam-2")
    if first != order("exam-1"):
        raise ValueError("повтор создал новый заказ")
    events = sql(
        "SELECT id,qty,extract(epoch from created) FROM sale_events ORDER BY id"
    ).splitlines()
    if len(events) != 2:
        raise ValueError("число записей outbox расходится с HTTP")
    from kafka import KafkaProducer

    sender = KafkaProducer(bootstrap_servers=broker, acks="all")
    try:
        for line in events:
            ident, qty, timestamp = line.split("|")
            seq = [(1, -int(qty)), (2, "ошибка формата")] if ident == first else [(1, -int(qty))]
            for version, delta in seq:
                msg = json.dumps([ident, version, delta]).encode()
                trace = trace_ids["exam-1" if ident == first else "exam-2"]
                parent = "00-" + trace + "-" + uuid4().hex[:16] + "-01"
                rec = sender.send(
                    topic, key=ident.encode(), value=msg, headers=[("traceparent", parent.encode())]
                ).get(timeout=15)
                record(
                    "Kafka acknowledged",
                    trace,
                    order=ident,
                    offset=rec.offset,
                    version=version,
                    outbox_ns=round(float(timestamp) * 1e9),
                    traceparent=parent,
                )
                print(
                    "order",
                    ident,
                    "version",
                    version,
                    "offset",
                    rec.offset,
                    "ms_since_outbox",
                    round(1000 * (time.time() - float(timestamp)), 1),
                )
    finally:
        sender.close()
    cmd = [sys.executable, RECOVER, "shop", dest, "--worker", broker, topic]
    with (dest / "consumer.log").open("w") as log:
        attempt = subprocess.run([*cmd, "--crash"], stdout=log)
        if attempt.returncode != 75:
            raise ValueError("потребитель не воспроизвёл сбой после фиксации")
        run(*cmd, stdout=log)
    with sqlite3.connect(dest / "projection.db") as warehouse:
        if warehouse.execute("SELECT owner,version FROM quarantine").fetchall() != [(first, 2)]:
            raise ValueError("не найдена ожидаемая команда возврата")
        if warehouse.execute(
            "SELECT owner,version,amount FROM effects ORDER BY rowid"
        ).fetchall() != [(first, 1, -1), (other, 1, -1)]:
            raise ValueError("сбой повтора или остановка второго заказа")
        qty = int(sql(f"SELECT quantity FROM api_orders WHERE id={int(first)}"))
        with warehouse:
            changes = [lab.apply(warehouse, first, 2, qty) for _ in range(2)]
            warehouse.execute("DELETE FROM quarantine WHERE owner=? AND version=2", (first,))
        if changes != ["applied", "duplicate"]:
            raise ValueError("повторный возврат")
        totals = dict(warehouse.execute("SELECT owner,sum(amount) FROM effects GROUP BY owner"))
        if totals != {first: 0, other: -1}:
            raise ValueError(totals)
        # Потеря ответа склада может повторить и подтверждение у владельца заказа.
        for _ in range(2):
            sql(
                f"""WITH once AS (INSERT INTO compensation VALUES({int(first)})
                ON CONFLICT DO NOTHING RETURNING id) UPDATE products SET stock=stock+o.quantity
                FROM api_orders o JOIN once USING(id) WHERE products.sku=o.sku"""
            )
    record(
        "release reconciled",
        trace_ids["exam-1"],
        order=first,
        attempts=changes,
        effect=totals[first],
    )
    (dest / "trace.json").write_text(json.dumps(evidence, indent=2))
    stock_after = int(sql("SELECT stock FROM products WHERE sku='A'"))
    print(
        "cancelled", first, "active", other, "warehouse", totals, "stock", stock_before, stock_after
    )
    if stock_before - 1 != stock_after:
        raise ValueError("остаток магазина расходится со складом")
    print((dest / "consumer.log").read_text(), end="")


def main(project, dest):
    dest.mkdir(parents=True, exist_ok=False)
    name = "exam-" + uuid4().hex[:12]
    directory = dest / "compose"
    tag = name + ":lab"
    compose = ["docker", "compose", "-p", name, "--project-directory", directory]
    with ExitStack() as stack:
        run(sys.executable, SENIOR / "сеть/build.py", project, directory, "--tag", tag)
        stack.callback(run, "docker", "image", "rm", tag)
        override = directory / "compose.override.yaml"
        override.write_text('services:\n  app:\n    environment:\n      SENIOR_PROFILE: "1"\n')
        stack.callback(run, *compose, "down", "-v", "--rmi", "local")
        run(*compose, "up", "-d", "--scale", "app=3", "--wait")

        def sql(statement):
            return output(
                *compose,
                "exec",
                "-T",
                "db",
                "psql",
                "-XqAt",
                "-v",
                "ON_ERROR_STOP=1",
                "-U",
                "postgres",
                "-d",
                "lab",
                input=statement,
            )

        sql((directory / "init.sql").read_text())
        port = output(*compose, "port", "proxy", "80").split(":")[-1]
        url = "http://127.0.0.1:" + port
        instances = set()
        for _ in range(12):
            with urlopen(url + "/products/A", timeout=3) as r:
                instances.add(r.headers["X-Instance"])
        if len(instances) != 3:
            raise RuntimeError(f"видно {len(instances)} реплик из трёх")
        sql(
            """CREATE FUNCTION sale_delay() RETURNS trigger LANGUAGE plpgsql AS $$
            BEGIN PERFORM pg_sleep(.06); RETURN NEW; END $$;
            CREATE TRIGGER slow BEFORE INSERT ON api_orders FOR EACH ROW EXECUTE FUNCTION sale_delay();"""
        )
        for phase in ("before", "after"):
            sql(
                "TRUNCATE attempts,api_orders RESTART IDENTITY; UPDATE products SET stock=10000 WHERE sku='A'"
            )
            if phase == "after":
                sql("DROP TRIGGER slow ON api_orders")
            raw = dest / (phase + ".jsonl")

            def sample():
                # Подключается во время третьей ступени, пока k6 продолжает подачу.
                time.sleep(70)
                with urlopen(url + "/debug/pprof/goroutine?debug=2", timeout=5) as r:
                    if r.status != 200:
                        raise ValueError("не удалось снять профиль")
                    (dest / (phase + "-goroutines.txt")).write_bytes(r.read())
                ids = output(*compose, "ps", "-q", "app", "db").splitlines()
                stats = output(
                    "docker",
                    "stats",
                    "--no-stream",
                    "--format",
                    "{{.Name}} {{.CPUPerc}} {{.MemUsage}}",
                    *ids,
                )
                (dest / (phase + "-resources.txt")).write_text(stats + "\n")

            with ThreadPoolExecutor(max_workers=1) as pool, raw.open("w") as stream, (
                directory / "mixed.js"
            ).open() as script:
                profile = pool.submit(sample)
                run(
                    "docker",
                    "run",
                    "--rm",
                    "--network",
                    name + "_default",
                    "-i",
                    "-e",
                    "BASE=http://proxy",
                    "grafana/k6:0.54.0",
                    "run",
                    "--quiet",
                    "--out",
                    "json=/dev/stdout",
                    "--no-summary",
                    "-",
                    stdin=script,
                    stdout=stream,
                )
                profile.result()
            count = measurements(raw, phase)
            actual = sql(
                "SELECT count(*),sum(quantity),(SELECT stock FROM products WHERE sku='A') FROM api_orders"
            )
            if actual != f"{count}|{count}|{10000-count}":
                raise ValueError(actual)
            print(phase, "SQL orders|qty|stock", actual)
        spec = importlib.util.spec_from_file_location("recovery", RECOVER)
        lab = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(lab)
        with lab.broker_for("defence") as (broker, topic):
            recovery(sql, url, dest, lab, broker, topic)
        service_log = output(*compose, "logs", "--no-color", "app")
        trace = json.loads((dest / "trace.json").read_text())[0]["trace"]
        consumed = (dest / "consumer.log").read_text()
        if trace not in service_log or trace not in consumed:
            raise ValueError("не удалось связать HTTP-заказ и попытку обработки")
        (dest / "http.log").write_text(service_log + "\n")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", type=Path)
    cli.add_argument("results", type=Path)
    args = cli.parse_args()
    main(args.project.resolve(), args.results.resolve())
