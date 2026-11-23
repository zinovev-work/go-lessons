"""Из корня учебной копии. Для живого стенда нужны зависимости проверки M20."""

import argparse
import concurrent.futures
import csv
import importlib.util
import json
import math
import os
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.request import Request, urlopen
from urllib.error import HTTPError
from http.client import HTTPException

from budget import valid_response


PORT = int(os.environ.get("M20_PORT_8080", 8080))


def middle(root):
    path = root / "labs/m20/check.py"
    spec = importlib.util.spec_from_file_location("middle_check", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def send(index, slow, quantity, start, offset, prefix):
    time.sleep(max(0, start + offset - time.monotonic()))
    checkout = index % 10 == 9
    key = f"{prefix}-{index}"
    if checkout:
        req = Request(
            f"http://127.0.0.1:{PORT}/orders",
            data=json.dumps({"sku": "S1", "quantity": quantity}).encode(),
            headers={
                "Authorization": "Bearer demo",
                "Idempotency-Key": key,
                "Content-Type": "application/json",
            },
        )
    else:
        req = Request(f"http://127.0.0.1:{PORT}/products/S1")
    begin = time.monotonic()
    code = 0
    sku = order_id = ""
    try:
        with urlopen(req, timeout=10) as response:
            code = response.status
            body = json.load(response)
        if isinstance(body, dict):
            if checkout and type(body.get("order_id")) is int:
                order_id = body["order_id"]
            elif not checkout:
                sku = body.get("sku", "")
        if slow and index % 100 == 99:
            time.sleep(0.6)  # задержка последней мили после фиксации заказа
    except HTTPError as exc:
        code = exc.code
        exc.close()
    except (OSError, HTTPException, ValueError):
        pass  # Незавершённый или нечитаемый ответ остаётся в знаменателе.
    end = time.monotonic()
    return dict(
        index=index,
        route="order" if checkout else "catalog",
        key=key,
        status=code,
        order_id=order_id,
        sku=sku,
        offset_ms=round(offset * 1000),
        dispatch_ms=round((begin - start - offset) * 1000, 2),
        ms=round((end - begin) * 1000, 2),
    )


def summarize(name, rows):
    for label in ("catalog", "order", "all"):
        selected = [r for r in rows if label == "all" or r["route"] == label]
        success = [r for r in selected if valid_response(r)]
        good = sum(r["ms"] <= 500 for r in success)
        values = sorted(r["ms"] for r in success)

        def percentile(p):
            return values[math.ceil(p * len(values)) - 1] if values else float("nan")

        print(
            f"{name} {label} good={good}/{len(selected)} ok={len(success)} "
            f"p95={percentile(.95):.2f} p99={percentile(.99):.2f} ms"
        )


def window(folder, name, slow=False, count=1000, quantity=1, interval=0.005):
    # Число клиентов превышает ожидаемое число запросов в полёте.
    with concurrent.futures.ThreadPoolExecutor(max_workers=48) as pool:
        start = time.monotonic()
        rows = list(
            pool.map(lambda i: send(i, slow, quantity, start, interval * i, name), range(count))
        )
    with (folder / (name + ".csv")).open("w", newline="") as dest:
        writer = csv.DictWriter(dest, rows[0].keys())
        writer.writeheader()
        writer.writerows(rows)
    summarize(name, rows)
    return rows


def check_stock(sql, rows, original):
    wanted = {r["key"]: int(r["order_id"]) for r in rows if r["route"] == "order" and valid_response(r)}
    stored = sql(
        """SELECT a.request_key,a.order_id FROM attempts a
        JOIN api_orders o ON o.id=a.order_id
        WHERE o.sku='S1' AND o.quantity=1 ORDER BY 1"""
    )
    actual = {key: int(value) for key, value in (line.split("|") for line in stored.splitlines())}
    stock = int(sql("SELECT stock FROM products WHERE sku='S1'"))
    count = int(sql("SELECT count(*) FROM api_orders WHERE sku='S1'"))
    expected = sum(r["route"] == "order" for r in rows)
    if wanted != actual or count != expected or stock != original - count:
        raise ValueError(f"расхождение заказов: HTTP={len(wanted)} SQL={count} stock={stock}")
    print(f"orders={count} stock={stock} keys=matched")


def run(root, folder):
    m20 = middle(root)
    folder.mkdir(parents=True, exist_ok=False)
    lab = root / "labs/j22"
    with tempfile.TemporaryDirectory() as tmp, m20.database() as (sql, dsn):
        binary = Path(tmp) / "shop"
        subprocess.run(["go", "build", "-o", binary, "."], check=True, cwd=lab)
        for file in ("schema.sql", "orders.sql", "attempts.sql"):
            sql((lab / file).read_text())
        sql("INSERT INTO products VALUES ('S1',12500,100)")
        with m20.serving(binary, PORT, dsn):
            for name in ("before", "slow"):
                sql(
                    "TRUNCATE attempts,api_orders RESTART IDENTITY; UPDATE products SET stock=100 WHERE sku='S1'"
                )
                rows = window(folder, name, slow=name == "slow")
                check_stock(sql, rows, 100)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project", type=Path)
    parser.add_argument("results", type=Path)
    args = parser.parse_args()
    run(args.project.resolve(), args.results)
