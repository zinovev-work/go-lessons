"""Сверка SLI с фактическими строками оценки M10. Запуск из корня инвестора."""

import subprocess

query = """.read labs/m10/valuation.sql
SELECT account,day,shares,coalesce(quote_day,'?'),coalesce(total,'?')
FROM valued WHERE edition='M05' ORDER BY account,day;
"""
out = subprocess.run(
    ["sqlite3", "-batch", "-bail", ":memory:"],
    input=query,
    text=True,
    capture_output=True,
    check=True,
)
rows = [r.split("|") for r in out.stdout.splitlines() if r.startswith(("P1|", "P2|"))][-4:]
assert len(rows) == 4
for account, day, shares, quote, total in rows:
    print(account, day, "ready=" + str(total != "?"), "quote=" + quote, "total=" + total)
# Учебный календарь. После закрытия пятницы и до закрытия понедельника
# обещаем котировку последней завершившейся сессии.
last_close = {
    "пятница, после закрытия": "2025-02-28",
    "суббота": "2025-02-28",
    "понедельник, после закрытия": "2025-03-03",
}
p1 = next(r for r in rows if r[:2] == ["P1", "2025-02-28"])
for window, target in last_close.items():
    print(window, "fresh=" + str(p1[3] == target))
assert {r[0]: r[4] for r in rows if r[1] == "2025-02-28"} == {"P1": "106927", "P2": "50000"}
