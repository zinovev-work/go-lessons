#!/usr/bin/env python3
"""Проверка уроков учебника Go.

    python3 .checks/check_lessons.py                 # все уроки курса, краткий итог
    python3 .checks/check_lessons.py ФАЙЛ [ФАЙЛ …]   # выбранные файлы, полный отчёт

Что проверяется для каждого файла:
  структура — frontmatter и навигация сохраняются относительно HEAD с учётом
              переходов между главами в текущем ROADMAP.md; глава внесена в
              ROADMAP.md и в оглавление уровня;
              заголовок соответствует frontmatter; катки (<details>) парные,
              каждый тег на своей строке, пустые строки вокруг содержимого;
              fences кода парные; относительные ссылки ведут на существующие файлы;
              не осталось заглушек вида <!-- … -->;
              в теории нет имён из сюжета практики;
              файл оформлен по стандарту урока (обязательные разделы,
              вопросы с ответами под катом — пороги в FORMAT ниже, свои для
              кодовой, экспериментальной и артефактной главы).
  текст     — дубли предложений и слов, смешанные алфавиты в одном слове,
              «вы»-формы (в курсе принято обращение на «ты»), известный мусор.
Структурные проблемы — FAIL (код выхода 1), текстовые — WARN.
В кратком итоге отдельно перечислены главы, которые есть в плане, но ещё не написаны:
уровень можно наполнять по одной главе, они ошибкой не считаются. Состав уровня целиком —
переходы между главами, оглавление и итоговые файлы — сверяет check_senior.py.
"""
import re
import subprocess
import sys
from functools import lru_cache
from pathlib import Path
from urllib.parse import unquote

REPO = Path(__file__).resolve().parent.parent
STORY = re.compile(
    r"маркетплейс|инвестпорт|портфел|магазин|самовывоз|доставк|Каталог товаров|"
    r"name\.go|editor-check|shopName|docker-check|site-check",
    re.I,
)
# Код главы состоит из префикса уровня, двух цифр и необязательной буквы для промежуточных глав.
CODE = r"(?:AI|[JMSLTA])[0-9]{2}[a-z]?"
JUNK = ["Answer", "repairing", "surprises", "TODO", "FIXME", "QNA", "PART2", "PART3"]
YOU_PLURAL = re.compile(
    r"\b(?:создайте|нажмите|выберите|запустите|проверьте|откройте|выполните|"
    r"напишите|найдите|попробуйте|запишите|верните|прочитайте|сравните|замените|"
    r"поднимитесь|соберите|пересоберите|сохраните|установите|поставьте|щелкните|"
    r"убедитесь|повторите|перейдите|откатите|доведите)\b",
    re.I,
)
# Тип главы по уровню: (тип по умолчанию, {код главы: тип}). Вне словаря глава кодовая.
# Новую главу Senior и выше впиши сюда одновременно со строкой в ROADMAP.md
# (STANDARD.md, «Типы глав»).
LEVEL_TYPES = {
    "03": ("эксперимент", {"S23": "код"}),
    "04": ("артефакт", {"T04": "эксперимент", "T05": "код"}),
    "05": ("артефакт", {}),
    "06": ("код", {"A01": "артефакт", "A02": "артефакт", "A03": "артефакт", "A04": "артефакт",
                   "A07": "артефакт", "A11": "артефакт",
                   "A05": "эксперимент", "A06": "эксперимент", "A08": "эксперимент",
                   "A09": "эксперимент", "A10": "эксперимент"}),
    "07": ("код", {"AI01": "артефакт", "AI21a": "артефакт", "AI25": "артефакт",
                   "AI10": "код", "AI11": "эксперимент", "AI13": "код",
                   "AI08": "эксперимент", "AI14": "эксперимент", "AI15": "эксперимент",
                   "AI16": "эксперимент", "AI17": "эксперимент", "AI18": "эксперимент",
                   "AI19": "эксперимент", "AI21": "эксперимент", "AI24": "эксперимент"}),
}


