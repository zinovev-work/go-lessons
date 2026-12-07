"""Восстановить в новой папке файлы двух контрольных запусков Middle."""

import argparse
from pathlib import Path
import re
import shutil
import subprocess

BOOK = Path(__file__).resolve().parents[2]


def chapter(code):
    level = "01-Junior" if code.startswith("J") else "02-Middle"
    (directory,) = (BOOK / level).glob(code + "-*")
    return directory


def snippet(code, part, language, needle, last=False):
    (lesson,) = chapter(code).glob(f"0{part}-*.md")
    blocks = re.findall(r"^```" + language + r"\n(.*?)^```$", lesson.read_text(), re.M | re.S)
    matches = [block for block in blocks if needle in block]
    if last and matches:
        return matches[-1]
    if len(matches) != 1:
        raise ValueError(f"{lesson.name}, {needle!r}: найдено {len(matches)} блоков")
    return matches[0]


def put(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(value)


def overlay(source, destination):
    shutil.copytree(source, destination, dirs_exist_ok=True)


def replace(path, old, new):
    body = path.read_text()
    if old not in body:
        raise ValueError(f"{path}: строка для замены отсутствует")
    path.write_text(body.replace(old, new))


def shop_files(root):
    server = root / "labs/j29"
    overlay(chapter("J29") / "marketplace", server)
    shutil.copy(server / "go.mod", root)
    shutil.copy(chapter("J30") / "пример/catalog.go", server)
    put(server / "tabular/read.go", snippet("J17", 2, "go", "package tabular", last=True))
    for code in ("M08", "M09", "M10"):
        overlay(chapter(code) / "пример/магазин", server)
    replace(
        server / "main.go",
        "// J30: register the HTML catalog here.",
        'registerCatalog(mux, db)\n mux.HandleFunc("POST /orders", orders(db))\n'
        ' mux.Handle("/docs/", http.StripPrefix("/docs", docsProxy()))',
    )
    replace(server / "main.go", "http.NotFound(w, r)", 'problem(w, 404, "product_not_found")')
    replace(
        server / "main.go",
        'http.Error(w, "каталог временно недоступен", http.StatusServiceUnavailable)',
        'problem(w, 503, "storage")',
    )
    replace(server / "Dockerfile", "RUN go mod", "COPY tabular ./tabular\nRUN go mod")
    adapters = root / "labs/m03"

    def block(lang, needle):
        return snippet("M03", 2, lang, needle)

    model = block("go", "type format struct").replace(
        "package main", "package main\n" + block("go", '"slices"')
    )
    put(adapters / "model.go", model + block("go", "func (f format) columns"))
    put(
        adapters / "reader.go",
        block("go", 'package main\n\nimport (\n\t"encoding/csv"\n\t"fmt"\n\t"io"'),
    )
    put(adapters / "main.go", block("go", "func run(version, path string)"))
    put(
        adapters / "contract_test.go",
        block("go", "func TestColumns") + block("go", "func TestLastRuble"),
    )
    put(adapters / "a.csv", block("csv", "sku,price_kopecks\nA,12500"))
    put(adapters / "b.csv", "код;цена_руб\nA;125\n")
    return server


def investor_files(root):
    labs = root / "labs"
    for code in ("M08", "M09", "M10"):
        dest = labs / ("m08" if code == "M09" else code.lower())
        overlay(chapter(code) / "пример/инвестор", dest)
    replace(
        labs / "m08/main.go",
        'mux.Handle("/docs/",',
        'mux.HandleFunc("POST /portfolios/{id}/imports", imports(d, budget(), memoryReceipts()))\n mux.Handle("/docs/",',
    )
    replace(labs / "m08/Dockerfile", "main.go docs.go", "main.go docs.go imports.go")
    mod = (chapter("J29") / "marketplace/go.mod").read_text()
    put(root / "go.mod", mod.replace("example.com/marketplace", "example.com/investor"))
    overlay(chapter("M03") / "данные", labs / "m03")
    put(
        labs / "m03/main.go",
        snippet("M03", 3, "go", "package main") + snippet("M03", 3, "go", "func validate"),
    )
    put(labs / "m07/supplement.csv", snippet("M07", 3, "csv", "account,id,date,kind"))
    put(labs / "m07/accept.sql", snippet("M07", 3, "sql", "BEGIN;\nINSERT INTO observations"))
    sql = [
        snippet("M07", 3, "sql", key)
        for key in (
            "CREATE TABLE observations",
            ".import --csv labs/m03/normalized.csv stage",
            "CREATE TABLE statement",
            "Справка F-9: комиссия продажи 13 коп.",
        )
    ]
    put(labs / "m07/month.sql", "\n".join(sql))
    overlay(chapter("M12") / "пример/инвестор", labs / "m12")
    shutil.copy(labs / "m03/market.json", labs / "m12")
    return labs / "m10"


def finalize(project, server):
    overlay(chapter("M29") / "проверка", project / "labs/m29")
    shutil.move(project / "labs/m29/close.go", server / "close.go")
    # В своей копии можно выбрать свободные порты при параллельной проверке.
    services = (
        [(server, "8080", '":8080"')]
        if project.name == "marketplace"
        else [(server, "8082", '"127.0.0.1:8082"'), (project / "labs/m08", "8081", '":8081"')]
    )
    check = project / "labs/m29/check.py"
    for directory, port, listen in services:
        name = "M29_PORT_" + port
        main = directory / "main.go"
        const = "PORT_" + port
        replace(main, "http.ListenAndServe(" + listen, "http.ListenAndServe(listenAddress()")
        put(
            directory / "address.go",
            'package main\nimport "os"\nfunc listenAddress() string {\n'
            + f'if port := os.Getenv("{name}"); port != "" {{ return "127.0.0.1:" + port }}\n'
            + "return "
            + listen
            + "\n}\n",
        )
        source = check.read_text().replace(
            "def run(*args, **kwargs):",
            f'{const} = int(os.environ.get("{name}", "{port}"))\n\n\ndef run(*args, **kwargs):',
        )
        source = source.replace("(" + port + ",", "(" + const + ",").replace(
            ", " + port + ",", ", " + const + ","
        )
        if port == "8080":
            source = source.replace(
                '"http://127.0.0.1:8080/imports"', 'f"http://127.0.0.1:{PORT_8080}/imports"'
            )
        if port == "8081":
            replace(directory / "Dockerfile", "imports.go", "imports.go address.go")
        check.write_text(source)

    for path in server.glob("*.go"):
        body = path.read_text().replace("defer tx.Rollback()", "defer rollback(tx)")
        for variable, label in (
            ("db", "БД"),
            ("file", "файла"),
            ("rows", "выборки"),
            ("res.Body", "тела"),
        ):
            call = variable + ".Close()"
            if path.name.endswith("_test.go"):
                body = body.replace(
                    "defer " + call,
                    "defer func() { if err := " + call + "; err != nil { t.Error(err) } }()",
                )
                body = body.replace(
                    "\n\t\t" + call, "\n\t\tif err := " + call + "; err != nil { t.Fatal(err) }"
                )
            else:
                body = body.replace(
                    "defer " + call, f'defer closeResource("{label}", {variable}.Close)'
                )
        path.write_text(body)
    subprocess.run(["gofmt", "-w", *project.rglob("*.go")], check=True)
    for mod in project.rglob("go.mod"):
        subprocess.run(["go", "mod", "tidy"], check=True, cwd=mod.parent)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=Path)
    root = parser.parse_args().destination.resolve()
    root.mkdir(parents=True, exist_ok=False)
    shop, investor = root / "marketplace", root / "investor"
    finalize(shop, shop_files(shop))
    finalize(investor, investor_files(investor))
    for target, files in [
        (
            "labs/m03/normalized.csv",
            [("A", "labs/m03/broker-a.csv"), ("B", "labs/m03/broker-b.csv")],
        ),
        ("labs/m07/extra.csv", [("A", "labs/m07/supplement.csv")]),
    ]:
        with (investor / target).open("wb") as output:
            for version, path in files:
                subprocess.run(
                    ["go", "run", "./labs/m03", version, "demo", path],
                    cwd=investor,
                    check=True,
                    stdout=output,
                )
    print(shop, investor, sep="\n")


if __name__ == "__main__":
    main()
