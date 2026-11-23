"""Контроль M20. Запуск из корня marketplace или investor. Нужны Go, Docker и venv урока."""
import argparse
import csv
import io
import contextlib
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import threading
import time
import uuid

from jsonschema import Draft4Validator
import yaml


def run(*args, **kwargs):
    return subprocess.run(args, text=True, check=True, **kwargs)


def output(*args, **kwargs):
    return run(*args, stdout=subprocess.PIPE, **kwargs).stdout.strip()


def equal(label, actual, expected):
    if actual != expected:
        raise ValueError(f"{label}: ожидалось {expected!r}, получено {actual!r}")


@contextlib.contextmanager
def database():
    name = "middle-" + uuid.uuid4().hex[:12]
    run("docker", "run", "--rm", "-d", "--name", name, "--tmpfs",
        "/var/lib/postgresql/data", "-p", "127.0.0.1::5432",
        "-e", "POSTGRES_PASSWORD=local", "-e", "POSTGRES_DB=exam", "postgres:17")
    try:
        port = output("docker", "port", name, "5432").split(":")[-1]
        def sql(query):
            return output("docker", "exec", "-i", name, "psql", "-XqAt",
                          "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "exam", input=query)
        for _ in range(100):
            ready = subprocess.run(["docker", "exec", name, "pg_isready", "-q",
                                    "-h", "127.0.0.1", "-U", "postgres", "-d", "exam"])
            if ready.returncode == 0:
                break
            time.sleep(0.2)
        else:
            raise TimeoutError("PostgreSQL не принял подключения за время ожидания")
        equal("готовность БД", sql("SELECT 1"), "1")
        yield sql, f"postgres://postgres:local@127.0.0.1:{port}/exam?sslmode=disable"
    finally:
        run("docker", "stop", name, stdout=subprocess.DEVNULL)


@contextlib.contextmanager
def serving(binary, port, dsn):
    # Остановись до обращения к занятому порту другого учебного проекта.
    with socket.socket() as probe:
        probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        probe.bind(("127.0.0.1", port))
    p = subprocess.Popen([binary], env={**os.environ, "DATABASE_URL": dsn})
    try:
        for _ in range(100):
            if p.poll() is not None:
                raise RuntimeError(f"процесс завершился: {p.returncode}")
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                    break
            except OSError:
                time.sleep(0.05)
        else:
            raise TimeoutError(f"сервер не открыл порт {port}")
        yield
    finally:
        p.terminate()
        p.wait(timeout=10)


def request(port, method, path, status, body=None, headers=None):
    conn = HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request(method, path, body, headers or {})
        response = conn.getresponse()
        equal(path, response.status, status)
        equal("Content-Type", response.getheader("Content-Type").split(";")[0], "application/json")
        return json.load(response), response.getheader("Location")
    finally:
        conn.close()


def timeout_after_commit(port, path, body, headers):
    ready, release = threading.Event(), threading.Event()
    upstream_status = []

    class Relay(BaseHTTPRequestHandler):
        def do_POST(self):
            conn = HTTPConnection("127.0.0.1", port, timeout=5)
            try:
                payload = self.rfile.read(int(self.headers["Content-Length"]))
                conn.request("POST", self.path, payload, headers)
                response = conn.getresponse()
                response.read()
                upstream_status.append(response.status)
                ready.set()
                release.wait(5)
            finally:
                conn.close()

    with HTTPServer(("127.0.0.1", 0), Relay) as server:
        server.timeout = 5
        worker = threading.Thread(target=server.handle_request)
        worker.start()
        client = HTTPConnection(*server.server_address, timeout=5)
        try:
            client.request("POST", path, body, headers)
            if not ready.wait(5):
                raise RuntimeError("сервис не подтвердил операцию посреднику")
            client.sock.settimeout(0.05)
            try:
                client.getresponse()
            except socket.timeout:
                print(path, "тайм-аут клиента после ответа сервиса", upstream_status[0])
            else:
                raise AssertionError("ожидали тайм-аут клиента")
        finally:
            client.close()
            release.set()
            worker.join()
        return upstream_status[0]


def contract(specfile, template, port, cases):
    spec = yaml.safe_load(specfile.read_text())
    for path, status in cases:
        body, _ = request(port, "GET", path, status)
        response = spec["paths"][template]["get"]["responses"][str(status)]
        if "$ref" in response:
            response = spec["components"]["responses"][response["$ref"].split("/")[-1]]
        schema = response["content"]["application/json"]["schema"]
        # Локальные ссылки OpenAPI имеют своим корнем весь документ.
        Draft4Validator({**schema, "components": spec["components"]}).validate(body)
        print(f"GET {path} {status}: схема совпала")


def build(directory, binary, dsn):
    files = sorted(directory.glob("*.go"))
    equal("gofmt", output("gofmt", "-l", *files), "")
    run("go", "vet", "./...", cwd=directory)
    run("go", "test", "-count=1", "./...", cwd=directory,
        env={**os.environ, "SHOP_TEST_DSN": dsn})
    run("go", "build", "-o", binary, ".", cwd=directory)
    if (directory / "Dockerfile").is_file():
        run("docker", "build", "-q", ".", cwd=directory)


def load_catalog(root, tmp, sql):
    adapters = root / "labs/m03"
    merged = {}
    for version, filename in (("a-v1", "a.csv"), ("b-v1", "b.csv")):
        result = output("go", "run", ".", version, filename, cwd=adapters)
        for sku, amount, source, row, contract_version in csv.reader(io.StringIO(result)):
            equal("координаты входа", (source, row, contract_version), (filename, "2", version))
            equal("совместимость цен", merged.setdefault(sku, amount), amount)
    equal("нормализованные цены", merged, {"A": "12500"})
    upload = tmp / "prices.csv"
    with upload.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["sku", "price_kopecks"])
        writer.writerows(merged.items())
    for _ in range(2):
        equal("импорт J23", output("curl", "-sS", "-o", os.devnull, "-w", "%{http_code}",
              "-F", f"prices=@{upload}", "http://127.0.0.1:8080/imports"), "303")
    equal("цена после повторного импорта", sql("SELECT price_kopecks,stock FROM products WHERE sku='A'"), "12500|10")
    print("два формата и повтор загрузки: A|12500|10")


