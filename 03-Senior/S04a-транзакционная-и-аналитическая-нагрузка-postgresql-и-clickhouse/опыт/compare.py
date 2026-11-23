"""Один локальный Compose-проект на эксперимент. Нужны Docker Compose и Python 3.9+."""

import argparse
import hashlib
from pathlib import Path
import subprocess
import time
import uuid

HERE = Path(__file__).resolve().parent
cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("line", choices=("marketplace", "investor"))
args = cli.parse_args()
prefix = [
    "docker",
    "compose",
    "-f",
    str(HERE / "compose.yaml"),
    "-p",
    "s04a-" + uuid.uuid4().hex[:12],
    "--profile",
    "analytics",
]
pg = prefix + [
    "exec",
    "-T",
    "pg",
    "psql",
    "-XqAt",
    "-F",
    "\t",
    "-v",
    "ON_ERROR_STOP=1",
    "-U",
    "postgres",
]
ch = prefix + ["exec", "-T", "ch", "clickhouse-client", "--multiquery", "--query"]


def run(*cmd, data=""):
    return subprocess.check_output(cmd, text=True, input=data).strip()


def measure(cmd, data=""):
    start = time.monotonic()
    result = run(*cmd, data=data)
    return result, time.monotonic() - start


def oltp(analytics, query):
    run(*pg, "-c", "UPDATE balances SET cents=0")
    work = subprocess.Popen(
        prefix
        + [
            "exec",
            "-T",
            "pg",
            "pgbench",
            "-U",
            "postgres",
            "-n",
            "-c",
            "4",
            "--random-seed=42",
            "-R",
            "100",
            "-t",
            "100",
            "-f",
            "/tmp/deposit.sql",
            "postgres",
        ],
        text=True,
        stdout=subprocess.PIPE,
    )
    repetitions = 0
    start = time.monotonic()
    if analytics:
        for i in range(12):
            time.sleep(max(0, start + 0.25 * i - time.monotonic()))
            if work.poll() is not None:
                raise RuntimeError("транзакции закончились раньше последнего отчёта")
            run(*analytics, query)
            repetitions += 1
    output = work.communicate()[0]
    if work.returncode:
        raise RuntimeError(output)
    cents = int(run(*pg, "-c", "SELECT cents FROM balances"))
    accepted = int(
        next(
            l.split(":")[1].split("/")[0]
            for l in output.splitlines()
            if l.startswith("number of transactions actually")
        )
    )
    failed = int(
        next(
            l.split(":")[1].split()[0]
            for l in output.splitlines()
            if l.startswith("number of failed transactions")
        )
    )
    if cents != 400 or accepted != 400 or failed:
        raise ValueError(
            f"ожидали 400 записанных и 400 завершённых, без ошибок: cents={cents}, accepted={accepted}, failed={failed}"
        )
    print(
        "reports",
        repetitions,
        "committed",
        cents,
        *[l for l in output.splitlines() if l.startswith(("latency average", "number of failed"))],
    )


