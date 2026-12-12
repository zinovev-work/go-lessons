#!/usr/bin/env python3
"""Сверить уровень целиком: главы на диске и в плане, переходы, локальные ссылки и редакционный стандарт.

    python3 .checks/check_senior.py                   # Senior и уровни, которые ещё наполняются
    python3 .checks/check_senior.py 07 AI-инженер     # выбранные уровни: номер, имя или папка
    python3 .checks/check_senior.py all               # все уровни курса

Для каждого уровня проверяется:
  состав    — главы пронумерованы подряд и на диске идут в порядке плана (ROADMAP.md); оглавление уровня (README.md)
              перечисляет все главы плана в том же порядке; уровень достижим с главной страницы;
              число уроков в таблице корневого README.md равно числу строк уровня в плане;
  главы     — у каждой написанной главы есть части 01, 02 и 03; ROADMAP.md и оглавление ссылаются
              на её файлы; переключатель частей связывает соседние части в обе стороны; первая
              часть ссылается на предыдущую главу, последняя — на следующую главу или итоговую работу;
  уровень   — есть итоговая работа и собеседование, они ссылаются друг на друга; относительные
              ссылки всех файлов ведут на существующие файлы, якоря — на существующие заголовки;
  редакция  — все файлы уровня проходят check_lessons.py.

Главы, которые есть в плане, но ещё не написаны, перечисляются отдельно и ошибкой не считаются:
уровень можно наполнять по одной главе. Ссылки на такую главу в соседних главах, оглавлении и плане
должны стоять уже сейчас — они заработают, когда файл появится.

Все проблемы выводятся разом, а не по одной за запуск. Код выхода 1, если есть хоть одна.
"""
from pathlib import Path
import re
import subprocess
import sys
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
CODE = r"(?:AI|[JMSLTA])[0-9]{2}[a-z]?"             # так же, как в check_lessons.py
CHAPTER_DIR = re.compile(r"[A-Z]+[0-9]+[A-Za-z]*-.+")
LEVEL_DIR = re.compile(r"0\d-.+")
LEVEL_PREFIXES = {"01": "J", "02": "M", "03": "S", "04": "T", "05": "L", "06": "A", "07": "AI"}
DEFAULT = ("03", "07")                          # без аргументов: по номеру уровня
LEVEL_FILES = ("Итоговая-работа.md", "Собеседование.md")
PARTS = ("01", "02", "03")


def links(path):
    """Относительные ссылки файла: (цель без фрагмента, фрагмент). Нарушенная разметка — ValueError."""
    text = re.sub(r"^`{3}[^\n]*\n.*?^`{3}\s*$", "", path.read_text(encoding="utf-8"), flags=re.M | re.S)
    # Скобки встречаются в настоящих именах русских уроков.
    for match in re.finditer(r"\]\(", text):
        start = match.end()
        depth = 1
        for end in range(start, len(text)):
            char = text[end]
            if char.isspace():
                raise ValueError(f"пробел в ссылке: {text[start:end + 1][:80]}")
            if char == "(":
                depth += 1
            elif char == ")":
                depth -= 1
            if not depth:
                break
        else:
            raise ValueError("ссылка не закрыта")
        target = urlsplit(text[start:end])
        if target.scheme or target.netloc:
            continue
        dest = (path.parent / unquote(target.path)).resolve() if target.path else path
        yield dest, unquote(target.fragment)


def plan():
    """Главы плана по уровням: {папка уровня: [(код, название, цель ссылки на теорию)]} в порядке чтения."""
    out = {}
    for line in (ROOT / "ROADMAP.md").read_text(encoding="utf-8").splitlines():
        row = re.match(r"^\| \[(" + CODE + r")\. (.*?)\]\((.+?\.md)\) \|", line)
        if row:
            code, title, target = row.groups()
            out.setdefault(target.split("/")[0], []).append((code, title, target))
    return out


def written(level: Path) -> list:
    """Папки написанных глав уровня: названа по коду главы и содержит хотя бы один файл урока."""
    return sorted(d for d in level.iterdir()
                  if d.is_dir() and CHAPTER_DIR.fullmatch(d.name) and any(d.glob("*.md")))


