"""Развернуть приложение Middle в новом namespace активного учебного kind-кластера."""

import argparse
import json
from pathlib import Path
import subprocess

p = argparse.ArgumentParser(description=__doc__)
p.add_argument("work", type=Path, help="папка результата build.py")
p.add_argument("namespace", help="новое имя")
p.add_argument("line", choices=("marketplace", "investor"))
a = p.parse_args()
k = ["kubectl", "-n", a.namespace]


def call(*args, **kwargs):
    return subprocess.run([*k, *args], check=True, text=True, **kwargs)


def apply(obj):
    call("apply", "-f", "-", input=json.dumps(obj))


context = subprocess.check_output(["kubectl", "config", "current-context"], text=True).strip()
if not context.startswith("kind-"):
    p.error("укажи KUBECONFIG выделенного кластера kind")
call("create", "namespace", a.namespace)
call("label", "namespace", a.namespace, "go-senior-lab=true")
call(
    "create",
    "secret",
    "generic",
    "db-login",
    "--from-literal=POSTGRES_PASSWORD=training",
    "--from-literal=DATABASE_URL=postgres://postgres:training@db:5432/postgres?sslmode=disable",
)
call("create", "configmap", "settings", "--from-literal=PGAPPNAME=" + a.line)
env = [{"secretRef": {"name": "db-login"}}]
apply(
    {
        "apiVersion": "v1",
        "kind": "Pod",
        "metadata": {"name": "db", "labels": {"app": "db"}},
        "spec": {
            "containers": [
                {
                    "name": "db",
                    "image": "postgres:17",
                    "envFrom": env,
                    "readinessProbe": {
                        "exec": {"command": ["pg_isready", "-h", "localhost", "-U", "postgres"]},
                        "periodSeconds": 1,
                    },
                }
            ]
        },
    }
)
call("expose", "pod", "db", "--port=5432")
call("wait", "--for=condition=Ready", "pod/db", "--timeout=180s")
call(
    "exec",
    "-i",
    "db",
    "--",
    "psql",
    "-Xq",
    "-v",
    "ON_ERROR_STOP=1",
    "-U",
    "postgres",
    input=(a.work / "init.sql").read_text(),
)
shop = a.line == "marketplace"
name = "catalog" if shop else "investor-api"
path = "/products/A" if shop else "/positions/P1"
image = (a.work / ".env").read_text().strip().split("=", 1)[1]
labels = {"app": name}
container = {
    "name": "app",
    "image": image,
    "imagePullPolicy": "IfNotPresent",
    "envFrom": [*env, {"configMapRef": {"name": "settings"}}],
    "resources": {
        "requests": {"cpu": "100m", "memory": "32Mi"},
        "limits": {"cpu": "500m", "memory": "128Mi"},
    },
    "readinessProbe": {
        "httpGet": {"path": path, "port": 8080},
        "periodSeconds": 1,
        "failureThreshold": 2,
    },
    "lifecycle": {"preStop": {"sleep": {"seconds": 5}}},
    "livenessProbe": {"tcpSocket": {"port": 8080}, "periodSeconds": 10},
}
apply(
    {
        "apiVersion": "apps/v1",
        "kind": "Deployment",
        "metadata": {"name": name},
        "spec": {
            "replicas": 2,
            "selector": {"matchLabels": labels},
            "template": {"metadata": {"labels": labels}, "spec": {"containers": [container]}},
        },
    }
)
call("expose", "deployment", name, "--port=8080")
call("rollout", "status", "deployment/" + name, "--timeout=180s")
call(
    "run",
    "observer",
    "--image=nginx:1.28-alpine",
    "--restart=Never",
    "--command",
    "--",
    "sleep",
    "86400",
)
call("wait", "--for=condition=Ready", "pod/observer", "--timeout=180s")
print(context, a.namespace, name, path)