def compare(n, instruments):
    days = 365 if args.line == "investor" else 30
    source = sample(n, instruments, days)
    _, load_pg = measure(
        pg + ["-c", "TRUNCATE quotes; COPY quotes FROM STDIN WITH (FORMAT csv)"], data=source
    )
    _, load_ch = measure(ch + ["TRUNCATE TABLE quotes; INSERT INTO quotes FORMAT CSV"], data=source)
    query = "SELECT day, sku, max(price)-min(price) FROM quotes GROUP BY day, sku ORDER BY day,sku"
    summary = "SELECT count(*),min(price),max(price),count(DISTINCT sku) FROM quotes"
    control = run(*pg, "-c", summary)
    assert control == run(*ch, summary)
    # Это полная проверка всех групп по одной версии источника.
    baseline = run(*pg, "-c", query)
    ranges = {}
    for line in source.splitlines():
        day, sku, price, _ = map(int, line.split(","))
        low, high = ranges.get((day, sku), (price, price))
        ranges[(day, sku)] = min(low, price), max(high, price)
    direct = "\n".join(
        f"{day}\t{sku}\t{high-low}" for (day, sku), (low, high) in sorted(ranges.items())
    )
    assert baseline == run(*ch, query) == direct
    if args.line == "investor":
        latest_ch = "SELECT sku,argMax(price,version) FROM quotes GROUP BY sku ORDER BY sku"
        # DISTINCT ON с тем же максимумом использует индекс (sku,version).
        latest = "SELECT DISTINCT ON (sku) sku,price FROM quotes ORDER BY sku,version DESC"
        assert run(*pg, "-c", latest) == run(*ch, latest_ch)
    print(
        "rows min max symbols",
        control,
        "groups",
        len(baseline.splitlines()),
        "sha256",
        hashlib.sha256(baseline.encode()).hexdigest()[:16],
    )
    for label, cmd, load, size in [
        ("pg", pg + ["-c"], load_pg, "SELECT pg_total_relation_size('quotes')"),
        (
            "ch",
            ch,
            load_ch,
            "SELECT sum(bytes_on_disk) FROM system.parts WHERE active AND table='quotes' AND database=currentDatabase()",
        ),
    ]:
        _, elapsed = measure(cmd + [query])
        print(label, f"load_s={load:.3f} query_s={elapsed:.3f}", "bytes", run(*cmd, size))
    if n == (100000 if args.line == "investor" else 50000):
        for label, cmd in [("control", None), ("pg", pg + ["-c"]), ("ch", ch)]:
            print("OLTP", label, flush=True)
            oltp(cmd, query)
    point = "SELECT price FROM quotes WHERE sku=1 ORDER BY version DESC LIMIT 1"
    before = run(*pg, "-c", point)
    assert before == run(*ch, point)
    run(*pg, "-c", "ANALYZE quotes")
    indexed = run(*pg, "-c", "EXPLAIN (ANALYZE,BUFFERS) " + point)
    run(*pg, "-c", "DROP INDEX quotes_sku_version_idx")
    full = run(*pg, "-c", "EXPLAIN (ANALYZE,BUFFERS) " + point)
    assert before == run(*pg, "-c", point)
    run(*pg, "-c", "CREATE INDEX quotes_sku_version_idx ON quotes(sku,version DESC)")
    for label, plan in (("indexed", indexed), ("without_index", full)):
        print(
            label,
            *[
                line.strip()
                for line in plan.splitlines()
                if "Scan" in line or "Execution Time" in line
            ],
        )
    run(*ch, "INSERT INTO quotes VALUES (0,0,999999,999999)")
    assert run(*ch, query) != baseline
    print("extra quote detected")
    run(*ch, "TRUNCATE TABLE quotes; INSERT INTO quotes FORMAT CSV", data=source)
    assert run(*ch, query) == direct
    print("reloaded groups", len(direct.splitlines()))


def sample(n, instruments, days):
    return "".join(
        f"{(i//instruments)%days},{i%instruments},{100+(i*37)%701},{i}\n" for i in range(n)
    )


try:
    run(*prefix, "up", "-d")
    for attempt in range(60):
        try:
            run(*pg, "-c", "SELECT 1")
            run(*ch, "SELECT 1")
            break
        except subprocess.CalledProcessError:
            time.sleep(1)
    else:
        raise RuntimeError("СУБД не готовы")
    run(
        *pg,
        "-c",
        "CREATE TABLE quotes(day int,sku int,price int,version int); CREATE INDEX quotes_sku_version_idx ON quotes(sku,version DESC);"
        "CREATE TABLE balances(cents int); INSERT INTO balances VALUES (0)",
    )
    run(
        *ch,
        "CREATE TABLE quotes(day Int32,sku Int32,price Int32,version Int32) ENGINE=MergeTree ORDER BY(sku,day,version)",
    )
    run(
        *prefix,
        "exec",
        "-T",
        "pg",
        "sh",
        "-c",
        "cat > /tmp/deposit.sql",
        data="UPDATE balances SET cents=cents+1;\n",
    )
    stages = (
        [(5000, 2), (50000, 2)]
        if args.line == "marketplace"
        else [(10000, 2), (10000, 20), (100000, 20)]
    )
    for size, instruments in stages:
        compare(size, instruments)
finally:
    subprocess.run(prefix + ["down", "-v"], check=True)
