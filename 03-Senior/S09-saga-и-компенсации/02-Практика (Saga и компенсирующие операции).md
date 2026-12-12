---
уровень: "Senior"
урок: "S09"
тема: "Saga и компенсирующие операции"
тип: "Практика"
проект: маркетплейс
aliases:
  - "S09 Практика — Saga и компенсирующие операции"
tags:
  - "курс/senior"
  - "материал/практика"
  - "тема/паттерны"
  - "тема/распределённые-системы"
---

# S09. Saga и компенсирующие операции · Практика

[Senior](../README.md) · [Теория](01-Теория%20(Saga%20и%20компенсирующие%20операции).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Saga%20и%20компенсирующие%20операции).md)


## Что проверяем

Потеря ответа на Reserve оставит один резерв. Потеря ответа на Release потребует повторить
команду. При повторе свободный остаток должен остаться десять, а у координатора должна
закрыться ровно одна отмена.

## С чего начинаем

> **Основной путь курса — на Go:** полный автомат состояний саги, идемпотентный `Reserve`/`CompensateRelease` и защита оплаченного резерва при потерянном ответе шлюза реализованы в [Go-стенде](go) (`go test -race -v -count=1 ./...`). Скрипт [saga.py](saga.py) сохранён ниже только как дополнительный CLI-стенд на SQLite.

Используй правило повтора из S08, но выдели отдельные состояния у двух владельцев.
coordinator.db хранит команды и историю. quota.db принадлежит складу. В этой модели отказ
оплаты окончательный, а потери ответов воспроизводятся завершением дочернего процесса после
commit владельца.

```sh
# Из корня учебника
COURSE="$(pwd)"
RUN="$(mktemp -d)"
cd "$COURSE"/03-Senior/S09-*
```

Полный файл для запуска — [saga.py](saga.py).

### Последовательность действий

1. Оркестратор магазина создаёт O7, склад резервирует 4 из 10.
2. Имитатор оплаты возвращает окончательный отказ.
3. Сохрани команду компенсации и освободи резерв O7.
4. Доставь её дважды, перезапусти между доставками.
5. Ожидай 10 свободных, один отменённый заказ и полную историю переходов.

## Контрольный прогон

Отдельно воспроизведи неизвестный результат резервирования: ответ потерялся, но резерв в БД существует. Запусти координатор с прежним ID. Получи тот же резерв перед переходом к оплате.

## Таблица, которая переживёт перезапуск

| Запись O7 у координатора | Что подтверждено | Какое сообщение отправить при возобновлении |
|---|---|---|
| reserve_requested | Запрос принят, результат склада неизвестен | Повторить Reserve с тем же reservation_id |
| reserved | Склад подтвердил 4 единицы | Запросить оплату с тем же payment_id |
| release_requested | Получен окончательный отказ оплаты | Повторить Release по reservation_id |
| cancelled | Склад подтвердил освобождение | Вернуть прежний результат |

Храни переход координатора и исходящую команду в одной транзакции Outbox. На складе команда Release должна переводить reserved → released условной записью. В той же локальной транзакции увеличивай доступный остаток, только если переход действительно случился. Во втором прогоне задержи ответ после успешной оплаты. Координатор пока знает лишь timeout: сначала запроси состояние прежнего payment_id. Запись о фактическом списании меняет следующий шаг. Сравни журнал такого прогона с окончательным отказом оплаты.

## Первый запуск

До запуска запиши исход, который опроверг бы гипотезу. Сохрани вывод вместе с версиями
инструментов и условиями работы.

```sh
python3 saga.py shop "$RUN/ok"
```

```text
owner committed O7 reserve reserved reply lost
```

```text
owner committed O7 release cancelled reply lost
history [('O7', 'reserve_requested'), ('O7', 'reserved'), ('O7', 'release_requested'), ('O7', 'cancelled')]
holds [('O7', 4, 'released')] free 10
```

## Данные двух участников

SQLite открывает транзакции каждого владельца отдельно. Обрати внимание на проверки
состояния при Reserve и Release. Обновление свободного количества находится в том же
commit, что и переход записи резерва.

