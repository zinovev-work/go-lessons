"""Запусти из корня инвестора в среде M29. Путь назначения должен быть новым."""

import csv
import importlib.util
from pathlib import Path
import sys
import tempfile

root = Path.cwd()
spec = importlib.util.spec_from_file_location("m29", root / "labs/m29/check.py")
m29 = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m29)
with tempfile.TemporaryDirectory() as work, m29.database() as (sql, dsn):
    m29.investor(root, Path(work), sql, dsn)
    rows = sql("SELECT account,op_id,cash_kopecks FROM imported_cash ORDER BY account,op_id")
    with Path(sys.argv[1]).open("x", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(["account", "id", "cents"])
        writer.writerows(line.split("|") for line in rows.splitlines())
