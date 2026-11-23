"""Сверить фактические главы, переходы, локальные ссылки и редакционный стандарт Senior."""

from pathlib import Path
import re
import subprocess
import sys
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
LEVEL = ROOT / "03-Senior"


def targets(path):
    text = re.sub(r"^`{3}[^\n]*\n.*?^`{3}\s*$", "", path.read_text(), flags=re.M | re.S)
    # Скобки встречаются в настоящих именах русских уроков.
    for match in re.finditer(r"\]\(", text):
        start = match.end()
        depth = 1
        for end in range(start, len(text)):
            char = text[end]
            if char.isspace():
                raise ValueError(f"пробел в ссылке: {path.name} {text[start:end+1]}")
            if char == "(":
                depth += 1
            elif char == ")":
                depth -= 1
            if not depth:
                break
        else:
            raise ValueError(f"ссылка не закрыта: {path.name}")
        href = text[start:end]
        target = urlsplit(href)
        if target.scheme or target.netloc:
            continue
        dest = (path.parent / unquote(target.path)).resolve() if target.path else path
        if not dest.exists():
            raise ValueError(f"{path.name}: {href}")
        if target.fragment and dest.suffix == ".md":
            titles = re.findall(r"^#{1,6} (.+?)\s*$", dest.read_text(), re.M)
            anchors = {re.sub(r"[^\w\- ]", "", h.lower()).replace(" ", "-") for h in titles}
            if unquote(target.fragment) not in anchors:
                raise ValueError(f"нет якоря: {path.name} → {href}")
        yield dest


def codes(path, fmt):
    return re.findall(r"^\| \[(S\d+[a-z]?)" + fmt, path.read_text(), re.M)


def main():
    index = LEVEL / "README.md"
    dirs = sorted(d for d in LEVEL.iterdir() if re.fullmatch(r"S\d+[a-z]?-.+", d.name))
    names = [d.name.split("-")[0] for d in dirs]
    if not names or names != codes(ROOT / "ROADMAP.md", r"\.") or names != codes(index, " ·"):
        raise ValueError("разный порядок или состав глав в программах и на диске")
    toc = set(targets(index))
    roadmap = set(targets(ROOT / "ROADMAP.md"))
    if index not in set(targets(ROOT / "README.md")):
        raise ValueError("уровень недостижим с главной страницы")
    lessons = [sorted(d.glob("*.md")) for d in dirs]
    final = LEVEL / "Итоговая-работа.md"
    interview = LEVEL / "Собеседование.md"
    for i, parts in enumerate(lessons):
        if [p.name[:2] for p in parts][:3] != ["01", "02", "03"]:
            raise ValueError(f"неполная глава {names[i]}")
        if parts[0] not in roadmap:
            raise ValueError(f"неверная ссылка ROADMAP для {names[i]}")
        for j, part in enumerate(parts):
            if part not in toc:
                raise ValueError(f"нет ссылки на {part} в оглавлении")
            links = set(targets(part))
            # Переключатель частей связывает соседей в обе стороны.
            if j and parts[j - 1] not in links:
                raise ValueError(f"нет перехода назад из {part}")
            if j + 1 < len(parts) and parts[j + 1] not in links:
                raise ValueError(f"нет перехода дальше из {part}")
        if i and lessons[i - 1][0] not in set(targets(parts[0])):
            raise ValueError(f"нет ссылки к предыдущей главе из {parts[0]}")
        following = lessons[i + 1][0] if i + 1 < len(lessons) else final
        if following not in set(targets(parts[-1])):
            raise ValueError(f"нет ссылки на следующую главу из {parts[-1]}")
    for path in (final, interview, *LEVEL.glob("*/*.md")):
        list(targets(path))
    if interview not in set(targets(final)) or final not in set(targets(interview)):
        raise ValueError("проверь переходы между защитой и собеседованием")
    files = [p for parts in lessons for p in parts] + [final, interview]
    print(" → ".join(names), flush=True)
    return subprocess.run([sys.executable, ROOT / ".checks/check_lessons.py", *files]).returncode


if __name__ == "__main__":
    raise SystemExit(main())
