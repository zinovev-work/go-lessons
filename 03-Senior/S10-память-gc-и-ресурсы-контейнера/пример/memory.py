"""Сравнить фиксированные импорты M13a в отдельных cgroup v2. Python 3.9+, Go, Docker."""

import argparse
import math
import re
import time
import os
from pathlib import Path
import subprocess
import tempfile
import uuid

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("project", choices=("shop", "invest"))
parser.add_argument("source", type=Path, help="gc_explore.go из M13a")
parser.add_argument("output", type=Path)
args = parser.parse_args()
args.output.mkdir(parents=True, exist_ok=False)
image = "postgres:17"  # Тот же Linux-образ, что в Middle. Сервер БД здесь не запускается.
arch = subprocess.check_output(
    ["docker", "image", "inspect", "--format", "{{.Architecture}}", image], text=True
).strip()

# memory.peak включает память ОС, учтённую в группе. Отдельная cgroup на каждый опыт.
script = """
set -eu
seq 1 12 | xargs -n 1 -P "$3" sh -ec '/measure "$0" "$1" "/tmp/$2.heap" > "/tmp/$2.log"' "$1" "$2"
cat /tmp/*.log
printf 'peak_bytes='; cat /sys/fs/cgroup/memory.peak
printf 'limit_bytes='; cat /sys/fs/cgroup/memory.max
cat /sys/fs/cgroup/cpu.stat
"""
with tempfile.TemporaryDirectory() as temp:
    binary = Path(temp) / "observe"
    subprocess.run(
        ["go", "build", "-o", binary, args.source],
        env={**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch},
        check=True,
    )
    wrapper = Path(temp) / "measure"
    subprocess.run(
        ["go", "build", "-o", wrapper, Path(__file__).with_name("measure.go")],
        env={**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch},
        check=True,
    )
    for mode, workers in [("share", 1), ("copy", 1), ("copy", 2)]:
        name = "s10-" + uuid.uuid4().hex[:12]
        out = args.output / f"{mode}-{workers}"
        out.mkdir()
        subprocess.run(
            [
                "docker",
                "create",
                "--name",
                name,
                "--memory=192m",
                "--memory-swap=192m",
                "--cpus=1",
                "--entrypoint",
                "sh",
                image,
                "-c",
                script,
                "sh",
                mode,
                args.project,
                str(workers),
            ],
            check=True,
            stdout=subprocess.DEVNULL,
        )
        try:
            subprocess.run(["docker", "cp", binary, name + ":/observe"], check=True)
            subprocess.run(["docker", "cp", wrapper, name + ":/measure"], check=True)
            start = time.monotonic()
            output = subprocess.check_output(["docker", "start", "-a", name], text=True)
            code = subprocess.check_output(
                ["docker", "inspect", "-f", "{{.State.ExitCode}}", name], text=True
            ).strip()
            if code != "0":
                raise RuntimeError(f"контейнер {name} завершился с кодом {code}")
            print(
                f"{mode} workers={workers} wall_ms={1000*(time.monotonic()-start):.0f}",
                flush=True,
            )
            samples = sorted(int(n) for n in re.findall(r"wall_us=(\d+)", output))
            rss = max(int(n) for n in re.findall(r"rss_peak_kib=(\d+)", output))
            if len(samples) != 12:
                raise ValueError("завершены не все 12 импортов")
            print(
                "completed=12 errors=0 p95_ms=%.1f p99_ms=%.1f rss_peak_kib=%d"
                % (samples[math.ceil(0.95 * len(samples)) - 1] / 1000, samples[-1] / 1000, rss)
            )
            print(output.split("wall_us=", 1)[0], end="")
            print("peak_bytes=" + output.split("peak_bytes=")[1], end="")
            (out / "metrics.txt").write_text(output)
            for i in [1]:
                subprocess.run(
                    ["docker", "cp", f"{name}:/tmp/{i}.heap", out / f"{i}.heap"], check=True
                )
        finally:
            subprocess.run(["docker", "rm", "-f", name], check=True, stdout=subprocess.DEVNULL)
