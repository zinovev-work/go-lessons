"""Обновление драйвера в новой копии проекта и возврат пары файлов."""

import argparse
import difflib
import os
from pathlib import Path
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(next(HERE.parent.glob("S05-*"))))
from postgres_lab import database


def output(args, cwd):
    return subprocess.check_output(args, cwd=cwd, text=True)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("student_project", type=Path)
    cli.add_argument("directory", type=Path)
    cli.add_argument("--version", default="v5.8.0")
    args = cli.parse_args()
    root = args.directory.resolve()
    root.mkdir()
    project = root / "student"
    lab = "labs/j22" if args.project == "shop" else "labs/m08"
    (project / "labs").mkdir(parents=True)
    shutil.copytree(args.student_project / lab, project / lab)
    tests_dir = "магазин" if args.project == "shop" else "инвестор"
    tests = next(HERE.parent.glob("S17-*")) / tests_dir
    for test in tests.glob("*_test.go"):
        if not (project / lab / test.name).is_file():
            shutil.copy(test, project / lab / test.name)
    module = project / "labs/j22" if args.project == "shop" else project
    if args.project == "invest":
        for file in ["go.mod", "go.sum"]:
            shutil.copy(args.student_project / file, module / file)
        report = project / "labs/m11"
        source_report = args.student_project / "labs/m11"
        if not (source_report / "returns.go").is_file():
            source_report = next(HERE.parents[1].glob("02-Middle/M11-*/пример"))
        shutil.copytree(source_report, report)
        shutil.copy(HERE / "проверка/report_test.go", report / "rounded_report_test.go")
    originals = {file: (module / file).read_bytes() for file in ["go.mod", "go.sum"]}
    pgx = "github.com/jackc/pgx/v5"
    restore = next(HERE.parent.glob("S14-*/restore.py"))
    for stage in ["before", "candidate", "rollback"]:
        if stage == "candidate":
            subprocess.run(["go", "get", pgx + "@" + args.version], cwd=module, check=True)
            for file, original in originals.items():
                diff = difflib.unified_diff(
                    original.decode().splitlines(True),
                    (module / file).read_text().splitlines(True),
                    fromfile="before/" + file,
                    tofile="candidate/" + file,
                )
                (root / (file + ".diff")).write_text("".join(diff))
        elif stage == "rollback":
            for file, b in originals.items():
                (module / file).write_bytes(b)
        print(stage, output(["go", "list", "-m", pgx], module).strip(), flush=True)
        (root / (stage + ".modules")).write_text(output(["go", "list", "-m", "all"], module))
        subprocess.run(["go", "mod", "verify"], cwd=module, check=True)
        subprocess.run(["go", "test", "-count=1", "."], cwd=project / lab, check=True)
        if args.project == "invest":
            subprocess.run(["go", "test", "-count=1", "-v", "."], cwd=report, check=True)
        subprocess.run(
            [sys.executable, str(restore), args.project, project, root / stage], check=True
        )
        with database() as (_, dsn):
            subprocess.run(
                ["go", "run", str(HERE / "проверка/pool.go")],
                cwd=module,
                check=True,
                env={**os.environ, "DATABASE_URL": dsn},
            )
        (root / (stage + ".build")).write_text(
            output(["go", "version", "-m", str(root / stage / "app")], module)
        )
    if (root / "rollback.modules").read_bytes() != (root / "before.modules").read_bytes():
        raise ValueError("граф после возврата отличается")


if __name__ == "__main__":
    main()
