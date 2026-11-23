---
уровень: "Middle"
урок: "M15"
тема: "Redis и кэширование"
тип: "Домашнее задание"
проект: инвестпортфель
aliases:
  - "M15 Домашнее задание — Redis и кэширование"
tags:
  - "курс/middle"
  - "материал/домашнее-задание"
  - "тема/хранение"
---

# M15. Redis и кэширование · Домашнее задание

[Middle](../README.md) · [Теория](01-Теория%20(Redis%20и%20кэширование).md) → [Практика](02-Практика%20(Redis%20и%20кэширование).md) → **Домашнее задание**

## Как это связано с практикой

| В магазине | В портфеле |
|---|---|
| Ключ по SKU и валюте | Ключ по бумаге, валюте и дате оценки |

## Инвестпортфель · самостоятельная работа

Проверь холодный и тёплый запрос, истечение TTL и отказ Redis. Измерь обращения к основному
источнику для каждого сценария.

Работай в investor/labs/m15. Для AAA за 28 февраля задай RUB=11000 и USD=0. За 27 февраля в RUB
котировки нет. Сначала получи эти ответы через источник, затем через кэш; счётчик чтений источника
вынеси за пределы кэша на стороне БД.

## Критерии приёмки

Для трёх запросов 28/RUB, 28/USD, 27/RUB нужны соответственно 11000, 0 и явный пропуск. После
изменения рублёвой цены на 11100 её прежнее значение доступно до истечения TTL. При остановке Redis
обе существующие цены доступны.


Проверь две валюты или две даты одной бумаги. В одном ответе не должны появиться данные другого ключа.

<details>
<summary>Разбор решения</summary>

Возьми [price.py](пример/price.py). Добавь day в PRIMARY KEY, запрос SELECT и ключ Redis, передавай
дату четвёртым аргументом read. Проверь последовательность 28/RUB → 27/RUB → 28/USD сразу, пока TTL
первого ключа жив. Затем обнови только строку 28/RUB и пройди тот же цикл miss, hit, истечение,
остановка, что в практике. Для независимой сверки выполни SELECT day,currency,amount FROM prices
ORDER BY day,currency. Если убрать день из ключа, неизвестная оценка за 27-е вернется как 11000;
верни день и повтори на пустом кэше.

</details>

## Сколько чтений оплатил источник

Проведи измерение на одной известной цене, известном нуле и отсутствующей записи. Устаревшее значение узнаётся по сравнению с исходной строкой непосредственно после UPDATE.

<details>
<summary>Рабочее решение и повторный прогон</summary>

### Нормализуй ключ и запрос

В investor/labs/m15 создай dated.py. Здесь для короткого опыта дни обозначены строками 27 и 28. В полном ряду используй однозначную календарную дату.

```python
"""Чтение одной цены. Источник SQLite, кэш с TTL в учебном Redis."""
import json
import os
import sqlite3
import subprocess
import sys

def redis(*args):
    result = subprocess.run(["docker", "exec", os.environ["CACHE_CONTAINER"],
                             "redis-cli", "--json", *args],
                            check=True, timeout=2, capture_output=True, text=True)
    return json.loads(result.stdout)

def read(db, sku, currency, day):
    key = f"price:{sku}:{currency}:{day}"
    try:
        value = redis("GET", key)
        if value is not None:
            return int(value), "hit"
        reason = "miss"
    except (subprocess.SubprocessError, OSError):
        reason = "unavailable"

    row = db.execute("SELECT amount FROM prices WHERE sku=? AND currency=? AND day=?",
                     (sku, currency, day)).fetchone()
    if row is None:
        return None, f"{reason}/absent"
    if reason == "miss":
        try:
            redis("SET", key, str(row[0]), "EX", "5")
        except (subprocess.SubprocessError, OSError):
            reason = "unavailable"
    return row[0], reason

if __name__ == "__main__":
    with sqlite3.connect("source.db") as db:
        price, source = read(db, *sys.argv[1:])
        print(source, "NULL" if price is None else price)
```

### Измерь реальные запросы к SQLite

Сохрани probe.py рядом с модулем. Счётчик привязан к соединению, которым пользуется read. Полученный hit должен пройти без SQL.

