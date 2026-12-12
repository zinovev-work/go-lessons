---
уровень: "Senior"
урок: "S10"
тема: "Kafka при восстановлении"
тип: "Практика"
проект: маркетплейс
aliases:
  - "S10 Практика — Kafka при восстановлении"
tags:
  - "курс/senior"
  - "материал/практика"
  - "тема/распределённые-системы"
---

# S10. Kafka при восстановлении · Практика

[Senior](../README.md) · [Теория](01-Теория%20(Kafka%20при%20восстановлении).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Kafka%20при%20восстановлении).md)


## Что проверяем

Если испорчена версия O1:2, обработчик успеет подтвердить все позиции и применить O2:1.
Состояние O1 останется неполным, пока не исправлены версия 2 и отложенная версия 3.

## С чего начинаем

> **Основной путь курса — на Go:** маршрутизация дефектных сообщений в карантин (DLQ), буферизация отложенных версий и доигрывание после починки реализованы в [Go-стенде](go) (`go test -race -v -count=1 ./...`). Скрипт [recover.py](recover.py) оставлен только как дополнительный запуск против контейнера брокера.

Сохрани парные измерения S09. В M26 Kafka хранила смещение, а SQLite — эффект. Здесь тот
же принцип применяется к четырём записям одного раздела с двумя независимыми ключами.
Скрипт готовит новый брокер 4.0.2, уникальные топик и группу, отдельный файл проекции и
завершает свой контейнер.

```sh
# Из корня учебника
COURSE="$(pwd)"
RUN="$(mktemp -d)"
python3 -m venv "$RUN/venv"
. "$RUN/venv/bin/activate"
python -m pip install kafka-python==3.0.13
cd "$COURSE"/03-Senior/S10-*
```

Полный файл для запуска — [recover.py](recover.py).

### Последовательность действий

1. Подай O1:v1 создан, v2 оплачен с битым полем, v3 отправлен.
2. Останови бесконечные повторы ограничением попыток.
3. Сохрани v2 в карантин, v3 отложи для O1; проверь, что другие заказы обслуживаются.
4. Исправь запись, переиграй и восстанови последовательность.

## Контрольный прогон

После восстановления сверь эффекты по паре (заказ, версия). Для записи с offset 0 должны быть два чтения и один эффект. До исправления версии 2 запиши отдельно позицию группы и последнюю применённую версию каждого заказа.

## Первый запуск

До запуска запиши исход, который опроверг бы гипотезу. Сохрани вывод вместе с версиями
инструментов и условиями работы.

```sh
python recover.py shop "$RUN/ok"
```

```text
offset 0 O1 1 applied
offset 0 O1 1 duplicate
```

```text
offset 1 O1 2 quarantine
offset 2 O1 3 deferred
offset 3 O2 1 applied
transport_lag 0
```

## Решение для одного ключа

Когда прежняя версия известна, сравнивается сохранённый эффект. Разрыв последовательности
означает запись в устойчивый буфер. Пока версия отложена, повтор с той же дельтой безопасен. Другая дельта для того же ключа и версии останавливает обработку до подтверждения позиции. Отсутствие такой записи при подтверждении смещения
навсегда потеряло бы будущий переход.

```python
def apply(db, key, version, value):
    existing = db.execute(
        "SELECT amount FROM effects WHERE owner=? AND version=?", (key, version)
    ).fetchone()
    if existing is not None:
        if existing != (value,):
            raise ValueError("conflicting version")
        return "duplicate"
    pending = db.execute(
        "SELECT amount FROM pending WHERE owner=? AND version=?", (key, version)
    ).fetchone()
    if pending is not None and pending != (value,):
        raise ValueError("conflicting pending version")
    (last,) = db.execute(
        "SELECT coalesce(max(version),0) FROM effects WHERE owner=?", (key,)
    ).fetchone()
    if version != last + 1:
        db.execute(
            "INSERT INTO pending VALUES(?,?,?) ON CONFLICT DO NOTHING", (key, version, value)
        )
        return "deferred"
    db.execute("INSERT INTO effects VALUES(?,?,?)", (key, version, value))
    if pending is not None:
        db.execute("DELETE FROM pending WHERE owner=? AND version=?", (key, version))
    return "applied"
```

## От эффекта к позиции

