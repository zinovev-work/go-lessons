"""Запусти из корня инвестора в среде M20. Путь назначения должен быть новым."""

import csv
import importlib.util
from pathlib import Path
import sys
import tempfile

root = Path.cwd()
spec = importlib.util.spec_from_file_location("m20", root / "labs/m20/check.py")
m20 = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m20)
with tempfile.TemporaryDirectory() as work, m20.database() as (sql, dsn):
    m20.investor(root, Path(work), sql, dsn)
    rows = sql("SELECT account,op_id,cash_kopecks FROM imported_cash ORDER BY account,op_id")
    with Path(sys.argv[1]).open("x", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(["account", "id", "cents"])
        writer.writerows(line.split("|") for line in rows.splitlines())
