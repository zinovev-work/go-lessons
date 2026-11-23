"""Построить учебный образ из копии своего приложения, подготовить файлы стенда."""

import argparse
import os
from pathlib import Path
import shutil
import subprocess

HERE = Path(__file__).resolve().parent
cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("project", type=Path, help="корень marketplace или investor")
cli.add_argument("work", type=Path, help="новая папка эксперимента")
cli.add_argument("--tag", required=True, help="уникальный локальный тег образа")
args = cli.parse_args()
project = args.project.resolve()
shop = project.name == "marketplace"
if not shop and project.name != "investor":
    cli.error("выбери корень marketplace или investor")
work = args.work.resolve()
work.mkdir(parents=True, exist_ok=False)
directory = work / "source"
origin = project / ("labs/j22" if shop else "labs/m08")
shutil.copytree(origin, directory)
if not (directory / "go.mod").is_file():
    for name in ("go.mod", "go.sum"):
        shutil.copy(project / name, directory)
shutil.copy(HERE / "service.go", directory)
p = directory / "main.go"
s = p.read_text()
handler = "mux" if shop else "handler(db)"
lines = [line for line in s.splitlines() if "log.Fatal(http.ListenAndServe(" in line]
if len(lines) != 1:
    raise ValueError("проверь точку запуска HTTP в " + str(p))
p.write_text(
    s.replace(
        lines[0],
        f" if err := serve({handler}, db, {str(not shop).lower()}); err != nil {{ log.Fatal(err) }}",
    )
)
subprocess.run(["gofmt", "-w", p], check=True)
engine = subprocess.check_output(
    ["docker", "version", "--format", "{{.Server.Arch}}"], text=True
).strip()
subprocess.run(
    ["go", "build", "-o", work / "server", "."],
    cwd=directory,
    check=True,
    env={**os.environ, "GOOS": "linux", "GOARCH": engine, "CGO_ENABLED": "0"},
)
(work / "Dockerfile").write_text(
    'FROM scratch\nCOPY server /server\nUSER 65534\nENTRYPOINT ["/server"]\n'
)
(work / ".dockerignore").write_text("*\n!server\n!nginx.conf\n!tls.conf\n!certs/\n!certs/*\n")
subprocess.run(["docker", "build", "-t", args.tag, "."], cwd=work, check=True)
sql = ["schema.sql", "orders.sql", "attempts.sql"] if shop else ["schema.sql"]
(work / "init.sql").write_text("\n".join((origin / f).read_text() for f in sql))
for file in ("compose.yaml", "nginx.conf", "tls.conf", "mixed.js"):
    shutil.copy(HERE / file, work)
(work / ".env").write_text(f"APP_IMAGE={args.tag}\n")
print(work)
