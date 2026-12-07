"""Отдельный PostgreSQL с динамическим портом для одной учебной попытки."""

from contextlib import contextmanager
import subprocess
import time
from uuid import uuid4

import psycopg


@contextmanager
def database():
    name = "senior-" + uuid4().hex[:12]
    subprocess.run(
        [
            "docker",
            "run",
            "--rm",
            "-d",
            "--name",
            name,
            "--tmpfs",
            "/var/lib/postgresql/data",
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
            subprocess.check_output(["docker", "port", name, "5432/tcp"], text=True)
            .strip()
            .rsplit(":", 1)[1]
        )
        dsn = f"postgresql://postgres:local@127.0.0.1:{port}/postgres?sslmode=disable"
        for _ in range(120):
            try:
                with psycopg.connect(dsn, connect_timeout=1):
                    break
            except psycopg.OperationalError:
                time.sleep(0.25)
        else:
            raise TimeoutError("PostgreSQL не ответил")
        yield name, dsn
    finally:
        subprocess.run(["docker", "stop", name], check=True, stdout=subprocess.DEVNULL)