Потребитель явно назначает один раздел и принимает ровно одну запись за poll. Перезапуск
использует ту же группу. Здесь воспроизводится окно до commit позиции, а смену владельца
при групповом rebalance следует проверять отдельно. Вход стенда — корректный JSON-массив
из трёх полей. Ключ и версия заданы генератором. Дельта по контракту должна быть целым
числом, которое помещается в SQLite INTEGER. Значения `true`, `3.9`, `null` и строка
`"3"` нарушают этот контракт и попадают в карантин. Преобразование `int(value)`
ошибочно провело бы первые два значения как 1 и 3.

```python
def worker(project, root, broker, topic, crash):
    group = topic + ".projection"
    tp = TopicPartition(topic, 0)
    client = KafkaConsumer(
        bootstrap_servers=broker,
        group_id=group,
        enable_auto_commit=False,
        auto_offset_reset="earliest",
        max_poll_records=1,
    )
    try:
        client.assign([tp])
        stop = client.end_offsets([tp])[tp]
        with sqlite3.connect(root / "projection.db") as db:
            db.executescript(
                """
                CREATE TABLE IF NOT EXISTS effects(owner TEXT,version INTEGER,amount INTEGER, PRIMARY KEY(owner,version));
                CREATE TABLE IF NOT EXISTS quarantine(owner TEXT,version INTEGER,raw TEXT, PRIMARY KEY(owner,version));
                CREATE TABLE IF NOT EXISTS pending(owner TEXT,version INTEGER,amount INTEGER, PRIMARY KEY(owner,version));
            """
            )
            while client.position(tp) < stop:
                batch = client.poll(timeout_ms=15000, max_records=1)
                if not batch:
                    raise TimeoutError("empty poll before end")
                record = batch[tp][0]
                trace = dict(record.headers or []).get("traceparent")
                if trace:
                    trace = trace.decode("ascii", errors="replace")
                    print(
                        "traceparent",
                        trace,
                        "offset",
                        record.offset,
                        "received",
                        time.time_ns(),
                        flush=True,
                    )
                key, version, value = json.loads(record.value)
                if key != record.key.decode():
                    raise ValueError("wrong partition key")
                with db:
                    if type(value) is int and -(2**63) <= value < 2**63:
                        state = apply(db, key, version, value)
                    else:
                        # По контракту дельта — целое число в диапазоне INTEGER SQLite.
                        raw = record.value.decode()
                        inserted = db.execute(
                            "INSERT INTO quarantine VALUES(?,?,?) ON CONFLICT DO NOTHING",
                            (key, version, raw),
                        ).rowcount
                        if not inserted and db.execute(
                            "SELECT raw FROM quarantine WHERE owner=? AND version=?", (key, version)
                        ).fetchone() != (raw,):
                            raise ValueError("conflicting quarantined version")
                        state = "quarantine"
                if trace:
                    print(
                        "traceparent",
                        trace,
                        "offset",
                        record.offset,
                        "effect_committed",
                        state,
                        time.time_ns(),
                        flush=True,
                    )
                print("offset", record.offset, key, version, state, flush=True)
                if state == "quarantine":
                    (root / "quarantine.ns").write_text(str(time.monotonic_ns()))
                if crash:
                    return 75
                client.commit()
            print("transport_lag", stop - client.committed(tp), flush=True)
            (root / "caught-up.ns").write_text(str(time.monotonic_ns()))
    finally:
        client.close(autocommit=False)
    return 0
```

## Исправление версии

Карантин содержит исходные байты. В условии исправленная дельта для v2 равна 3. После её
записи последовательно применяются ожидающие версии. Временная ошибка сети могла бы
потребовать ограниченных повторов. Для детерминированной ошибки разбора здесь достаточно
одной попытки.

