---
уровень: "Senior"
урок: "S07"
тема: "PostgreSQL и конкуренция"
тип: "Практика"
проект: маркетплейс
aliases:
  - "S07 Практика — PostgreSQL и конкуренция"
tags:
  - "курс/senior"
  - "материал/практика"
  - "тема/хранение"
---

# S07. PostgreSQL и конкуренция · Практика

[Senior](../README.md) · [Теория](01-Теория%20(PostgreSQL%20и%20конкуренция).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(PostgreSQL%20и%20конкуренция).md)


## Что проверяем

Если условие остатка проверяется внутри изменяющего оператора, две заявки на одну штуку
дадут одну квитанцию. После отката владельца право должна получить вторая сессия.

## С чего начинаем

> **Основной путь курса — на Go + PostgreSQL (`psql`/Compose):** гонка блокировок и условного `UPDATE` проверяется на Go в [Go-стенде](go) (`go test -race -v -count=1 ./...`) и в двух сессиях `psql` ниже. Вспомогательный скрипт [stock.py](stock.py) оставлен ниже только как альтернативный генератор нагрузки.

После S06 у тебя есть опыт с чтением больших таблиц. Вернись к короткой транзакции заказа
M10. Для управляемой гонки скрипт создаёт таблицы stock и approvals в отдельном PostgreSQL
17. У двух сессий один ресурс и разные ключи. Третья сессия только наблюдает блокировки.

```sh
# Из корня учебника
COURSE="$(pwd)"
RUN="$(mktemp -d)"
python3 -m venv "$RUN/venv"
. "$RUN/venv/bin/activate"
python -m pip install 'psycopg[binary]==3.2.9'
cd "$COURSE"/03-Senior/S07-*
```

Полный файл для запуска — [stock.py](stock.py).

### Последовательность действий

1. В двух psql-сессиях начни BEGIN и выполни UPDATE stock SET qty=qty-1 WHERE sku='A' AND qty>0 RETURNING qty.
2. Удержи первую транзакцию открытой.
3. Во второй наблюдай ожидание, затем зафиксируй первую.
4. Ожидай одну возвращённую строку на две попытки.
5. Повтори со SELECT FOR UPDATE.

## Контрольный прогон

Запиши точный порядок BEGIN, первого UPDATE, второго UPDATE, COMMIT первой, результата второй. Поменяй первый COMMIT на ROLLBACK и объясни, почему второй заказ теперь может успешно получить товар.

## Разведи две покупки по сессиям psql

В двух терминалах открой psql к лабораторной БД магазина, создай отдельный тестовый артикул с одной единицей. В сеансе A выполни BEGIN, затем `UPDATE products SET stock=stock-1 WHERE sku='last-one' AND stock>=1 RETURNING stock;`. Пока воздержись от COMMIT. В сеансе B начни транзакцию и выполни тот же UPDATE. При обычном уровне READ COMMITTED второй запрос ждёт блокировку строки. Зафиксируй A и прочти вывод B. Он должен изменить ноль строк: оставшейся единицы уже нет. Заверши B и прочитай остаток в третьем запросе. Повтори опыт с ROLLBACK вместо COMMIT в первом сеансе — изменится именно результат второго обновления. Эта пара упорядоченных расписаний объясняет защиту лучше случайного однократного параллельного запуска.

## Первый запуск

До запуска запиши исход, который опроверг бы гипотезу. Сохрани вывод вместе с версиями
инструментов и условиями работы.

```sh
python stock.py shop
```

```text
conditional commit blocked_by_first=True qty 0 receipts ['r1'] wait_window_ms=1.1
```

```text
conditional rollback blocked_by_first=True qty 0 receipts ['r2'] wait_window_ms=1.6
locked-read commit blocked_by_first=True qty 0 receipts ['r1'] wait_window_ms=1.4
```

## Два претендента

Сначала обе сессии получают одинаковый снимок количества. Ветка stale закрепляет число из
этого снимка. Запиши предсказание для случая, когда конкурент уже успел потратить единицу.

```python
def attempt(conn, key, request, mode, observed):
    if mode == "locked-read":
        (n,) = conn.execute("SELECT qty FROM stock WHERE sku=%s FOR UPDATE", (key,)).fetchone()
        if n < 1:
            return []
    if mode == "stale":
        result = conn.execute(
            "UPDATE stock SET qty=%s WHERE sku=%s RETURNING qty", (observed - 1, key)
        )
    else:
        result = conn.execute(
            "UPDATE stock SET qty=qty-1 WHERE sku=%s AND qty>0 RETURNING qty", (key,)
        )
    rows = result.fetchall()
    if rows:
        conn.execute("INSERT INTO approvals VALUES(%s)", (request,))
    return rows
```

## Подтверждение ожидания

Начав запись в первой сессии, запускаем вторую через отдельное соединение. Пока первая
транзакция открыта, третья запрашивает pg_blocking_pids. Это делает порядок воспроизводимым
и позволяет отделить ожидание доступа в пуле от блокировки самой базы.

