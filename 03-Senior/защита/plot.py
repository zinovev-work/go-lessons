"""Построить график по двум окнам одной защиты. Понадобится matplotlib."""

import argparse
import csv
import json
from pathlib import Path

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt


def market(path):
    samples = []
    with path.open() as stream:
        for line in stream:
            item = json.loads(line)
            if item["type"] == "Point" and item["metric"] == "http_req_duration":
                pt = item["data"]
                if pt["tags"]["method"] == "POST" and pt["tags"]["status"] == "201":
                    samples.append((len(samples) + 1, pt["value"]))
    return samples


def portfolio(path):
    with path.open() as stream:
        return [
            (float(r["offset_ms"]), float(r["apply_ms"]))
            for r in csv.DictReader(stream)
            if not r["error"]
        ]


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["marketplace", "investor"])
    cli.add_argument("before", type=Path)
    cli.add_argument("after", type=Path)
    cli.add_argument("image", type=Path)
    args = cli.parse_args()
    shop = args.project == "marketplace"
    fig, ax = plt.subplots(figsize=(8, 4))
    for path, label in ((args.before, "До изменения"), (args.after, "После изменения")):
        values = market(path) if shop else portfolio(path)
        x, y = zip(*values)
        ax.scatter(x, y, s=8, label=f"{label} (n={len(values)})", alpha=0.8)
    ax.set_xlabel("Номер подтверждённого заказа" if shop else "Плановое время от старта, мс")
    ax.set_ylabel("Время ответа, мс" if shop else "До применения операции, мс")
    ax.set_title("Оформление заказа" if shop else "Отставание расчёта по счетам")
    ax.set_ylim(bottom=0)
    ax.grid(axis="y", alpha=0.25)
    ax.legend()
    fig.tight_layout()
    fig.savefig(args.image, dpi=160)