def valuations(root):
    query = """.read labs/m10/valuation.sql
SELECT account,total FROM valued WHERE edition='M05' AND day='2025-02-28' ORDER BY account;
SELECT CASE WHEN count(total)=count(*) THEN sum(total) END
FROM valued WHERE edition='M05' AND day='2025-02-28';
"""
    for _ in range(2):
        rows = output("sqlite3", "-batch", "-bail", ":memory:", cwd=root, input=query).splitlines()[-3:]
        equal("февральская оценка", rows, ["P1|106927", "P2|50000", "156927"])
    print("февраль:", *rows)


def marketplace(root, tmp, sql, dsn):
    lab = root / "labs/j22"
    for filename in ("schema.sql", "orders.sql", "attempts.sql"):
        sql((lab / filename).read_text())
    binary = tmp / "shop"
    build(lab, binary, dsn)
    headers = {"Content-Type": "application/json", "Authorization": "Bearer demo", "Idempotency-Key": "k7"}
    def order(n, status):
        return request(8080, "POST", "/orders", status, json.dumps({"sku": "A", "quantity": n}), headers)
    def balance():
        return sql("""SELECT count(*), coalesce(sum(quantity),0),
            (SELECT stock FROM products WHERE sku='A') FROM api_orders""")
    equal("исходный склад", balance(), "0|0|10")
    with serving(binary, 8080, dsn):
        load_catalog(root, tmp, sql)
        contract(lab / "openapi.yaml", "/products/{sku}", 8080,
                 [("/products/A", 200), ("/products/missing", 404)])
        equal("запись перед обрывом", timeout_after_commit(8080, "/orders",
              json.dumps({"sku": "A", "quantity": 2}), headers), 201)
        equal("сразу после тайм-аута до повтора", balance(), "1|2|8")
        first = order(2, 201)
        equal("Location", first[1], f"/orders/{first[0]['order_id']}")
        equal("состояние после первой повторной отправки", balance(), "1|2|8")
    with serving(binary, 8080, dsn):
        equal("повтор после рестарта", order(2, 201), first)
        equal("конфликт тела", order(3, 409)[0], {"code": "key_conflict"})
        equal("после повтора и конфликта", balance(), "1|2|8")
        equal("ключ", sql("SELECT order_id FROM attempts WHERE buyer_id='demo' AND request_key='k7'"),
              str(first[0]["order_id"]))
    print("k7: 201, рестарт, 201, 409; заказы|штуки|остаток", balance())


def investor(root, tmp, sql, dsn):
    valuations(root)
    directory, lab = root / "labs/m06", root / "labs/m08"
    binary = tmp / "directory"
    build(directory, binary, dsn)
    with serving(binary, 8081, dsn):
        contract(directory / "openapi.yaml", "/portfolios/{id}", 8081,
                 [("/portfolios/P1", 200), ("/portfolios/P99", 404)])
    sql((lab / "schema.sql").read_text())
    binary = tmp / "import"
    build(lab, binary, dsn)
    first_file = (lab / "march.csv").read_bytes()
    overlap = (lab / "again.csv").read_bytes()
    def send(account, key, data, status):
        token = "demo" if account == "P1" else "reserve"
        body, _ = request(8082, "POST", f"/portfolios/{account}/imports", status, data,
                          {"Authorization": "Bearer " + token, "Idempotency-Key": key, "Content-Type": "text/csv"})
        return body
    with serving(binary, 8082, dsn):
        equal("приём файла", timeout_after_commit(8082, "/portfolios/P1/imports", first_file,
              {"Authorization": "Bearer demo", "Idempotency-Key": "k7", "Content-Type": "text/csv"}), 200)
        equal("перед повтором", sql("SELECT op_id,cash_kopecks FROM imported_cash"), "D1|70")
        first = send("P1", "k7", first_file, 200)
    with serving(binary, 8082, dsn):
        equal("перезапуск", send("P1", "k7", first_file, 200), first)
        equal("подмена файла", send("P1", "k7", overlap, 409), {"code": "key_conflict"})
        send("P1", "k8", overlap, 200)
        bad = b"op_id,cash_kopecks\nD3,10\nD1,71\n"
        equal("откат всего файла", send("P1", "k9", bad, 409), {"code": "operation_conflict"})
        send("P2", "k7", first_file, 200)
    rows = sql("SELECT account, op_id, cash_kopecks FROM imported_cash ORDER BY 1,2")
    equal("движения", rows.splitlines(), ["P1|D1|70", "P1|D2|30", "P2|D1|70"])
    totals = sql("SELECT account,count(*),sum(cash_kopecks) FROM imported_cash GROUP BY 1 ORDER BY 1")
    equal("остатки", totals.splitlines(), ["P1|2|100", "P2|1|70"])
    equal("квитанции", sql("SELECT count(*) FROM import_jobs"), "3")
    print(rows, totals, "квитанции: 3", sep="\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("project", choices=["marketplace", "investor"])
    args = parser.parse_args()
    scenario = marketplace if args.project == "marketplace" else investor
    with tempfile.TemporaryDirectory() as tmp, database() as (sql, dsn):
        scenario(Path.cwd(), Path(tmp), sql, dsn)