def chapter_type(path: Path) -> str:
    """Тип главы задаёт результат практики: код, измерение или документ (STANDARD.md, «Типы глав»)."""
    default, special = LEVEL_TYPES.get(path.parent.parent.name[:2], ("код", {}))
    code = path.parent.name.split("-")[0]
    return special.get(code, default)


def rubric_rows(raw: str) -> int:
    """Число критериев в разделе «Критерии приёмки»: пронумерованные строки таблицы или списка."""
    _, _, rest = raw.partition("\n## Критерии приёмки\n")
    section = re.split(r"\n(?:## |<details>)", rest, maxsplit=1)[0]
    return sum(1 for line in section.split("\n")
               if re.match(r"^\|\s*\d+\s*\||^\d+\. ", line))


# (тип главы) -> (тип файла) -> (обязательные разделы, минимум катков «Ответ»).
# Кортеж среди разделов — любой из перечисленных заголовков; первый из них предпочтителен.
# Если второй вариант — каток (<summary>), он равноценен первому и предупреждения нет.
HOMEWORK = ["## Как это связано с практикой", "## Критерии приёмки", "## Вопросы"]
FORMAT = {
    "код": {
        "Теория": (["## Вопросы для самопроверки"], 11),
        "Практика": (["## Что делаем", "## Что получилось"], 0),
        "Домашнее задание": (HOMEWORK, 7),
    },
    "эксперимент": {
        "Теория": (["## Вопросы для самопроверки"], 10),
        "Практика": ([("## Что проверяем", "## Что делаем"), "## Что получилось"], 0),
        "Домашнее задание": (HOMEWORK, 7),
    },
    "артефакт": {
        "Теория": (["## Вопросы для самопроверки"], 10),
        "Практика": (["## Что делаем", "## Черновик", "## Критика", "## Вторая версия",
                      "## Что получилось"], 0),
        "Домашнее задание": (
            ["## Как это связано с практикой", "## Критерии приёмки",
             ("## Разбор решения", "<summary>Разбор решения</summary>"), "## Вопросы"], 7),
    },
}
RUBRIC_MIN = 8   # минимум критериев в «Критерии приёмки» домашки артефактной главы
# Файлы уровня лежат рядом с главами, а не в папке главы: к ним не применимы строка плана,
# оглавление уровня, формат заголовка урока и блок «Навигация». Проверяются только текстовые правила.
LEVEL_FILES = ("итоговая работа", "Собеседование")

# Нижняя граница глубины: (тип главы) -> (тип файла) -> (строк, блоков вывода ```text).
# Ориентир для кодовой главы — принятые уроки J01–J05: теория 335–483, практика 390–806,
# домашка 262–387 строк. Для остальных типов — пилотные S13, T07, L05. Порог ловит
# явно тонкий урок, целиком он не является.
DEPTH = {
    "код": {"Теория": (260, 0), "Практика": (260, 3), "Домашнее задание": (200, 2)},
    "эксперимент": {"Теория": (160, 0), "Практика": (180, 3), "Домашнее задание": (120, 2)},
    "артефакт": {"Теория": (120, 0), "Практика": (150, 0), "Домашнее задание": (100, 0)},
}
WORD = re.compile(r"[A-Za-zА-Яа-яЁё]+")
CYR = re.compile(r"[А-Яа-яЁё]")
LAT = re.compile(r"[A-Za-z]")
CJK = re.compile(r"[\u3000-\u303f\u3400-\u9fff\uff00-\uffef]")


def head_text(rel: str) -> str:
    out = subprocess.run(
        ["git", "-C", str(REPO), "show", f"HEAD:{rel}"], capture_output=True, text=True
    )
    return out.stdout if out.returncode == 0 else ""


def frontmatter(text: str) -> str:
    if not text.startswith("---\n"):
        return ""
    end = text.find("\n---\n", 4)
    return text[: end + 5] if end != -1 else ""