```python
def payment_outcome(root, order, decision=None):
    with sqlite3.connect(root / "payments.db") as payments:
        payments.execute("BEGIN IMMEDIATE")
        payments.execute("CREATE TABLE IF NOT EXISTS paid(id TEXT PRIMARY KEY)")
        payments.execute("CREATE TABLE IF NOT EXISTS declined(id TEXT PRIMARY KEY)")
        previous = payments.execute(
            "SELECT 'paid' FROM paid WHERE id=? UNION ALL "
            "SELECT 'declined' FROM declined WHERE id=?", (order, order)
        ).fetchone()
        if previous:
            return previous[0]
        if decision == "paid":
            payments.execute("INSERT INTO paid VALUES(?)", (order,))
        elif decision == "declined":
            payments.execute("INSERT INTO declined VALUES(?)", (order,))
        return decision


def execute(root, project, operation, order, amount, broken):
    with connect(root / "quota.db") as quota, connect(root / "coordinator.db") as app:
        if operation == "init":
            quota.executescript(
                """
                CREATE TABLE pool(free INTEGER NOT NULL CHECK(free >= 0));
                INSERT INTO pool VALUES(10);
                CREATE TABLE holds(id TEXT PRIMARY KEY, size INTEGER, state TEXT);
            """
            )
            app.executescript(
                """
                CREATE TABLE history(step INTEGER PRIMARY KEY, id TEXT, state TEXT, UNIQUE(id,state));
                CREATE TABLE commands(id TEXT PRIMARY KEY, action TEXT);
            """
            )
            return 0
        if operation == "paid-crash":
            if payment_outcome(root, order, "paid") != "paid":
                raise ValueError("платёж уже отклонён")
            print("payment committed, reply lost", order, flush=True)
            return 75
        if operation == "resolve-payment":
            if payment_outcome(root, order) != "paid":
                raise ValueError("оплата не подтверждена")
            app.execute("INSERT OR IGNORE INTO history(id,state) VALUES(?,'paid')", (order,))
            held = quota.execute("SELECT size,state FROM holds WHERE id=?", (order,)).fetchone()
            (free,) = quota.execute("SELECT free FROM pool").fetchone()
            print("payment confirmed", order, "hold", held, "free", free)
            if held != (amount, "reserved") or free != 10 - amount:
                raise ValueError("оплаченная заявка потеряла резерв")
            return 0
        if operation == "audit":
            print(
                "history", app.execute("SELECT id,state FROM history ORDER BY id,step").fetchall()
            )
            held = quota.execute("SELECT id,size,state FROM holds ORDER BY id").fetchall()
            (free,) = quota.execute("SELECT free FROM pool").fetchone()
            print("holds", held, "free", free)
            keys = ["O7"] if project == "shop" else ["P1", "P2"]
            expected = [(key, amount, "released" if key == order else "denied") for key in keys]
            if held != expected:
                raise ValueError(f"неверные резервы: {held}, ожидались {expected}")
            states = [v[2] for v in held]
            if (
                states.count("released") != 1
                or free != 10
                or sum(v[1] for v in held if v[2] == "reserved") + free != 10
            ):
                raise ValueError("quota reconciliation failed")
            if app.execute("SELECT count(*) FROM commands").fetchone() != (0,):
                raise ValueError("command still pending")
            for key, size, status in held:
                expected = ["reserve_requested"] + (
                    ["reserved", "release_requested", "cancelled"]
                    if status == "released"
                    else ["denied"]
                )
                actual = [
                    r[0]
                    for r in app.execute(
                        "SELECT state FROM history WHERE id=? ORDER BY step", (key,)
                    )
                ]
                if actual != expected:
                    raise ValueError(f"history {key}: {actual} != {expected}")
            return 0
        if operation == "request":
            app.execute("BEGIN IMMEDIATE")
            app.execute("INSERT INTO history(id,state) VALUES(?,'reserve_requested')", (order,))
            app.execute("INSERT INTO commands VALUES(?,'reserve')", (order,))
            app.commit()
            return 0
        if operation == "refuse":
            if payment_outcome(root, order, "declined") != "declined":
                raise ValueError("оплата уже подтверждена, освобождение запрещено")
            app.execute("BEGIN IMMEDIATE")
            latest = app.execute(
                "SELECT state FROM history WHERE id=? ORDER BY step DESC LIMIT 1", (order,)
            ).fetchone()
            if latest in (("release_requested",), ("cancelled",)):
                return 0
            if latest != ("reserved",):
                raise ValueError("компенсация возможна только для подтверждённого резерва")
            app.execute("INSERT INTO history(id,state) VALUES(?,'release_requested')", (order,))
            app.execute("INSERT INTO commands VALUES(?,'release')", (order,))
            app.commit()
            return 0
        command = app.execute("SELECT action FROM commands WHERE id=?", (order,)).fetchone()
        if command is None:
            return 0
        (action,) = command
        quota.execute("BEGIN IMMEDIATE")
        hold = quota.execute("SELECT size,state FROM holds WHERE id=?", (order,)).fetchone()
        if action == "reserve":
            if hold:
                if hold[0] != amount:
                    raise ValueError("changed reservation size")
                state = hold[1]
            else:
                updated = quota.execute(
                    "UPDATE pool SET free=free-? WHERE free>=?", (amount, amount)
                ).rowcount
                state = "reserved" if updated else "denied"
                quota.execute("INSERT INTO holds VALUES(?,?,?)", (order, amount, state))
        else:
            if hold is None or hold[1] not in ("reserved", "released"):
                raise ValueError("нет резерва для освобождения")
            changed = quota.execute(
                "UPDATE holds SET state='released' WHERE id=? AND state='reserved'", (order,)
            ).rowcount
            if changed or broken:
                quota.execute("UPDATE pool SET free=free+?", (hold[0],))
            state = "cancelled"
        quota.commit()
        if operation == "crash":
            print("owner committed", order, action, state, "reply lost", flush=True)
            return 75
        app.execute("BEGIN IMMEDIATE")
        acknowledged = app.execute(
            "DELETE FROM commands WHERE id=? AND action=?", (order, action)
        ).rowcount
        if acknowledged:
            app.execute("INSERT INTO history(id,state) VALUES(?,?)", (order, state))
        app.commit()
        return 0
```

