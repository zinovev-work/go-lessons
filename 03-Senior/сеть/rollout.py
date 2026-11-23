"""Проверять ответ через Service до удаления Pod, во время замены и после Ready."""

import argparse
import json
from pathlib import Path
import subprocess
import time

cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("namespace")
cli.add_argument("line", choices=("marketplace", "investor"))
a = cli.parse_args()
k = ["kubectl", "-n", a.namespace]
shop = a.line == "marketplace"
name = "catalog" if shop else "investor-api"
path = "/products/A" if shop else "/positions/P1"


def get(*args):
    return subprocess.check_output(k + list(args), text=True).strip()


def pods():
    result = json.loads(get("get", "pod", "-l", "app=" + name, "-o", "json"))
    return {p["metadata"]["name"]: p["metadata"]["uid"] for p in result["items"]}


def sample():
    return json.loads(
        get(
            "exec",
            "observer",
            "--",
            "curl",
            "-fsS",
            "--max-time",
            "2",
            "http://" + name + ":8080" + path,
        )
    )


expected = sample()
before = pods()
if len(before) != 2:
    raise RuntimeError(before)
old = sorted(before)[0]
print("before", expected, "ready", len(before), flush=True)
get("delete", "pod", old, "--wait=false")
errors, seen = [], 0
deadline = time.monotonic() + 90
while time.monotonic() < deadline:
    try:
        value = sample()
        if value != expected:
            errors.append(str(value))
        seen += 1
    except subprocess.CalledProcessError as exc:
        errors.append(str(exc))
    after = pods()
    ready = get("get", "deploy", name, "-o", "jsonpath={.status.readyReplicas}")
    if (
        set(before.values()) != set(after.values())
        and old not in after
        and ready == "2"
        and seen >= 5
    ):
        break
else:
    raise TimeoutError("замена не завершилась")
print("during samples", seen, "errors", len(errors), "after", sample(), "ready", ready)
if errors or sample() != expected:
    raise RuntimeError(errors)