def valid_code_sequence(codes: list, prefix: str) -> bool:
    """Проверить подряд идущие номера с необязательными буквенными подглавами (например, AI06a)."""
    expected_num = 1
    last_num = 0
    next_letter = "a"
    for code in codes:
        m = re.fullmatch(re.escape(prefix) + r"([0-9]{2})([a-z]?)", code)
        if not m:
            return False
        num, letter = int(m[1]), m[2]
        if not letter:
            if num != expected_num:
                return False
            last_num = num
            expected_num += 1
            next_letter = "a"
        else:
            if num != last_num or letter != next_letter:
                return False
            next_letter = chr(ord(next_letter) + 1)
    return expected_num > 1


def check_level(level: Path, chapters: list) -> list:
    """Проблемы уровня: пустой список значит, что состав, переходы и ссылки в норме."""
    bad = []
    index = level / "README.md"
    final, interview = (level / name for name in LEVEL_FILES)
    theory = {code: (ROOT / unquote(target)).resolve() for code, _, target in chapters}
    folders = {t.parent for t in theory.values()}
    names = [d.name.split("-")[0] for d in written(level)]
    files = [p for d in written(level) for p in sorted(d.glob("*.md"))]

    def broken(path: Path) -> None:
        """Ссылки файла. Вести в никуда может только ссылка на часть ненаписанной главы плана."""
        try:
            found = list(links(path))
        except ValueError as e:
            bad.append(f"{path.relative_to(ROOT)}: {e}")
            return
        for dest, fragment in found:
            if not dest.exists():
                if dest.parent not in folders:
                    bad.append(f"битая ссылка: {path.relative_to(ROOT)} → {dest.relative_to(ROOT)}")
            elif fragment and dest.suffix == ".md":
                titles = re.findall(r"^#{1,6} (.+?)\s*$", dest.read_text(encoding="utf-8"), re.M)
                anchors = {re.sub(r"[^\w\- ]", "", h.lower()).replace(" ", "-") for h in titles}
                if fragment not in anchors:
                    bad.append(f"нет якоря: {path.relative_to(ROOT)} → #{fragment}")

    # Состав: план, оглавление уровня, диск и строка в корневом README.md.
    codes = [code for code, _, _ in chapters]
    prefix = LEVEL_PREFIXES[level.name[:2]]
    if not valid_code_sequence(codes, prefix):
        bad.append(f"уроки уровня должны идти подряд с {prefix}01 (допустимы промежуточные с буквой)")
    unknown = [d.name for d, name in zip(written(level), names) if name not in codes]
    if unknown:
        bad.append("главы на диске отсутствуют в плане ROADMAP.md: " + ", ".join(unknown))
    if [name for name in names if name in codes] != [code for code in codes if code in names]:
        bad.append("порядок глав на диске расходится с планом ROADMAP.md")
    toc = []
    if not index.exists():
        bad.append("нет оглавления уровня: README.md")
    else:
        toc = [dest for dest, _ in links(index)]
        listed = re.findall(r"^\| \[(" + CODE + r") · ", index.read_text(encoding="utf-8"), re.M)
        if listed != codes:
            lost, extra = sorted(set(codes) - set(listed)), sorted(set(listed) - set(codes))
            bad.append("оглавление уровня расходится с планом ROADMAP.md"
                       + (f", нет глав {', '.join(lost)}" if lost else "")
                       + (f", лишние главы {', '.join(extra)}" if extra else "")
                       + ("" if lost or extra else ": другой порядок"))
    root = ROOT / "README.md"
    row = re.search(r"^\| \[[^\]]+\]\(" + re.escape(level.name) + r"/README\.md\) \| (\d+) \|",
                    root.read_text(encoding="utf-8"), re.M) if root.exists() else None
    if not row:
        bad.append("уровня нет в таблице корневого README.md")
    elif int(row[1]) != len(chapters):
        bad.append(f"в корневом README.md у уровня {row[1]} уроков, а в плане {len(chapters)}")

    # Написанные главы: части, оглавление, переключатель, переходы к соседним главам.
    for i, (code, _, target) in enumerate(chapters):
        if code not in names:
            continue
        parts = sorted(theory[code].parent.glob("*.md"))
        absent = [n for n in PARTS if not any(p.name.startswith(n) for p in parts)]
        if absent:
            bad.append(f"неполная глава {code}: нет частей {', '.join(absent)}")
        if not theory[code].exists():
            bad.append(f"неверная ссылка ROADMAP для {code}: {target}")
        for part in parts:
            if part not in toc:
                bad.append(f"нет ссылки на {part.relative_to(ROOT)} в оглавлении")
            linked = {dest for dest, _ in links(part)}
            # Переключатель частей связывает соседей в обе стороны.
            j = parts.index(part)
            if j and parts[j - 1] not in linked:
                bad.append(f"нет перехода назад из {part.relative_to(ROOT)}")
            if j + 1 < len(parts) and parts[j + 1] not in linked:
                bad.append(f"нет перехода дальше из {part.relative_to(ROOT)}")
        if parts:
            first = {dest for dest, _ in links(parts[0])}
            last = {dest for dest, _ in links(parts[-1])}
            # Соседняя глава может быть ещё не написана: ссылка на неё всё равно должна стоять.
            if i and theory[chapters[i - 1][0]] not in first:
                bad.append(f"нет ссылки к предыдущей главе из {parts[0].relative_to(ROOT)}")
            following = theory[chapters[i + 1][0]] if i + 1 < len(chapters) else final
            if following not in last:
                bad.append(f"нет ссылки на следующую главу из {parts[-1].relative_to(ROOT)}")

    # Файлы уровня и все ссылки.
    for path in (index, final, interview, *files):
        if path.exists():
            broken(path)
    if not final.exists() or not interview.exists():
        bad.append("нет файлов уровня: " + ", ".join(p.name for p in (final, interview) if not p.exists()))
    elif final not in {d for d, _ in links(interview)} or interview not in {d for d, _ in links(final)}:
        bad.append("проверь переходы между защитой и собеседованием")
    return bad