## Перезапуск

Процесс, которому оборвали ответ, не переносит объекты памяти в следующую попытку.
Координатор читает незавершённую команду заново. Сверка проверяет пул владельца отдельно от
наличия незавершённой работы.

```python
def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("project", choices=["shop", "invest"])
    cli.add_argument("directory", type=Path)
    cli.add_argument("--broken", action="store_true")
    cli.add_argument("--paid", action="store_true", help="оплата прошла, ответ потерян")
    cli.add_argument(
        "--action",
        choices=[
            "init",
            "request",
            "refuse",
            "deliver",
            "crash",
            "audit",
            "paid-crash",
            "resolve-payment",
        ],
    )
    cli.add_argument("--order", default="O7")
    args = cli.parse_args()
    size = 4 if args.project == "shop" else 7
    if args.action:
        return execute(args.directory, args.project, args.action, args.order, size, args.broken)
    args.directory.mkdir()

    def command(action, order):
        return [sys.executable, *sys.argv, "--action", action, "--order", order]

    def call(action, order):
        code = subprocess.run(command(action, order)).returncode
        if code != (75 if action in ("crash", "paid-crash") else 0):
            raise SystemExit(code or 1)

    call("init", "")
    if args.project == "invest":
        for order in ["P1", "P2"]:
            call("request", order)
        procs = [subprocess.Popen(command("crash", o)) for o in ["P1", "P2"]]
        for p in procs:
            if p.wait() != 75:
                raise RuntimeError("reservation failed")
        for o in ["P1", "P2"]:
            call("deliver", o)
        with connect(args.directory / "quota.db") as db:
            (order,) = db.execute("SELECT id FROM holds WHERE state='reserved'").fetchone()
    else:
        order = "O7"
        call("request", order)
        call("crash", order)
        call("deliver", order)
    if args.paid:
        call("paid-crash", order)
        call("resolve-payment", order)
        return 0
    call("refuse", order)
    call("crash", order)
    call("deliver", order)
    call("audit", order)
    return 0
```