def nav_block(text: str) -> str:
    lines = text.split("\n")
    if "## Навигация" not in lines:
        return ""
    out = []
    for line in lines[lines.index("## Навигация"):]:
        if line.startswith("## ") and line != "## Навигация":
            break
        out.append(line)
    return "\n".join(out).strip()


@lru_cache(maxsize=1)
def roadmap_chapters():
    """Строки плана в порядке чтения, сгруппированные по уровню."""
    levels = {}
    text = (REPO / "ROADMAP.md").read_text(encoding="utf-8")
    for code, title, target in roadmap_rows(text, CODE):
        levels.setdefault(target.split("/")[0], []).append((code, title, target))
    return levels


def roadmap_rows(text: str, code_pattern: str):
    return re.findall(r"^\| \[(" + code_pattern + r")\. ([^\n]*?)\]\(([^\n]+?\.md)\) \|", text, re.M)


@lru_cache(maxsize=1)
def renumbered_codes() -> dict:
    """Сопоставить коды HEAD и рабочего дерева по названию папки главы."""
    def chapter_key(target: str) -> tuple:
        level, directory, _ = unquote(target).split("/", 2)
        return level, directory.partition("-")[2]

    current = {chapter_key(target): code for chapters in roadmap_chapters().values()
               for code, _, target in chapters}
    previous = {code: current.get(chapter_key(target), code)
                for code, _, target in roadmap_rows(head_text("ROADMAP.md"), CODE)}
    return {old: new for old, new in previous.items() if old != new}


def unwritten() -> list[str]:
    """Уровни, где в плане больше глав, чем написано: по строке на уровень."""
    out = []
    for level, chapters in roadmap_chapters().items():
        missing = [(i, code) for i, (code, _, target) in enumerate(chapters)
                   if not any((REPO / unquote(target)).parent.glob("*.md"))]
        if missing:
            out.append(f"{level}: в плане глав {len(chapters)}, на диске {len(chapters) - len(missing)}, "
                       f"ещё не написаны {len(missing)} ({spans(missing)})")
    return out


def spans(missing: list) -> str:
    """Коды ненаписанных глав подряд сжаты в диапазон: AI01–AI02, AI04–AI25."""
    runs = []
    for i, code in missing:
        if runs and i == runs[-1][-1][0] + 1:
            runs[-1].append((i, code))
        else:
            runs.append([(i, code)])
    shown = [run[0][1] if len(run) == 1 else f"{run[0][1]}–{run[-1][1]}" for run in runs]
    return ", ".join(shown[:8]) + (", …" if len(shown) > 8 else "")


@lru_cache(maxsize=1)
def pending_theories() -> frozenset:
    """Файлы теорий глав, которые есть в плане, но ещё не написаны. Ссылка на такую главу
    в навигации обязательна уже сейчас и заработает, когда глава появится (check_senior.py)."""
    out = set()
    for chapters in roadmap_chapters().values():
        for _, _, target in chapters:
            theory = (REPO / unquote(target)).resolve()
            if not any(theory.parent.glob("*.md")):
                out.add(theory)
    return frozenset(out)


def planned_navigation(nav: str, path: Path) -> str:
    """Обновить переходы к соседним главам по текущему плану."""
    level = path.parent.parent.name
    chapters = roadmap_chapters().get(level, [])
    code = path.parent.name.split("-")[0]
    index = next((i for i, chapter in enumerate(chapters) if chapter[0] == code), None)
    if index is None:
        return nav
    for step, prefix in [(-1, "← "), (1, "Далее · ")]:
        neighbor = index + step
        if not 0 <= neighbor < len(chapters):
            continue
        number, title, target = chapters[neighbor]
        href = "../" + target.split("/", 1)[1]
        pattern = (r"\[" + prefix + r"(?:" + CODE + r" · [^\]]+|Итоговая работа)"
                   r"\]\(\.\./[^\n]*?\.md\)")
        nav = re.sub(pattern, lambda m: m[0] if m[0].endswith(f"]({href})")
                     else f"[{prefix}{number} · {title}]({href})", nav)
    return nav


