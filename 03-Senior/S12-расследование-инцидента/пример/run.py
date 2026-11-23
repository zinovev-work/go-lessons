"""Запускай из корня учебника. Go, Docker, PostgreSQL 17."""

import argparse
import os
import shutil
import subprocess
import tempfile
import time
import uuid
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("project", choices=["shop", "invest"])
parser.add_argument("module", type=Path, help="папка с go.mod и go.sum для pgx/v5")
args = parser.parse_args()
with tempfile.TemporaryDirectory() as temp:
    work = Path(temp)
    for filename in ["go.mod", "go.sum"]:
        if (args.module / filename).is_file():
            shutil.copy(args.module / filename, work / filename)
    shutil.copy(Path(__file__).with_name("pool.go"), work / "pool.go")
    subprocess.run(["go", "mod", "tidy"], cwd=work, check=True)
    subprocess.run(["go", "build", "-o", work / "pool", "."], cwd=work, check=True)
    name = "s12-" + uuid.uuid4().hex[:12]
    subprocess.run(
        [
            "docker",
            "run",
            "-d",
            "--rm",
            "--name",
            name,
            "-p",
            "127.0.0.1::5432",
            "-e",
            "POSTGRES_PASSWORD=local",
            "postgres:17",
        ],
        check=True,
        stdout=subprocess.DEVNULL,
    )
    try:
        port = (
            subprocess.check_output(["docker", "port", name, "5432"], text=True)
            .strip()
            .split(":")[-1]
        )
        for _ in range(100):
            if (
                subprocess.run(
                    ["docker", "exec", name, "pg_isready", "-qh", "127.0.0.1", "-U", "postgres"]
                ).returncode
                == 0
            ):
                break
            time.sleep(0.15)
        else:
            raise TimeoutError("PostgreSQL")
        for mode in ["inside", "outside"]:
            subprocess.run(
                ["docker", "exec", name, "createdb", "-U", "postgres", mode], check=True
            )
            print(mode, flush=True)
            subprocess.run(
                [work / "pool", args.project, mode],
                check=True,
                env={
                    **os.environ,
                    "DATABASE_URL": f"postgres://postgres:local@127.0.0.1:{port}/{mode}?sslmode=disable",
                },
            )
            rows = subprocess.check_output(
                [
                    "docker",
                    "exec",
                    name,
                    "psql",
                    "-XAt",
                    "-U",
                    "postgres",
                    "-d",
                    mode,
                    "-c",
                    "SELECT id,account,delta FROM effects ORDER BY id",
                ],
                text=True,
            ).splitlines()
            expected = [f"{i}|{1+i%2}|{-2 if args.project=='shop' else 70+i}" for i in range(10)]
            if rows != expected:
                raise ValueError(f"ошибка сверки журнала: {rows}")
    finally:
        subprocess.run(["docker", "stop", name], check=True, stdout=subprocess.DEVNULL)