```python
def race(dsn, key, mode, rollback):
    with psycopg.connect(dsn, autocommit=True) as admin:
        admin.execute("TRUNCATE stock,approvals")
        admin.execute("INSERT INTO stock VALUES(%s,1)", (key,))
        with psycopg.connect(dsn) as a, psycopg.connect(dsn) as b, ThreadPoolExecutor(1) as pool:
            (before_a,) = a.execute("SELECT qty FROM stock WHERE sku=%s", (key,)).fetchone()
            (before_b,) = b.execute("SELECT qty FROM stock WHERE sku=%s", (key,)).fetchone()
            attempt(a, key, "r1", mode, before_a)
            started = time.monotonic()
            future = pool.submit(attempt, b, key, "r2", mode, before_b)
            deadline = started + 10
            while time.monotonic() < deadline:
                (pids,) = admin.execute(
                    "SELECT pg_blocking_pids(%s)", (b.info.backend_pid,)
                ).fetchone()
                if a.info.backend_pid in pids:
                    break
                time.sleep(0.01)
            else:
                a.rollback()
                raise TimeoutError("вторая сессия не ждала первую")
            if rollback:
                a.rollback()
            else:
                a.commit()
            future.result(timeout=10)
            b.commit()
            elapsed = time.monotonic() - started
        (qty,) = admin.execute("SELECT qty FROM stock").fetchone()
        receipts = [r[0] for r in admin.execute("SELECT id FROM approvals ORDER BY id")]
        print(
            mode,
            "rollback" if rollback else "commit",
            "blocked_by_first=True",
            "qty",
            qty,
            "receipts",
            receipts,
            f"wait_window_ms={elapsed*1000:.1f}",
        )
        if qty + len(receipts) != 1:
            raise ValueError("продано больше начального остатка")
        winner = "r2" if rollback else "r1"
        if qty != 0 or receipts != [winner]:
            raise ValueError(f"ожидалась одна подтверждённая заявка {winner} и остаток 0")
```

## Критерий завершения

Транзакции сначала конкурируют с фиксацией победителя, затем опыт повторяется с его
откатом. Интервал wait_window включает постановку запроса, проверку и завершение ожидания.
Миллисекунды зависят от планирования процессов и среды Docker.

```python
def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("--broken", action="store_true")
    args = cli.parse_args()
    key = "A" if args.project == "shop" else "P1/MOEX"
    with database() as (_, dsn):
        with psycopg.connect(dsn) as conn:
            conn.execute("CREATE TABLE stock(sku text PRIMARY KEY,qty integer CHECK(qty>=0))")
            conn.execute("CREATE TABLE approvals(id text PRIMARY KEY)")
        if args.broken:
            race(dsn, key, "stale", False)
        for mode in ["conditional", "locked-read"]:
            for rollback in [False, True]:
                race(dsn, key, mode, rollback)
```

## Изменение одного условия

```sh
python stock.py shop --broken
```

```text
stale commit blocked_by_first=True qty 0 receipts ['r1', 'r2'] wait_window_ms=1.5
ValueError: продано больше начального остатка
```

Остаток плюс число проданных единиц должен совпасть с начальной единицей. Два нулевых
остатка в двух прогонах означают разные исходы, если в одном из них появились две
квитанции.

## Go-стенд конкуренции за остаток и docker compose

Тот же опыт конкурентных гонок (`ModeStale` с двойным подтверждением против `ModeConditional`, `ModeLockedRead` и отката первой транзакции) реализован на Go в [Go-стенд](go) ([stock.go](go/stock.go), [stock_test.go](go/stock_test.go), [compose.yaml](go/compose.yaml)):

```sh
cd go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestConcurrentStockModes
    stock_test.go:65: verified: stale_oversell=2 conditional=1_winner rollback_handoff=[r2]
--- PASS: TestConcurrentStockModes (0.00s)
PASS
ok  	example.com/pgrace	1.383s
```

## Что получилось

| Гипотеза | Что наблюдали | Что проверить в другом прогоне |
|---|---|---|
| Если условие остатка проверяется внутри изменяющего оператора, две заявки на одну штуку дадут одну квитанцию | Остаток плюс число проданных единиц должен совпасть с начальной единицей | Для ожидания сравни PID блокирующей транзакции с идентификатором ожидаемого владельца. |

В S08 появится другая граница. Если подтверждение находится у другого владельца, блокировка
одной строки уже не охватывает всю работу.

## Навигация

[← S06 · Транзакционная и аналитическая нагрузка, PostgreSQL и ClickHouse](../S06-транзакционная-и-аналитическая-нагрузка-postgresql-и-clickhouse/01-Теория%20(Транзакционная%20и%20аналитическая%20нагрузка,%20PostgreSQL%20и%20ClickHouse).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(PostgreSQL%20и%20конкуренция).md)

Смежные уроки — [S18 · Резервные копии и восстановление](../S18-резервные-копии-и-восстановление/01-Теория%20(Резервные%20копии%20и%20восстановление).md).
