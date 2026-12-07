import json
from pathlib import Path
import subprocess
import sys

from PIL import Image
from reportlab.pdfgen.canvas import Canvas


def capture(*args):
    return subprocess.check_output(args, text=True)


def paper(path, pages):
    document = Canvas(str(path), pagesize=(560, 260), invariant=1)
    for index, rows in enumerate(pages, start=1):
        document.setFont("Helvetica-Bold", 19)
        document.drawString(40, 215, f"Training statement  -  Page {index}")
        document.setFont("Courier", 16)
        document.drawString(40, 168, "ROW   CODE    AMOUNT   CCY")
        for offset, row in enumerate(rows):
            document.drawString(40, 140 - offset * 29, row)
        document.showPage()
    document.save()


def separate_pages(path, ocr=False):
    pages = []
    for page in (1, 2):
        if ocr:
            png = path.parent / f"scan-page-{page}"
            subprocess.run(
                ["pdftoppm", "-r", "180", "-png", "-f", str(page), "-l",
                 str(page), "-singlefile", str(path), str(png)], check=True
            )
            raw = capture("tesseract", str(png.with_suffix(".png")), "stdout",
                          "--psm", "6", "-l", "eng")
        else:
            raw = capture("pdftotext", "-layout", "-f", str(page), "-l", str(page),
                          str(path), "-")
        rows = [line.split() for line in raw.splitlines() if line.strip().startswith("R0")]
        pages.extend({"page": page, "fields": row} for row in rows)
    return pages


def main():
    project = sys.argv[1]
    if project == "marketplace":
        first, last = "12500", "7300"
    elif project == "investor":
        first, last = "45000", "12500"
    else:
        raise SystemExit("expected marketplace or investor")
    directory = Path("/out")
    directory.mkdir(parents=True, exist_ok=True)
    cases = [
        [f"R01   ALFA    {first}    RUB", "R02   BETA    MISSING  RUB"],
        [f"R03   GAMMA   {last}    RUB", "R04   DELTA   1100     USD",
         "R04   DELTA   1400     USD"],
    ]
    source, scan = directory / "source.pdf", directory / "scan.pdf"
    paper(source, cases)
    subprocess.run(
        ["pdftoppm", "-r", "180", "-png", str(source), str(directory / "paper")],
        check=True,
    )
    with Image.open(directory / "paper-1.png") as first_image:
        with Image.open(directory / "paper-2.png") as second_image:
            first_image.save(scan, "PDF", resolution=180, save_all=True,
                             append_images=[second_image])
    text = separate_pages(source)
    scan_text = separate_pages(scan)
    ocr = separate_pages(scan, ocr=True)
    vision = [
        {"page": 1, "fields": ["R01", "ALFA", first, "RUB"]},
        {"page": 1, "fields": ["R02", "BETA", "MISSING", "RUB"]},
        {"page": 2, "fields": ["R03", "GAMMA", "100", "USD"]},
    ]
    truth = [
        {"page": i, "fields": line.split()}
        for i, group in enumerate(cases, 1) for line in group
    ]
    for name, data in (("text", text), ("scan-text", scan_text), ("ocr", ocr),
                       ("vision-fixture", vision), ("truth", truth)):
        (directory / f"{name}.json").write_text(
            json.dumps(data, indent=2) + "\n", encoding="utf-8"
        )


if __name__ == "__main__":
    main()
