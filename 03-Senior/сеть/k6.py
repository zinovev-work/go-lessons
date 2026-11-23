"""Запустить три ступени через Service и проверить записи в изолированной базе."""

import argparse
import json
import re
from pathlib import Path
import subprocess
import time
import uuid

cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("namespace")
cli.add_argument("line", choices=("marketplace", "investor"))
cli.add_argument("replicas", type=int, choices=(1, 2, 3))
cli.add_argument("result", type=Path)
cli.add_argument("--warm", action="store_true")
cli.add_argument("--bad-stock", action="store_true", help="контрольный дефект магазина")
args = cli.parse_args()
args.result.mkdir(parents=True, exist_ok=False)
shop = args.line == "marketplace"
k = ["kubectl", "-n", args.namespace]
name = "catalog" if shop else "investor-api"
run_id = "load-" + uuid.uuid4().hex[:10]
script = Path(__file__).with_name("mixed.js")


def run(*cmd, data=None):
    return subprocess.check_output(k + list(cmd), text=True, input=data).strip()


def query(q):
    return run(
        "exec", "-i", "db", "--", "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", data=q
    )


def usage():
    nodes = json.loads(run("get", "node", "-o", "json"))
    samples = {}
    for node in nodes["items"]:
        data = json.loads(
            run(
                "get", "--raw", "/api/v1/nodes/" + node["metadata"]["name"] + "/proxy/stats/summary"
            )
        )
        for pod in data["pods"]:
            ref = pod["podRef"]
            if ref["namespace"] == args.namespace and (
                ref["name"].startswith(name + "-") or ref["name"] == "db"
            ):
                samples[ref["name"]] = (
                    pod["cpu"].get("usageCoreNanoSeconds", 0),
                    pod["memory"].get("workingSetBytes", 0),
                )
    return samples


# Ограничь потенциально разрушительный сброс учебным namespace, созданным cluster.py.
ctx = run("config", "current-context")
if (
    not ctx.startswith("kind-")
    or run("get", "ns", args.namespace, "-o", "jsonpath={.metadata.labels.go-senior-lab}") != "true"
):
    cli.error("для этого опыта нужен новый namespace, созданный cluster.py")
run("scale", "deployment/" + name, "--replicas=" + str(args.replicas))
run("rollout", "status", "deployment/" + name, "--timeout=180s")
if shop:
    stock = 1 if args.bad_stock else 10000
    query(
        f"TRUNCATE attempts,api_orders RESTART IDENTITY; UPDATE products SET stock={stock} WHERE sku='A';"
    )
else:
    query("TRUNCATE imported_cash,import_jobs RESTART IDENTITY")
url = "http://" + name + ":8080"
if args.warm:
    path = "/products/A" if shop else "/positions/P1"
    run(
        "exec",
        "observer",
        "--",
        "sh",
        "-ec",
        'for i in $(seq 1 100); do curl -fsS "$1" >/dev/null; done',
        "warm",
        url + path,
    )
print("running", args.line, args.replicas, run_id, flush=True)
run("create", "configmap", run_id, "--from-file=mixed.js=" + str(script))
pod = {
    "apiVersion": "v1",
    "kind": "Pod",
    "metadata": {"name": run_id},
    "spec": {
        "restartPolicy": "Never",
        "containers": [
            {
                "name": "k6",
                "image": "grafana/k6:0.54.0",
                "imagePullPolicy": "IfNotPresent",
                "args": ["run", "/scripts/mixed.js"],
                "env": [{"name": "LINE", "value": args.line}, {"name": "BASE", "value": url}],
                "volumeMounts": [{"name": "scripts", "mountPath": "/scripts", "readOnly": True}],
            }
        ],
        "volumes": [{"name": "scripts", "configMap": {"name": run_id}}],
    },
}
initial = usage()
run("create", "-f", "-", data=json.dumps(pod))
deadline = time.monotonic() + 240
while time.monotonic() < deadline:
    phase = run("get", "pod", run_id, "-o", "jsonpath={.status.phase}")
    if phase in ("Succeeded", "Failed"):
        break
    time.sleep(1)
else:
    raise TimeoutError(run("describe", "pod", run_id))
logs = run("logs", run_id)
(args.result / "k6.txt").write_text(logs + "\n")
print(
    "\n".join(
        l
        for l in logs.splitlines()
        if any(
            n in l
            for n in (
                "scenario:step",
                "accepted_operations",
                "completed_good",
                "bad_result",
                "http_req_duration",
                "dropped_iterations",
                "http_req_failed",
                "iterations.",
            )
        )
    )
)
final = usage()
(args.result / "resources.json").write_text(
    json.dumps({"initial": initial, "final": final}, indent=2) + "\n"
)
for pod_name in sorted(initial.keys() & final.keys()):
    print(
        pod_name,
        "cpu_s",
        round((final[pod_name][0] - initial[pod_name][0]) / 1e9, 3),
        "working_set_bytes",
        final[pod_name][1],
    )
control = query(
    "SELECT count(*),coalesce(sum(quantity),0),(SELECT stock FROM products WHERE sku='A') FROM api_orders"
    if shop
    else "SELECT account,count(*),sum(cash_kopecks) FROM imported_cash GROUP BY account ORDER BY account"
)
print("ledger", control)
(args.result / "ledger.txt").write_text(control + "\n")
if phase != "Succeeded":
    raise SystemExit("порог нарушен: " + str(args.result / "k6.txt"))
matched = re.search(r"accepted_operations\.*:\s*(\d+)", logs)
if not matched:
    raise ValueError("нет счётчика подтверждённых операций")
accepted = int(matched.group(1))
if shop:
    orders, units, remaining = map(int, control.split("|"))
    assert orders == units == accepted and units + remaining == stock and orders >= 225
else:
    owner, count, cents = control.split("|")
    assert owner == "P1" and int(count) == int(cents) == accepted and int(count) >= 225
