---
уровень: "Middle"
урок: "M24"
тема: "Redis и кэширование"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M24 Практика — Redis и кэширование"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/хранение"
---

# M24. Redis и кэширование · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Redis%20и%20кэширование).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Redis%20и%20кэширование).md)

## Что делаем

Покупатель видит цену 199 копеек, хотя поставщик уже поднял её до 209. Выясним, в какой момент на экране появится новая цена и что увидит покупатель, если Redis перестанет отвечать.

1. В локальном Redis выполни `SET price:A:RUB 199 EX 5`. Последние два аргумента задают срок хранения в пять секунд.
2. Прочитай цену ещё раз. Измени её в учебном источнике на 209. Дождись, пока истекут пять секунд с момента записи, и снова запроси цену через приложение.
3. Останови Redis. Убедись, что приложение по-прежнему может узнать цену прямо у источника. Такой запасной способ получения ответа называют `fallback`.

## Контрольный прогон

Положи в Redis ключи price:X:A:RUB и price:Y:A:RUB. Затем задай позднюю дату для цены и выведи её в
ответе. На холодном запросе добавляй счётчик чтений исходника, на тёплом сверяй отсутствие
повторного запроса.

## Опыт с холодным ключом

> **Основной путь курса — на Go:** готовый Go-клиент RESP2 с TTL jitter, negative caching, тестом под `-race` и `compose.yaml` лежит в [Go-стенде](пример/go) (см. раздел «Go-клиент поверх того же контракта» ниже). Скрипт [price.py](пример/price.py) сохранён ниже только как дополнительный иллюстративный вариант.

Выполни `docker run --rm -d --name shop-cache redis:7-alpine`, затем
`docker exec -it shop-cache redis-cli`. В приглашении клиента введи команды по одной.

```text
GET price:A
SET price:A 125 EX 15
TTL price:A
GET price:A
```

Для первого GET получишь nil, для последнего — "125", если прошло меньше 15 секунд. Повтори GET
после истечения срока. Теперь измени цену в PostgreSQL и сразу прочитай ключ Redis, пока он жив.
Старое значение допустимо для витрины только в пределах согласованного периода устаревания. Перед
подтверждением заказа повторно проверь цену по источнику истины. Моделируй промах как «читаем БД →
кладём цену с TTL → отдаём ответ». Команда `docker stop shop-cache` имитирует недоступность кэша.
Проверь, что результат по A всё ещё можно получить из каталога, и измерь дополнительное число
запросов в БД.

## Пройди запрос от витрины до источника

В marketplace/labs/m24 положи [price.py](пример/price.py). Это клиент для опыта: SQLite хранит
текущую цену, Redis хранит её строковое представление пять секунд. Стоимость вызова docker exec
здесь в измерение задержки сервиса не входит. Запусти чистый Redis, подготовь источник. Команды до
sleep введи одним блоком.

```sh
export CACHE_CONTAINER=shop-cache-m24
docker run --rm -d --name "$CACHE_CONTAINER" redis:7-alpine
sqlite3 source.db "CREATE TABLE prices(sku TEXT,currency TEXT,amount INTEGER,PRIMARY KEY(sku,currency)); INSERT INTO prices VALUES('A','RUB',199),('A','USD',0)"
python3 price.py A RUB
sqlite3 source.db "UPDATE prices SET amount=209 WHERE currency='RUB'"
python3 price.py A RUB
python3 price.py A USD
python3 price.py Q RUB
sleep 6
python3 price.py A RUB
docker stop "$CACHE_CONTAINER"
python3 price.py A RUB
```
    
```text
miss 199
hit 199
miss 0
miss/absent NULL
miss 209
unavailable 209
```

Сразу после UPDATE ключ существует, а его значение расходится с источником. После истечения TTL ключ
отсутствует. В этих двух состояниях полезно считать разные вещи: возраст сохранённого ответа и число
обращений к источнику. Ноль в строке USD проходит проверку наличия.

## Как собрать price.py

В рабочей копии открой `price.py`.

### Прочитай протокольное значение Redis

У redis-cli в режиме --json отсутствие ключа превращается в JSON null. Известная цена остаётся
строкой. Команда Docker с ненулевым кодом означает ошибку обращения; её нужно различать с успешно
прочитанным null.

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
```

### Выдели тёплый путь

Собираем ключ, пробуем GET и немедленно возвращаемся на попадании. При нуле проверка value is not
None истинна. Остановись перед SQL и предскажи, с какими reason до него можно дойти.

```python
def read(db, sku, currency):
    key = f"price:{sku}:{currency}"
    try:
        value = redis("GET", key)
        if value is not None:
            return int(value), "hit"
        reason = "miss"
    except (subprocess.SubprocessError, OSError):
        reason = "unavailable"
```

### Проверь источник и заполни кэш

Запрос параметризован SKU и валютой. После успешного чтения попытка SET может тоже завершиться
ошибкой — цена от источника уже известна. Сохраняй её даже при таком исходе. При отсутствии строки
возвращай явный пропуск.

```python
row = db.execute("SELECT amount FROM prices WHERE sku=? AND currency=?",
                     (sku, currency)).fetchone()
    if row is None:
        return None, f"{reason}/absent"
    if reason == "miss":
        try:
            redis("SET", key, str(row[0]), "EX", "5")
        except (subprocess.SubprocessError, OSError):
            reason = "unavailable"
    return row[0], reason