```python
import sqlite3
import sys
from dated import read

with sqlite3.connect("source.db") as db:
    queries = []
    db.set_trace_callback(queries.append)
    value, via = read(db, *sys.argv[1:])
    reads = sum(q.startswith("SELECT amount") for q in queries)
    print(*sys.argv[1:], via, value, reads)
```

### Начни с отдельного источника

Создай новую рабочую папку для этого опыта и перенеси туда модули. Подними отдельный кэш без прежних ключей. В случае повторного опыта задай новое имя контейнера и новый каталог для базы.

```sh
export CACHE_CONTAINER=m15-invest-reads
docker run --rm -d --name "$CACHE_CONTAINER" redis:7-alpine
docker exec "$CACHE_CONTAINER" redis-cli PING
sqlite3 source.db <<'SQL'
CREATE TABLE prices(sku TEXT,currency TEXT,amount INTEGER,day TEXT,PRIMARY KEY(sku,currency,day));
INSERT INTO prices VALUES('AAA','RUB',11000,'28'),
                         ('AAA','USD',0,'28');
SQL
```

### Измени только источник

Выполни подряд, пока у первого ключа жив TTL в пять секунд. Последняя колонка — число чтений. Если делал паузу, начни опыт с пустыми ключами и исходной ценой.

```sh
python3 probe.py AAA RUB 28
sqlite3 source.db "UPDATE prices SET amount=11100 WHERE currency='RUB'"
python3 probe.py AAA RUB 28
python3 probe.py AAA USD 28
python3 probe.py AAA RUB 27
```

```text
AAA RUB 28 miss 11000 1
AAA RUB 28 hit 11000 0
AAA USD 28 miss 0 1
AAA RUB 27 miss/absent None 1
```

### Дождись истечения и останови кэш

При истечении появляется новое число из БД. Отказ Redis заставляет снова читать источник. На этом шаге сравни значения и число запросов.

```sh
sleep 6
python3 probe.py AAA RUB 28
docker stop "$CACHE_CONTAINER"
python3 probe.py AAA RUB 28
```

```text
AAA RUB 28 miss 11100 1
AAA RUB 28 unavailable 11100 1
```

</details>

## Вопросы

**За какую дату должна отсутствовать цена AAA?**

<details>
<summary>Ответ</summary>

За 27 февраля. Если ответ пришёл с 28-го, ключ пропустил дату или исходный запрос выбрал будущее
наблюдение.

</details>

**Как различить известные 0 USD и пропуск?**

<details>
<summary>Ответ</summary>

Для 28/USD источник вернёт строку с числом 0. Для отсутствующего дня не вернётся строка. Проверь оба
результата подряд.

</details>

**Что записать после обновления источника до 11100?**

<details>
<summary>Ответ</summary>

Значение источника, находящееся в Redis старое 11000 и оставшийся TTL. Тогда устаревание наблюдается
напрямую.

</details>

**Какое значение придёт после истечения ключа?**

<details>
<summary>Ответ</summary>

При доступном источнике следует новое 11100, а счётчик физических чтений увеличится.

</details>

**Куда присоединить счётчик чтений?**

<details>
<summary>Ответ</summary>

Непосредственно перед SELECT. Счётчик входных HTTP-запросов увеличивался бы и на тёплом пути.

</details>

**Что проверять при остановке Redis?**

<details>
<summary>Ответ</summary>

Значение, происхождение unavailable и факт обращения к рабочему источнику. Уже истёкший ключ сам по
себе не проверяет ветку недоступности.

</details>

**Какая ошибка возможна при повторном чтении после исправления ключа?**

<details>
<summary>Ответ</summary>

Старые записи другой версии формата могут ещё жить в Redis. Для проверки начни на новом префиксе или
в новом учебном экземпляре.

</details>

## Навигация

[← M14 · Объектное хранилище и S3 API](../M14-объектное-хранилище-и-s3-api/01-Теория%20(Объектное%20хранилище%20и%20S3%20API).md) · [Далее · M16 · gRPC и Protocol Buffers](../M16-grpc-и-protocol-buffers/01-Теория%20(gRPC%20и%20Protocol%20Buffers).md)

Смежные уроки — [S04a · Транзакционная и аналитическая нагрузка, PostgreSQL и ClickHouse](../../03-Senior/S04a-транзакционная-и-аналитическая-нагрузка-postgresql-и-clickhouse/01-Теория%20(Транзакционная%20и%20аналитическая%20нагрузка,%20PostgreSQL%20и%20ClickHouse).md).