def main() -> int:
    levels = [d for d in sorted(ROOT.iterdir()) if d.is_dir() and LEVEL_DIR.fullmatch(d.name)]
    wanted = [a.lower() for a in sys.argv[1:]]
    if not wanted:
        chosen = [d for d in levels if d.name[:2] in DEFAULT]
    elif wanted == ["all"]:
        chosen = levels
    else:
        chosen = [d for d in levels if any(
            w in (d.name.lower(), d.name[:2], d.name.split("-", 1)[1].lower()) for w in wanted)]
        if len(chosen) != len(set(wanted)):
            sys.exit("не понял уровень: " + ", ".join(wanted))
    chapters = plan()
    total = rc = 0
    for level in chosen:
        planned = chapters.get(level.name)
        if planned is None:
            print(f"{level.name}: в ROADMAP.md нет строк уровня")
            total += 1
            continue
        bad = check_level(level, planned)
        done = [d.name.split("-")[0] for d in written(level)]
        missing = [code for code, _, _ in planned if code not in done]
        print(f"{level.name}: написано {len(done)} из {len(planned)} глав", flush=True)
        if done:
            print(" → ".join(done), flush=True)
        if missing:
            print("ждут написания: " + ", ".join(missing), flush=True)
        for problem in bad:
            print(f"FAIL {problem}")
        total += len(bad)
        files = [p for d in written(level) for p in sorted(d.glob("*.md"))]
        files += [level / name for name in LEVEL_FILES if (level / name).exists()]
        if files:
            rc = max(rc, subprocess.run([sys.executable, ROOT / ".checks/check_lessons.py", *files]).returncode)
    print(f"уровней: {len(chosen)}, проблем состава и ссылок: {total}")
    return 1 if total or rc else 0


if __name__ == "__main__":
    raise SystemExit(main())