def plain(text: str) -> str:
    """Проза без блоков кода и строчного кода — для текстовых проверок."""
    out, fence = [], False
    for line in text.split("\n"):
        if line.startswith("```"):
            fence = not fence
            continue
        if not fence:
            out.append(re.sub(r"`[^`]*`", "", line))
    return "\n".join(out)


def plan_missing(rel: str, kind: str, raw: str) -> list[str]:
    """Числа и слова в «…» из ячейки урока в таблице ROADMAP.md, которых нет в файле."""
    if kind not in ("Практика", "Домашнее задание"):
        return []
    folder = rel.rpartition("/")[0]
    marker = f"]({folder}/01-Теория"
    row = next((l for l in (REPO / "ROADMAP.md").read_text(encoding="utf-8").split("\n")
                if marker in l), None)
    if not row:
        return []
    cells = [c.strip() for c in re.split(r"(?<=\s)\|(?=\s)", row)]
    if len(cells) != 3:          # [строка со ссылкой, практика, домашка]
        return []
    cell = cells[1] if kind == "Практика" else cells[2]
    have = [re.sub(r"[\s.,]", "", m.group(0)) for m in
            re.finditer(r"\d[\d\s]*(?:[.,]\d+)?", raw)]
    missing = []
    for m in re.finditer(r"\d[\d\s]*(?:[.,]\d+)?", cell):
        d = re.sub(r"[\s.,]", "", m.group(0)).lstrip("0")
        if len(d) >= 2 and not any(d in h for h in have):
            missing.append(m.group(0).strip())
    missing += [f"«{q}»" for q in re.findall(r"«([^»]{3,40})»", cell) if q not in raw]
    return missing