```python
def run(project, root, broken):
    root.mkdir()
    with broker_for(project) as (broker, topic):
        producer = KafkaProducer(bootstrap_servers=broker, acks="all")
        try:
            for key, version, value in source(project):
                producer.send(
                    topic, key=key.encode(), value=json.dumps((key, version, value)).encode()
                ).get(timeout=15)
        finally:
            producer.close()
        for crash in [True, False]:
            cmd = [sys.executable, __file__, project, str(root), "--worker", broker, topic]
            if crash:
                cmd.append("--crash")
            code = subprocess.run(cmd).returncode
            if code != (75 if crash else 0):
                raise RuntimeError(f"consumer exit={code}")
        a, b = (row[0] for row in (source(project)[0], source(project)[-1]))
        with sqlite3.connect(root / "projection.db") as db:
            print("before replay", db.execute("SELECT * FROM effects ORDER BY 1,2").fetchall())
            with db:
                q = db.execute("SELECT owner,version,raw FROM quarantine").fetchall()
                if len(q) != 1 or json.loads(q[0][2]) != [a, 2, "?"]:
                    raise ValueError("wrong quarantine")
                apply(db, a, 2, 3)
                db.execute("DELETE FROM quarantine WHERE owner=? AND version=2", (a,))
                for row in db.execute("SELECT * FROM pending ORDER BY owner,version").fetchall():
                    if broken:
                        db.execute("DELETE FROM pending WHERE owner=? AND version=?", row[:2])
                    elif apply(db, *row) != "applied":
                        raise ValueError("gap remains")
            got = db.execute("SELECT * FROM effects ORDER BY owner,version").fetchall()
            totals = dict(db.execute("SELECT owner,sum(amount) FROM effects GROUP BY owner"))
            print("effects", got, "balances", totals, "total", sum(totals.values()))
            if got != [(a, 1, 5), (a, 2, 3), (a, 3, -2), (b, 1, 7)] or totals != {a: 6, b: 7}:
                raise ValueError("эффекты расходятся с исправленным входом")
            detected = int((root / "quarantine.ns").read_text())
            caught_up = int((root / "caught-up.ns").read_text())
            print(
                f"transport_ms={(caught_up-detected)/1e6:.1f} reconciled_ms={(time.monotonic_ns()-detected)/1e6:.1f}"
            )
```

## Изменение одного условия

```sh
python recover.py shop "$RUN/bad" --broken
```

Фрагмент исправной серии перед сравнением:

```text
before replay [('O1', 1, 5), ('O2', 1, 7)]
effects [('O1', 1, 5), ('O1', 2, 3), ('O1', 3, -2), ('O2', 1, 7)] balances {'O1': 6, 'O2': 7} total 13
```

По O1 в исправленной истории дельты 5, 3 и −2, по O2 одна дельта 7. В ошибочном варианте
отложенная −2 исчезает. При том же transport_lag итог становится 15, и сверка завершает
программу ошибкой.

В ошибочном прогоне буфер очищен без применения последней версии. Непрерывный
префикс у первого ключа оканчивается на 2. Итог по нему равен 8.
Сохранённый offset уже достиг конца раздела. Убедись, что процесс вернул ошибку:

```text
ValueError: эффекты расходятся с исправленным входом
```

Снова выполни тот же сценарий без --broken в новой директории:

```sh
python recover.py shop "$RUN/repaired"
```

После последней прикладной сверки программа вывела на darwin/arm64 с одним
разделом и четырьмя входными записями:

```text
transport_ms=26.6 reconciled_ms=2437.6
```

Обе длительности отсчитываются от помещения версии 2 в карантин. Первая заканчивается
после commit последней позиции, вторая — после завершения процесса-потребителя,
исправления записи, применения отложенной версии и сверки в родительском процессе.
На оценку влияют закрытие Kafka-клиента и переключения процессов.

Для хронометража определи начало инцидента по помещению в карантин и отдельно
замерь время от включения исправления до последней сверенной строки. Один запуск
Kafka в Docker с новой группой включает также холодный старт брокера. Общее
время команды не даёт длительности самого replay.

## Go-стенд карантина и доигрывания отложенных версий

Полная модель маршрутизации в карантин (`DLQ`), буферизации внеочередных версий (`deferred`) и последовательного доигрывания после исправления дефектной записи собрана на Go в [Go-стенд](go) ([recover.go](go/recover.go) и [recover_test.go](go/recover_test.go)).

```sh
cd go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestQuarantineDeferredAndReplay
    recover_test.go:56: verified: O1_max_ver=3 O2_max_ver=1 quarantine=1 committed=6
--- PASS: TestQuarantineDeferredAndReplay (0.00s)
PASS
ok  	example.com/kafkarecover	1.307s
```

## Что получилось

| Гипотеза | Что наблюдали | Что проверить в другом прогоне |
|---|---|---|
| Если испорчена версия O1:2, обработчик успеет подтвердить все позиции и применить O2:1 | По O1 в исправленной истории дельты 5, 3 и −2, по O2 одна дельта 7 | Исследуй последний ключ, содержимое карантина и отложенные версии. |

Для S11 сохрани наблюдение о независимых ключах. Повтор детерминированной ошибки расходует
бюджет очереди и отнимает у работающих запросов место.

## Навигация

[← S09 · Saga и компенсирующие операции](../S09-saga-и-компенсации/01-Теория%20(Saga%20и%20компенсирующие%20операции).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Kafka%20при%20восстановлении).md)

Смежные уроки — [A10 · Эволюция архитектуры](../../06-Архитектор/A10-эволюция-архитектуры/01-Теория%20(Эволюция%20архитектуры).md).
