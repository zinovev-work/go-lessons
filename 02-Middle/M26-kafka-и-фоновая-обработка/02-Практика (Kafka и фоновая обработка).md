---
уровень: "Middle"
урок: "M26"
тема: "Kafka и фоновая обработка"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M26 Практика — Kafka и фоновая обработка"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/системный-анализ"
  - "тема/распределённые-системы"
---

# M26. Kafka и фоновая обработка · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Kafka%20и%20фоновая%20обработка).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Kafka%20и%20фоновая%20обработка).md)

## Что делаем

На складе пять единиц товара. Заказ один, на две штуки. Даже если склад получит сообщение дважды, в остатке должно быть три штуки. Проверим два способа получить повтор.

1. Дважды опубликуй `OrderAccepted` для `order_id=7`. У обоих сообщений один идентификатор события `event_id=e7`.
2. Пусть потребитель в одной транзакции запишет идентификатор и зарезервирует две единицы. Если идентификатор уже есть, повторно резервировать товар нельзя.
3. Только после подтверждения транзакции в базе (`commit`) сохрани в Kafka позицию для следующего чтения.
4. Сверь остаток с ожидаемым значением `5 − 2 = 3`.
5. Во втором опыте останови обработчик между подтверждением транзакции и сохранением позиции. Запусти его снова. Объясни, откуда взялся повтор на этот раз и почему остаток тот же.

## Контрольный прогон

Укажи consumer group магазина и стабильный ID сообщения отдельно от Kafka offset. Для одной записи
запиши позицию, исходный запас, состояние inbox и итог. Сравни две последовательности операций на
бумаге, затем воспроизведи вторую на стенде.

## Две доставки в одном разделе

> **Основной путь курса — на Go:** потребитель с транзакционным `inbox`, `DisableAutoCommit`, проверкой конфликта полезной нагрузки и `compose.yaml` для Kafka лежит в [Go-стенде](пример/go) (см. раздел «Go-стенд потребителя и docker compose» ниже). Скрипт [worker.py](пример/worker.py) оставлен только как дополнительный стенд.

Запусти `docker run --rm -d --name shop-kafka apache/kafka:4.0.2`. Командой
`docker logs shop-kafka` посмотри ход старта. Войди внутрь через `docker exec -it shop-kafka sh`.
Сервер и клиент теперь видят один и тот же адрес localhost. Эти команды используют инструменты из
образа.

```sh
cd /opt/kafka/bin
./kafka-topics.sh --bootstrap-server localhost:9092 --create --if-not-exists --topic shop.orders --partitions 1 --replication-factor 1
./kafka-console-producer.sh --bootstrap-server localhost:9092 --topic shop.orders
```

