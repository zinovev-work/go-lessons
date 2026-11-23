"""Снять фазы TLS или сравнить одну и три реплики через Nginx."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import math
from pathlib import Path
import subprocess
import time
from urllib.request import urlopen

cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("work", type=Path)
cli.add_argument("project", help="имя Compose-проекта из S02")
cli.add_argument("line", choices=("marketplace", "investor"))
cli.add_argument("mode", choices=("tls", "scale"))
args = cli.parse_args()
compose = ["docker", "compose", "-p", args.project]
shop = args.line == "marketplace"
path = "/products/A" if shop else "/positions/P1"


def out(cmd, **kwargs):
    return subprocess.check_output(cmd, cwd=args.work, text=True, **kwargs).strip()


def command(*parts):
    return out(compose + list(parts))


def sql(stmt):
    return out(
        compose
        + [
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
        ],
        input=stmt,
    )


def tls():
    certs = args.work / "certs"
    certs.mkdir(exist_ok=True)
    out(
        [
            "openssl",
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-days",
            "1",
            "-subj",
            "/CN=senior.test",
            "-addext",
            "subjectAltName=DNS:senior.test",
            "-keyout",
            "certs/local.key",
            "-out",
            "certs/local.pem",
        ],
        stderr=subprocess.DEVNULL,
    )
    command("--profile", "tls", "up", "--build", "-d", "tls")
    port = command("port", "tls", "443").split(":")[-1]
    url = f"https://senior.test:{port}" + path
    fmt = "code=%{response_code} new=%{num_connects} dns=%{time_namelookup} tcp=%{time_connect} tls=%{time_appconnect} first=%{time_starttransfer}\n"
    base = [
        "curl",
        "-fsS",
        "--noproxy",
        "*",
        "--cacert",
        "certs/local.pem",
        "--resolve",
        f"senior.test:{port}:127.0.0.1",
        "-o",
        "/dev/null",
        "-w",
        fmt,
    ]
    print(out(base + [url]))
    print(out(base + [url + "?slow=1"]))
    print(out(base + [url, "-o", "/dev/null", url]))
    wrong = subprocess.run(
        [
            "curl",
            "-fsS",
            "--noproxy",
            "*",
            "--cacert",
            "certs/local.pem",
            "--resolve",
            f"other.test:{port}:127.0.0.1",
            f"https://other.test:{port}" + path,
        ],
        cwd=args.work,
        capture_output=True,
    )
    print("mismatch exit", wrong.returncode)
    if wrong.returncode != 60:
        raise ValueError(wrong.stderr)
    print("restored", out(base + [url]))


def series(url, expected, replicas):
    def read():
        start = time.monotonic()
        try:
            with urlopen(url, timeout=3) as response:
                host = response.getheader("X-Instance")
                body = json.load(response)
            valid = body == expected and bool(host)
            return valid, host, (time.monotonic() - start) * 1000
        except (OSError, ValueError):
            return False, "", (time.monotonic() - start) * 1000

    start = time.monotonic()
    with ThreadPoolExecutor(max_workers=32) as pool:
        items = []
        stats = None
        for i in range(300):
            time.sleep(max(0, start + i / 60 - time.monotonic()))
            items.append(pool.submit(read))
            if i == 80:
                ids = command("ps", "-q", "app").splitlines()
                stats = pool.submit(
                    out,
                    [
                        "docker",
                        "stats",
                        "--no-stream",
                        "--format",
                        "{{.CPUPerc}} {{.MemUsage}}",
                        *ids,
                    ],
                )
        samples = [item.result() for item in items]
    good = sorted(t for valid, _, t in samples if valid)
    hosts = {host for valid, host, _ in samples if valid}
    print(
        "ok",
        len(good),
        "errors",
        300 - len(good),
        "hosts",
        len(hosts),
        "p95/p99 ms",
        *(
            (round(good[math.ceil(q * len(good)) - 1], 2) for q in (0.95, 0.99))
            if good
            else ("NA", "NA")
        ),
    )
    print("docker stats", stats.result().replace("\n", " / "))
    if len(good) != 300 or len(hosts) != replicas:
        raise ValueError(
            f"проверка чтений: верных {len(good)}/300, реплик {len(hosts)}/{replicas}; ожидаем {expected}"
        )


def scale():
    proxy = "http://" + command("port", "proxy", "80")
    file = args.work / "source" / "march.csv"
    hdr = ["-H", "Authorization: Bearer demo", "-H", "Idempotency-Key: s03-control"]
    if shop:
        receipt = [
            "curl",
            "-fsS",
            *hdr,
            "-H",
            "Content-Type: application/json",
            "-d",
            '{"sku":"A","quantity":1}',
            proxy + "/orders",
        ]
        statement = "SELECT count(*),sum(quantity),(SELECT stock FROM products WHERE sku='A') FROM api_orders"
    else:
        receipt = [
            "curl",
            "-fsS",
            *hdr,
            "--data-binary",
            "@" + str(file.resolve()),
            proxy + "/portfolios/P1/imports",
        ]
        statement = "SELECT account,op_id,cash_kopecks FROM imported_cash ORDER BY 1,2"
    first = json.loads(out(receipt))
    ledger = sql(statement)
    if shop:
        price, stock = map(
            int, sql("SELECT price_kopecks,stock FROM products WHERE sku='A'").split("|")
        )
        expected = {"sku": "A", "price_kopecks": price, "stock": stock}
    else:
        count, cents = map(
            int,
            sql("SELECT count(*),sum(cash_kopecks) FROM imported_cash WHERE account='P1'").split(
                "|"
            ),
        )
        expected = {"account": "P1", "count": count, "cents": cents}
    for n in (1, 3, 2):
        command("up", "-d", "--scale", f"app={n}", "app", "proxy")
        time.sleep(2)
        series(proxy + path, expected, n)
        if json.loads(out(receipt)) != first or sql(statement) != ledger:
            raise ValueError("квитанция или данные изменились")
    print("replay", first, "ledger", ledger)


if args.mode == "tls":
    tls()
else:
    scale()
