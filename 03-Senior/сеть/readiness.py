"""Потеря всех подключений PostgreSQL и восстановление readiness в выделенном namespace."""

import json
import subprocess
import sys
import time

namespace, service = sys.argv[1:]
k = ["kubectl", "-n", namespace]


def get(*args):
    return subprocess.check_output(k + list(args), text=True).strip()


if (
    not get("config", "current-context").startswith("kind-")
    or get("get", "ns", namespace, "-o", "jsonpath={.metadata.labels.go-senior-lab}") != "true"
):
    raise ValueError("нужен namespace опыта cluster.py")


def admin(q):
    return get(
        "exec",
        "db",
        "--",
        "psql",
        "-XqAt",
        "-v",
        "ON_ERROR_STOP=1",
        "-U",
        "postgres",
        "-d",
        "template1",
        "-c",
        q,
    )


def observations(n):
    for _ in range(90):
        items = json.loads(get("get", "pod", "-l", "app=" + service, "-o", "json"))["items"]
        states = sorted(
            (
                v["metadata"]["uid"],
                v["status"]["containerStatuses"][0]["ready"],
                v["status"]["containerStatuses"][0]["restartCount"],
            )
            for v in items
        )
        if len(states) == 2 and sum(r for uid, r, c in states) == n:
            return states
        time.sleep(0.5)
    raise TimeoutError(states)


before = observations(2)
started = time.monotonic()
path = "/products/A" if service == "catalog" else "/positions/P1"
url = "http://" + service + ":8080" + path
snapshot = get("exec", "observer", "--", "curl", "-fsS", url)
try:
    admin("ALTER DATABASE postgres ALLOW_CONNECTIONS false")
    admin("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='postgres'")
    down = observations(0)
    excluded_seconds = time.monotonic() - started
    denied = subprocess.run(
        k + ["exec", "observer", "--", "curl", "-fsS", "--max-time", "3", url], capture_output=True
    )
    if not denied.returncode:
        raise RuntimeError("запрос обслужен при отсутствии готовых реплик")
finally:
    restored = time.monotonic()
    admin("ALTER DATABASE postgres ALLOW_CONNECTIONS true")
after = observations(2)
recovery_seconds = time.monotonic() - restored
assert before == after and [(uid, c) for uid, _, c in before] == [(uid, c) for uid, _, c in down]
assert snapshot == get("exec", "observer", "--", "curl", "-fsS", url)
print(f"exclusion_s={excluded_seconds:.3f} recovery_s={recovery_seconds:.3f}")
print("ready 2 -> 0 -> 2; UIDs and restarts unchanged; restored", snapshot)