def check(path: Path) -> tuple[list[str], list[str]]:
    rel = path.relative_to(REPO).as_posix()
    raw = path.read_text(encoding="utf-8")
    old = head_text(rel)
    lines = raw.split("\n")
    fail, warn = [], []

    fm, fm_old = frontmatter(raw), frontmatter(old)
    if not fm:
        fail.append("frontmatter не найден")
    elif fm_old and fm != fm_old:
        fail.append("frontmatter отличается от HEAD")
    kind_field = re.search(r'^тип: (.+)$', fm, re.M)
    kind = kind_field[1].strip('"') if kind_field else "?"
    code_field = re.search(r'^урок: (.+)$', fm, re.M)
    code = code_field[1].strip('"') if code_field else "?"
    if kind not in LEVEL_FILES:   # файл уровня — не урок: строка плана, оглавление и навигация к нему не относятся
        chapters = roadmap_chapters().get(path.parent.parent.name, [])
        if not any(number == code and target.startswith(path.parent.relative_to(REPO).as_posix() + "/")
                   for number, _, target in chapters):
            fail.append("строка урока отсутствует в ROADMAP.md")
        index = REPO / path.parent.parent.name / "README.md"
        if not index.exists() or f"({path.parent.name}/01-Теория" not in \
                index.read_text(encoding="utf-8"):
            fail.append("главы нет в оглавлении уровня (README.md)")
    ctype = chapter_type(path)
    title = next((l for l in lines if l.startswith("# ")), "")
    if not title.startswith("# "):
        fail.append("нет заголовка файла")
    elif kind not in LEVEL_FILES and (not title.startswith(f"# {code}. ") or not title.endswith(f"· {kind}")):
        fail.append(f"заголовок не соответствует frontmatter: {title!r}")

    nav, nav_old = nav_block(raw), nav_block(old)
    if nav_old:
        codes = renumbered_codes()
        nav_old = re.sub(r"\b" + CODE + r"\b", lambda match: codes.get(match[0], match[0]), nav_old)
    if not nav:
        if kind not in LEVEL_FILES:
            fail.append("нет блока «## Навигация»")
    elif nav != planned_navigation(nav, path):
        fail.append("переход между главами не совпадает с ROADMAP.md")
    elif nav_old and nav != nav_old and nav != planned_navigation(nav_old, path):
        fail.append("блок «## Навигация» отличается от HEAD и переходов по ROADMAP.md")

    depth = 0
    for no, line in enumerate(lines, 1):
        if "<details" in line or "</details" in line:
            if line.strip() == "<details>":
                if depth:
                    fail.append(f"L{no}: вложенный <details>")
                depth += 1
                if no < len(lines) and not lines[no].startswith("<summary>"):
                    fail.append(f"L{no}: после <details> нет <summary>")
            elif line.strip() == "</details>":
                if depth != 1:
                    fail.append(f"L{no}: лишний </details>")
                depth = 0
                if no >= 2 and lines[no - 2].strip() != "":
                    fail.append(f"L{no}: перед </details> нет пустой строки")
            else:
                fail.append(f"L{no}: тег details не на отдельной строке")
        if line.startswith("<summary>"):
            if depth != 1 or not line.rstrip().endswith("</summary>"):
                fail.append(f"L{no}: повреждённый <summary>")
            if no < len(lines) and lines[no].strip() != "":
                fail.append(f"L{no}: после <summary> нет пустой строки")
        if "<!--" in line and "вывод описан словами" not in line:
            fail.append(f"L{no}: осталась заглушка {line.strip()[:40]!r}")
    if depth:
        fail.append("незакрытый <details>")

    if sum(1 for l in lines if l.startswith("```")) % 2:
        fail.append("непарные fences кода")

    if kind == "Задачник" or path.name.startswith("04-Задачник"):
        if kind != "Задачник":
            fail.append("для четвёртой части нужен тип «Задачник»")
        solution = "<details>\n<summary>Разбор решения</summary>\n\n"
        intro, marker, rest = raw.partition(solution)
        task, examples, cases = intro.partition("\n## Примеры\n")
        if "\n## Задача\n" not in task or not examples or not cases.strip():
            fail.append("перед разбором нужны открытые разделы «Задача» и «Примеры»")
        answer, closed, _ = rest.partition("\n</details>")
        if not marker or not closed or not answer.strip() or raw.count("<details>") != 1:
            fail.append("задачнику нужен один кат «Разбор решения» с содержимым")

    # Адреса ссылок вида ](...) с пробелами (%20) и скобками в именах файлов уроков.
    targets, pos = [], 0
    while True:
        i = raw.find("](", pos)
        if i == -1:
            break
        j, depth = i + 2, 0
        while j < len(raw):
            c = raw[j]
            if c == "(":
                depth += 1
            elif c == ")":
                if depth == 0:
                    break
                depth -= 1
            elif c in " \t\n<":
                break
            j += 1
        pos = j + 1
        targets.append(raw[i + 2:j])
    pending = pending_theories()
    for target in targets:
        if re.match(r"^[a-z]+:", target) or ("." not in target and "/" not in target):
            continue
        dest = (path.parent / unquote(target.split("#")[0])).resolve()
        if not dest.exists() and dest not in pending:
            fail.append(f"битая ссылка: {target}")

    rule = FORMAT[ctype].get(kind)
    if rule:
        sections, answers = rule
        missing, relaxed = [], []
        for h in sections:
            options = h if isinstance(h, tuple) else (h,)
            if not any(o in lines for o in options):
                missing.append(" или ".join(options))
            elif options[0] not in lines and not options[1].startswith("<summary>"):
                relaxed.append(options[0])
        if missing:
            fail.append("нет разделов по стандарту: " + ", ".join(missing))
        for h in relaxed:
            warn.append(f"вместо «{h}» стоит другой заголовок; после переработки нужен «{h}»")
        got = raw.count("<summary>Ответ</summary>")
        if got < answers:
            fail.append(f"ответов под катом {got}, нужно не меньше {answers}")
        floor, outputs = DEPTH[ctype][kind]
        if len(lines) < floor:
            fail.append(f"урок слишком тонкий: {len(lines)} строк, меньше {floor} "
                        f"(тип главы «{ctype}»; принятые уроки заметно длиннее — см. DEPTH)")
        if ctype == "артефакт" and kind == "Домашнее задание" and rubric_rows(raw) < RUBRIC_MIN:
            fail.append(f"в рубрике «Критерии приёмки» {rubric_rows(raw)} критериев, "
                        f"нужно не меньше {RUBRIC_MIN}")
        shown = len(re.findall(r"^```text\n", raw, re.M))
        if shown < outputs and "<!-- вывод описан словами:" not in raw:
            fail.append(f"показанных блоков вывода {shown}, нужно не меньше {outputs}: "
                        f"вывод показывают блоком, а не пересказывают")
        for item in plan_missing(rel, kind, raw):
            warn.append(f"из плана урока в ROADMAP нет в этом файле: {item}")

    prose = plain(raw)
    if kind == "Теория":
        # Названия темы и ссылок заданы оглавлением. Проверяем авторский текст.
        body = raw.removeprefix(fm).replace(nav, "", 1)
        body = body.replace(title, "", 1).lstrip()
        if re.match(r"^\[[^\]]+\]\(\.\./README\.md\)", body):
            _, _, body = body.partition("\n")
        lesson_prose = plain(body)
        hits = [
            no for no, line in enumerate(lesson_prose.split("\n"), 1)
            if STORY.search(line) and "02-Практика%20(" not in line
        ]
        if hits:
            fail.append(f"теория упоминает сюжет практики, строки {hits}")

    for token in JUNK:
        if token in raw:
            warn.append(f"мусорное слово {token!r}")
    seen = {}
    # Строки таблиц не считаются: таблица вправе повторять заголовки (лист самооценки).
    running = "\n".join(l for l in prose.split("\n") if not l.startswith("|"))
    for m in re.finditer(r"[^.!?\n«»][^.!?\n]{25,}[.!?](?=\s|$)", running):
        key = re.sub(r"\s+", " ", m.group(0)).strip().lower()
        seen.setdefault(key, []).append(running.count("\n", 0, m.start()) + 1)
    for key, where in seen.items():
        if len(where) > 1:
            warn.append(f"L{where[1]}: повтор предложения: {key[:50]}…")
    for m in WORD.finditer(prose):
        if CYR.search(m.group(0)) and LAT.search(m.group(0)):
            warn.append(f"смешанный алфавит: {m.group(0)}")
    for no, line in enumerate(prose.split("\n"), 1):
        for m in re.finditer(r"\b([А-Яа-яЁёA-Za-z]{3,})\s+\1\b", line):
            warn.append(f"L{no}: повтор слова: {m.group(0)}")
    for m in CJK.finditer(raw):
        warn.append(f"L{raw.count(chr(10), 0, m.start()) + 1}: иероглиф в тексте")
    for m in YOU_PLURAL.finditer(prose):
        warn.append(f"«вы»-форма: {m.group(0)}")

    return fail, warn


def main() -> int:
    if len(sys.argv) > 1:
        files = [Path(a).resolve() for a in sys.argv[1:]]
        bad = 0
        for path in files:
            fail, warn = check(path)
            bad += len(fail)
            for msg in fail:
                print(f"FAIL {path.relative_to(REPO).as_posix()}: {msg}")
            for msg in warn:
                print(f"WARN {path.relative_to(REPO).as_posix()}: {msg}")
        print(f"проверено {len(files)} файл(ов), ошибок {bad}, предупреждений "
              f"{sum(len(check(p)[1]) for p in files)}")
        return 1 if bad else 0

    files = sorted(REPO.glob("0*-*/*/*.md"))
    todo = done = 0
    for path in files:
        fail, _ = check(path)
        if fail:
            todo += 1
        else:
            done += 1
    print(f"уроков-файлов: {len(files)}, в новом формате: {done}, ждут переработки: {todo}")
    for line in unwritten():
        print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main())
