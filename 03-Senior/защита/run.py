"""Python 3.9+. Запуск из любой папки; результаты каждого опыта хранятся отдельно."""
import argparse
from collections import Counter
import csv
import json
import math
import subprocess
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from pathlib import Path
from urllib.request import Request, urlopen
from urllib.parse import urlsplit

HERE = Path(__file__).resolve().parent


def request(url, payload=None):
    body = json.dumps(payload).encode() if payload is not None else None
    with urlopen(Request(url, data=body), timeout=15) as response:
        return response.read()


def submit(url, item, scheduled, origin):
    started = time.monotonic()
    try:
        with urlopen(Request(url + "/apply", data=json.dumps(item).encode()), timeout=15) as response:
            trace = response.headers["X-Trace-ID"]
            receipt = json.load(response)
        if any(receipt[field] != item[field] for field in ("Account", "ID", "Cents")):
            raise ValueError("квитанция не соответствует отправленной операции")
        error, lag = "", receipt["LagMS"]
    except (OSError, ValueError, KeyError) as exc:
        error, lag, trace = str(exc), "", ""
    return {"account": item["Account"], "trace": trace, "id": item["ID"], "offset_ms": round(scheduled * 1000),
            "dispatch_ms": round((started - origin - scheduled) * 1000, 2),
            "http_ms": round((time.monotonic() - started) * 1000, 2),
            "apply_ms": lag, "error": error}


def stop(process):
    if process.poll() is None:
        process.terminate()
        process.wait(timeout=5)


def launch(stack, binary, directory, name, args):
    log = stack.enter_context((directory / (name + ".log")).open("w"))
    p = subprocess.Popen([str(binary), *args], stdout=subprocess.PIPE,
                         stderr=log, text=True)
    stack.callback(stop, p)
    url = p.stdout.readline().strip()
    p.stdout.close()
    if not url.startswith("http://127.0.0.1:"):
        raise RuntimeError(f"Сервис {name} не запустился. Подробности в {log.name}")
    return p, url


def reconciled(state, expected, totals):
    records = state["records"]
    actual = {(r["Account"], r["ID"]): r["Cents"] for r in records}
    return (actual == expected and len(records) == state["count"] == len(expected)
            and state["accounts"] == totals and state["balance"] == sum(totals.values()))


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("directory", type=Path, help="новая папка результатов")
    cli.add_argument("--delay", default="20ms")
    cli.add_argument("--stop-replica", action="store_true")
    cli.add_argument("--input", type=Path, default=HERE / "operations.csv")
    cli.add_argument("--batches", type=int, default=20)
    args = cli.parse_args()
    with args.input.open() as source:
        rows = list(csv.DictReader(source))
    if not rows or args.batches < 1 or len({(r["account"], r["id"]) for r in rows}) != len(rows):
        cli.error("нужен непустой источник с уникальными парами счёт, ID и batches >= 1")
    operations = [{"Account": r["account"], "ID": f"{i:02}-{r['id']}", "Cents": int(r["cents"])}
                  for i in range(args.batches) for r in rows]
    if args.stop_replica and len(operations) < 8:
        cli.error("для проверки остановки и возврата реплики нужно не меньше восьми запросов")
    args.directory.mkdir(parents=True, exist_ok=False)
    events = []
    def record(phase):
        events.append({"stage": phase, "time_ns": time.time_ns()})
    with ExitStack() as stack:
        temp = stack.enter_context(tempfile.TemporaryDirectory())
        binary = Path(temp) / "portfolio"
        subprocess.run(["go", "build", "-o", binary, HERE / "main.go"], check=True)
        workers = [launch(stack, binary, args.directory, f"worker-{n}",
                          ["-delay", args.delay]) for n in range(2)]
        _, url = launch(stack, binary, args.directory, "gateway",
                        ["-role", "gateway", "-peers", ",".join(w[1] for w in workers)])
        with ThreadPoolExecutor(max_workers=len(operations)) as clients:
            record("load started")
            start = time.monotonic()
            futures = []
            for idx, item in enumerate(operations):
                offset = idx * 0.005
                time.sleep(max(0, start + offset - time.monotonic()))
                futures.append(clients.submit(submit, url, item, offset, start))
                if idx == len(operations) // 3:
                    profile = request(workers[0][1] + "/debug/pprof/goroutine?debug=2")
                    (args.directory / "goroutines.txt").write_bytes(profile)
                if args.stop_replica and idx == len(operations) // 2:
                    stop(workers[1][0])
                    record("worker 1 stopped")
                if args.stop_replica and idx == 3 * len(operations) // 4:
                    address = urlsplit(workers[1][1]).netloc
                    launch(stack,binary,args.directory,"worker-restored",["-listen",address,"-delay",args.delay])
                    record("worker 1 restarted")
            samples = [f.result() for f in futures]
        record("load finished")
        before_replay = json.loads(request(url + "/state"))
        (args.directory / "before-replay.json").write_text(json.dumps(before_replay, indent=2))
        replay = json.loads(request(url + "/apply", operations[0]))
        if (replay["Account"],replay["ID"],replay["Cents"]) != (
                operations[0]["Account"],operations[0]["ID"],operations[0]["Cents"]):
            raise ValueError("повтор вернул другую операцию")
        state = json.loads(request(url + "/state"))
    (args.directory / "events.json").write_text(json.dumps(events, indent=2))
    with (args.directory / "samples.csv").open("w", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=list(samples[0]))
        writer.writeheader()
        writer.writerows(samples)
    expected = {(op["Account"], op["ID"]): op["Cents"] for op in operations}
    totals = Counter()
    for row in rows:
        totals[row["account"]] += int(row["cents"]) * args.batches
    errors = sum(bool(x["error"]) for x in samples)
    before_ok = reconciled(before_replay, expected, dict(totals))
    after_ok = reconciled(state, expected, dict(totals))
    print(f"before_replay={before_ok} after_replay={after_ok}")
    ok = not errors and before_ok and after_ok
    if args.stop_replica:
        ok = (ok and "stage=retry" in (args.directory / "gateway.log").read_text()
              and "stage=calculate" in (args.directory / "worker-restored.log").read_text())
    (args.directory / "state.json").write_text(json.dumps(state, indent=2))
    success = [s for s in samples if not s["error"]]
    print(f"requests={len(samples)} errors={errors} records={state['count']} cents={state['balance']}")
    print("accounts", sorted(state["accounts"].items()))
    if success:
        for key in ("http_ms", "apply_ms"):
            values = sorted(s[key] for s in success)
            print(f"p95_{key}={values[math.ceil(0.95 * len(values)) - 1]:.2f}")
            print(f"p99_{key}={values[math.ceil(0.99 * len(values)) - 1]:.2f}")
    print("reconciled=" + str(ok))
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