## Изменение одного условия

```sh
python3 saga.py shop "$RUN/bad" --broken
```

```text
holds [('O7', 4, 'released')] free 14
ValueError: quota reconciliation failed
```

У одной отменённой заявки должен быть один released. Общая ёмкость равна сумме свободной
части и активных резервов. Повтор команды сохраняет эту сумму и позволяет координатору
удалить подтверждённую команду.

### Проверь неизвестный исход оплаты

Измени только исход оплаты. Оставь окно сбоя после commit. Теперь платёжный реестр
успешно списывает сумму, прежде чем теряется ответ. Компенсация в этот момент
освободила бы обеспечение уже оплаченной заявки.

```sh
python3 saga.py shop "$RUN/paid" --paid
```

```text
payment committed, reply lost O7
payment confirmed O7 hold (4, 'reserved') free 6
```

После перезапуска координатор читает платежи по прежнему идентификатору.
Запись paid меняет следующий шаг. Сравни этот журнал с окончательным отказом,
для которого действительно нужна команда release. Проверь запоздалый отказ после подтверждённой оплаты:

```sh
python3 saga.py shop "$RUN/paid" --action refuse --order O7
sqlite3 "$RUN/paid/coordinator.db" "SELECT state FROM history WHERE id='O7' ORDER BY step DESC LIMIT 1; SELECT count(*) FROM commands;"
```

Первая команда завершится ошибкой. Вторая покажет `paid` и ноль ожидающих команд. Подтверждение доставки также привязано к паре (ID, действие). Если ответ на старый Reserve пришёл, когда координатор уже ждёт Release, он оставит новую команду в очереди.

Повтори исправленную версию на тех же данных, в отдельной новой директории:

```sh
python3 saga.py shop "$RUN/repaired"
```

Сравни конечные ключи и суммы с первой исправной серией. Время и порядок
независимых запросов могут отличаться.

## Go-стенд саги и идемпотентной компенсации

Полный автомат состояний саги (`reserve_requested → reserved → release_requested → cancelled`), повтор резервирования при потере ответа, двойная доставка `CompensateRelease` и защита оплаченного резерва при потерянном ответе шлюза (`ErrAlreadyPaid`) собраны на Go в [Go-стенд](go) ([saga.go](go/saga.go), [saga_test.go](go/saga_test.go)):

```sh
cd go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestSagaDeclineCompensationIdempotencyAndLostPayReply
    saga_test.go:56: verified: cancelled_free=10 paid_free=6 paid_hold=reserved
--- PASS: TestSagaDeclineCompensationIdempotencyAndLostPayReply (0.00s)
PASS
ok  	example.com/sagacheck	1.254s
```

## Что получилось

| Гипотеза | Что наблюдали | Что проверить в другом прогоне |
|---|---|---|
| Потеря ответа на Reserve оставит один резерв | У одной отменённой заявки должен быть один released | Утрата ответа на освобождение выявляет эту ошибку даже при завершённых командах. |

В S10 понадобится тот же составной контроль. Подтверждённый транспортом переход и
фактическое состояние конкретного ключа могут расходиться.

## Навигация

[← S08 · Целостность между сервисами](../S08-целостность-между-сервисами/01-Теория%20(Целостность%20между%20сервисами).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Saga%20и%20компенсирующие%20операции).md)

Смежные уроки — [S08 · Целостность между сервисами](../S08-целостность-между-сервисами/01-Теория%20(Целостность%20между%20сервисами).md) · [A02 · Границы компонентов](../../06-Архитектор/A02-границы-компонентов/01-Теория%20(Границы%20компонентов).md).