Введи два раза одну строку `{"event_id":"e7","order":"O7"}`, нажимая Enter после каждой, затем
Ctrl+C. Выполни
`./kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic shop.orders --from-beginning --max-messages 2 --property print.offset=true`. В новом журнале увидишь два сообщения с разными смещениями и одним event_id. У брокера обе записи
законны. Прикладной эффект «зарезервировать товар» должен произойти один раз. Перед сохранением
смещения обработчик должен зафиксировать бизнес-эффект вместе с ключом обработанного события. Окно
между этой транзакцией и фиксацией смещения изучается в S08 и S10. Команды относятся к
одноброкерному учебному стенду. [Руководство
Kafka](https://kafka.apache.org/40/getting-started/quickstart/)

## Падение между двумя подтверждениями

Предыдущий опыт оставь в своём брокере. Для нового опыта в marketplace/labs/m26 скопируй
[worker.py](пример/worker.py). В нём реальный consumer читает ровно одну запись за poll. У группы
отключено автоматическое сохранение смещения. Подготовь отдельный брокер с доступом из терминала.

```sh
docker run --rm -d --name m26-broker -p 127.0.0.1:19092:9092 \
  -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://127.0.0.1:19092 \
  -e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093 \
  -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
  -e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT \
  -e KAFKA_PROCESS_ROLES=broker,controller -e KAFKA_NODE_ID=1 \
  -e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 \
  -e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 apache/kafka:4.0.2
```

```sh
python3 -m venv .venv
.venv/bin/pip install kafka-python==3.0.13
.venv/bin/python worker.py shop publish
.venv/bin/python worker.py shop consume --stop-after-commit
sqlite3 shop.db 'SELECT * FROM balances'
.venv/bin/python worker.py shop consume
sqlite3 shop.db 'SELECT * FROM balances; SELECT count(*) FROM inbox'
```

Публикация даёт две записи в одном разделе. Следующие строки потребителя показывают offset,
event_id, признак вставки и остаток.

```text
0 e7 1 3
сбой после commit БД
0 e7 0 3
1 e7 0 3
```

Восстановленный процесс читает offset 0 повторно. Затем он видит отдельную публикацию того же факта
на offset 1. Обе уже представлены одним ключом в inbox. Если перенести уменьшение остатка за пределы
ветки inserted, повторное чтение даст 1 вместо 3; восстанови условие и начни на новом топике, группе
и файле БД.

## Как собрать worker.py

В рабочей копии открой `worker.py`.

### Задай устойчивые идентификаторы

Тема и группа привязаны к учебному проекту. При перезапуске передай прежний project, иначе будешь
смотреть историю другой группы. Поле owner задаёт ключ маршрутизации, отдельный event идентифицирует
эффект.

```python
"""Один раздел и одна группа на проект. Чекпоинт хранится в Kafka, эффект в SQLite."""
import argparse
import json
import os
import sqlite3

from kafka import KafkaConsumer, KafkaProducer

parser = argparse.ArgumentParser()
parser.add_argument("project", choices=["shop", "invest"])
parser.add_argument("action", choices=["publish", "consume"])
parser.add_argument("--stop-after-commit", action="store_true")
args = parser.parse_args()
topic = args.project + ".events"
broker = os.environ.get("KAFKA_ADDR", "127.0.0.1:19092")
shop = args.project == "shop"
events = [("e7", "7", -2), ("e7", "7", -2)] if shop else [
    ("d1", "P1", 70), ("d1", "P1", 70), ("d2", "P1", 70)]
```

### Дождись подтверждения публикации

Получение позиции записи подтверждает её приём брокером. На этом шаге SQLite-база потребителя ещё
может не существовать. Посчитай сообщения независимо от будущего баланса.

```python
if args.action == "publish":
    producer = KafkaProducer(bootstrap_servers=broker, acks="all")
    try:
        for event in events:
            record = producer.send(topic, key=event[1].encode(), value=json.dumps(event).encode()).get(timeout=20)
            print(record.partition, record.offset, event[0])
    finally:
        producer.close()
```

### Свяжи чтение с одним событием

Max poll records равен единице. После успешной обработки можно подтвердить текущую позицию без риска
перескочить через вторую запись из той же уже выданной партии.

```python
else:
    consumer = KafkaConsumer(topic, bootstrap_servers=broker, group_id=topic + ".ledger",
                             enable_auto_commit=False, auto_offset_reset="earliest",
                             max_poll_records=1)
    try:
        with sqlite3.connect(args.project + ".db") as db:
            db.executescript("""
                CREATE TABLE IF NOT EXISTS inbox(id TEXT PRIMARY KEY, owner TEXT, delta INTEGER);
                CREATE TABLE IF NOT EXISTS balances(owner TEXT PRIMARY KEY, amount INTEGER CHECK(amount>=0));
            """)
            for _ in events:
                batch = consumer.poll(timeout_ms=30000, max_records=1)
                if not batch:
                    raise TimeoutError("нет ожидаемого события")
                record = next(iter(batch.values()))[0]
                event, owner, delta = json.loads(record.value)
```

### Прими факт и изменение в одной транзакции

Флаг inserted сообщает, была ли новая строка в inbox. При повторе сравни owner и delta с прежним
содержимым. Остановка внизу расположена после выхода из with db и до consumer.commit(). Именно в
этом окне возможен повтор уже применённого эффекта.

```python
with db:
                    inserted = db.execute("INSERT INTO inbox VALUES(?,?,?) ON CONFLICT(id) DO NOTHING",
                                          (event, owner, delta)).rowcount
                    if inserted:
                        db.execute("INSERT OR IGNORE INTO balances VALUES(?,?)", (owner, 5 if shop else 0))
                        db.execute("UPDATE balances SET amount=amount+? WHERE owner=?", (delta, owner))
                    elif db.execute("SELECT owner,delta FROM inbox WHERE id=?", (event,)).fetchone() != (owner, delta):
                        raise ValueError("конфликт содержания события")
                amount, = db.execute("SELECT amount FROM balances WHERE owner=?", (owner,)).fetchone()
                print(record.offset, event, inserted, amount, flush=True)
                if args.stop_after_commit:
                    raise SystemExit("сбой после commit БД")
                consumer.commit()
    finally:
        consumer.close(autocommit=False)
```

## Что осталось в брокере после конфликта

Продолжи после успешного восстановления, прежде чем останавливать учебный брокер. Активируй окружение с kafka-python и работай только в теме shop.events этого стенда.

### Прочитай позицию группы без её изменения

Сохрани checkpoint.py рядом с worker.py. Он не подписывается на чтение и не подтверждает новые записи. Аргумент — имя проекта. После успешной обработки запиши позицию группы для раздела 0.

```python
import os
import sys
from kafka import KafkaConsumer, TopicPartition
topic = sys.argv[1] + ".events"
reader = KafkaConsumer(
    bootstrap_servers=os.environ.get("KAFKA_ADDR", "127.0.0.1:19092"),
    group_id=topic + ".ledger",
    enable_auto_commit=False,
)
try:
    print(reader.committed(TopicPartition(topic, 0)))
finally:
    reader.close()
```

### Опубликуй несовместимый повтор

В новой записи тот же бизнес-ключ и владелец, но другая сумма. Брокер разрешает такую публикацию. Сохрани этот код как conflict.py и запусти в той же venv.

```python
import json
import os
from kafka import KafkaProducer
producer = KafkaProducer(
    bootstrap_servers=os.environ.get("KAFKA_ADDR", "127.0.0.1:19092"),
    acks="all",
)
try:
    item = ['e7', '7', -3]
    ack = producer.send('shop.events',
                        key=item[1].encode(),
                        value=json.dumps(item).encode()).get(timeout=20)
    print("offset", ack.offset)
finally:
    producer.close()
```

### Сопоставь обе стороны подтверждения

Сначала измерь позицию, затем отправь один конфликт. Consumer должен завершиться с ошибкой. Новый запуск встретит ту же запись, пока оператор не разрешит конфликт.

```sh
python checkpoint.py shop
python conflict.py
python worker.py shop consume
python checkpoint.py shop
```

```text
checkpoint 2 offset 2 checkpoint 2
ValueError: конфликт содержания события
```

### Сверь эффект со стороны хранилища

Из рабочего каталога проверь владельца и оба независимых итога. Повторное чтение offset не должно уменьшать склад или увеличивать остаток счёта.

```sh
sqlite3 -separator " " shop.db 'SELECT owner,amount FROM balances; SELECT count(*),sum(delta) FROM inbox;'
```

```text
7 3
1 -2
```

В worker.py число poll рассчитано на исходную серию. После успешного конца все её записи подтверждены. Для повторения с нуля используй отдельный свежий брокер и пустую папку базы; для проверки отказа нужен прежний checkpoint.

## Go-стенд потребителя и docker compose

Тот же сценарий работы consumer group реализован на Go в [Go-стенд](пример/go) ([consumer.go](пример/go/consumer.go), [consumer_test.go](пример/go/consumer_test.go)):
- брокер для ручного прогона поднимается одной командой через [compose.yaml](пример/go/compose.yaml) (`docker compose up -d`) без длинного `docker run`;
- в `ProcessOnce` проверяются транзакционное применение `inbox`, падение до `Commit`, повторное чтение `offset 0`, прикладной дубль `offset 1`, конфликт содержимого под тем же `event_id` без сдвига offset и отмена по `ctx.Done()`.

```sh
cd пример/go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestConsumerCrashDuplicateAndConflict
    consumer_test.go:116: verified: replay=ok dup=ok conflict_stopped_at=2 balance=3 inbox=1
--- PASS: TestConsumerCrashDuplicateAndConflict (0.00s)
PASS
ok  	example.com/kafkaconsumer	1.268s
```

## Что получилось

После двух доставок и повторного чтения первой записи заказ 7 оставил 3 единицы. Квитанция inbox и
баланс записаны одной транзакцией.

## Навигация

[← M25 · gRPC и Protocol Buffers](../M25-grpc-и-protocol-buffers/01-Теория%20(gRPC%20и%20Protocol%20Buffers).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Kafka%20и%20фоновая%20обработка).md)

Смежные уроки — [T01 · Технические требования](../../04-Техлид/T01-технические-требования/01-Теория%20(Технические%20требования).md) · [M02 · Несколько портфелей, счетов и источников](../M02-несколько-портфелей-счетов-и-источников/01-Теория%20(Несколько%20портфелей,%20счетов%20и%20источников).md) · [S08 · Целостность между сервисами](../../03-Senior/S08-целостность-между-сервисами/01-Теория%20(Целостность%20между%20сервисами).md).