```

### Проверь границу между вызовами

Каждый запуск программы открывает свою SQLite-сессию. Второй процесс может получить попадание только
в отдельном Redis. Это помогает заметить подмену сетевого кэша словарём в памяти CLI.

```python
if __name__ == "__main__":
    with sqlite3.connect("source.db") as db:
        price, source = read(db, *sys.argv[1:])
        print(source, "NULL" if price is None else price)
```

## Сколько чтений оплатил источник

Проведи измерение на одной известной цене, известном нуле и отсутствующей записи. Устаревшее значение узнаётся по сравнению с исходной строкой непосредственно после UPDATE.

### Измерь реальные запросы к SQLite

Сохрани probe.py рядом с модулем. Счётчик привязан к соединению, которым пользуется read. Полученный hit должен пройти без SQL.

```python
import sqlite3
import sys
from price import read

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
export CACHE_CONTAINER=m24-shop-reads
docker run --rm -d --name "$CACHE_CONTAINER" redis:7-alpine
docker exec "$CACHE_CONTAINER" redis-cli PING
sqlite3 source.db <<'SQL'
CREATE TABLE prices(sku TEXT,currency TEXT,amount INTEGER,PRIMARY KEY(sku,currency));
INSERT INTO prices VALUES('A','RUB',199),
                         ('A','USD',0);
SQL
```

### Измени только источник

Выполни подряд, пока у первого ключа жив TTL в пять секунд. Последняя колонка — число чтений. Если делал паузу, начни опыт с пустыми ключами и исходной ценой.

```sh
python3 probe.py A RUB
sqlite3 source.db "UPDATE prices SET amount=209 WHERE currency='RUB'"
python3 probe.py A RUB
python3 probe.py A USD
python3 probe.py Q RUB
```

```text
A RUB miss 199 1
A RUB hit 199 0
A USD miss 0 1
Q RUB miss/absent None 1
```

### Дождись истечения и останови кэш

При истечении появляется новое число из БД. Отказ Redis заставляет снова читать источник. На этом шаге сравни значения и число запросов.

```sh
sleep 6
python3 probe.py A RUB
docker stop "$CACHE_CONTAINER"
python3 probe.py A RUB
```

```text
A RUB miss 209 1
A RUB unavailable 209 1
```

### Посчитай цену сценария

Из шести запросов первый заполняет кэш, второй использует старую цену, два выясняют другую валюту и пропуск, ещё два читают после истечения и остановки. По записанным строкам посчитай фактические чтения.

```sh
python3 - <<'PY'
counts = [1, 0, 1, 1, 1, 1]
print("чтений источника", sum(counts), "из", len(counts))
PY
```

```text
чтений источника 5 из 6
```

При высоком hit rate также проверь возраст выданных значений. Остановка Redis сохраняет верный ответ только при доступном источнике и достаточном бюджете времени на резервное чтение.

### Разбери пограничный запрос

Если пауза между UPDATE и GET случайно превысила пять секунд, следующий ответ сразу окажется свежим. Запиши TTL перед чтением через docker exec "$CACHE_CONTAINER" redis-cli TTL price:A:RUB. Значение −2 означает, что ключ уже исчез. Запусти опыт заново в отдельном свежем кэше и выполни первые команды одним блоком.

## Go-клиент поверх того же контракта

В реальном сервисе приложение не запускает `docker exec redis-cli`, а держит пул TCP-соединений по протоколу RESP2/RESP3. В папке [Go-стенд](пример/go) собран готовый Go-модуль ([cache.go](пример/go/cache.go) и [cache_test.go](пример/go/cache_test.go)), который проверяет тот же сценарий без внешних зависимостей:

- интерфейс `Store` (`Get`, `SetEX`) напрямую соответствует операциям `*redis.Client` из `github.com/redis/go-redis/v9`;
- `RESPClient` реализует реальное кадрирование RESP2 (`GET`, `SET key val EX sec`, различение `$-1\r\n` как `ErrMiss` и сетевого сбоя) поверх любого `net.Conn` — для контейнера это `net.DialTimeout("tcp", "127.0.0.1:6379", time.Second)`, а в тесте поток в памяти `net.Pipe()`;
- `PriceCache` добавляет **TTL jitter** (`rand.N(jitter)` из `math/rand/v2`) и **negative caching** (короткий ключ `"absent"` для несуществующего `Q:RUB`), а при остановке Redis продолжает отдавать ответ из источника (`Origin: "unavailable"`).

Запусти проверку с детектором гонок:

```sh
cd пример/go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestPriceCacheLifecycle
    cache_test.go:174: verified: hit/zero/negative_hit/ttl/fallback reads=5
--- PASS: TestPriceCacheLifecycle (0.00s)
PASS
ok  	example.com/rediscache	1.374s
```

## Что получилось

Источник прочитан в каждом случае, кроме hit. По одной цифре в ответе нельзя отличить возврат к
источнику от чтения устаревшего ключа.

## Навигация

[← M23 · Объектное хранилище и S3 API](../M23-объектное-хранилище-и-s3-api/01-Теория%20(Объектное%20хранилище%20и%20S3%20API).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Redis%20и%20кэширование).md)

Смежные уроки — [S06 · Транзакционная и аналитическая нагрузка, PostgreSQL и ClickHouse](../../03-Senior/S06-транзакционная-и-аналитическая-нагрузка-postgresql-и-clickhouse/01-Теория%20(Транзакционная%20и%20аналитическая%20нагрузка,%20PostgreSQL%20и%20ClickHouse).md).
