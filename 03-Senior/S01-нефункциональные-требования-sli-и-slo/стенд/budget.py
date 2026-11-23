"""Проверь обещание: не менее 95% подходящих ответов успешны и занимают до 500 мс."""

import argparse
import csv


def valid_response(row):
    if row["route"] == "order":
        order_id = str(row["order_id"])
        return str(row["status"]) == "201" and order_id.isdecimal() and int(order_id) > 0
    # Прежний генератор сохранял успешное чтение только после проверки SKU.
    return (
        row["route"] == "catalog"
        and str(row["status"]) == "200"
        and row.get("sku", "S1") == "S1"
    )


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("csv")
    cli.add_argument("route", choices=["catalog", "order", "all"])
    args = cli.parse_args()
    with open(args.csv, newline="") as stream:
        rows = [r for r in csv.DictReader(stream) if args.route in (r["route"], "all")]
    if not rows:
        raise SystemExit("нет наблюдений")
    good = sum(valid_response(r) and float(r["ms"]) <= 500 for r in rows)
    print(f"{args.route} {good}/{len(rows)} target=95%")
    raise SystemExit(0 if good * 100 >= len(rows) * 95 else 1)


if __name__ == "__main__":
    main()
