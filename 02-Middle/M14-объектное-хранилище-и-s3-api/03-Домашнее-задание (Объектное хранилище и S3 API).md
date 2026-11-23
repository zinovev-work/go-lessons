---
уровень: "Middle"
урок: "M14"
тема: "Объектное хранилище и S3 API"
тип: "Домашнее задание"
проект: инвестпортфель
aliases:
  - "M14 Домашнее задание — Объектное хранилище и S3 API"
tags:
  - "курс/middle"
  - "материал/домашнее-задание"
  - "тема/хранение"
---

# M14. Объектное хранилище и S3 API · Домашнее задание

[Middle](../README.md) · [Теория](01-Теория%20(Объектное%20хранилище%20и%20S3%20API).md) → [Практика](02-Практика%20(Объектное%20хранилище%20и%20S3%20API).md) → **Домашнее задание**

## Как это связано с практикой

| В магазине | В портфеле |
|---|---|
| Оригинал прайса upload-7 | Оригинал отчёта P1-7 |

## Инвестпортфель · самостоятельная работа

Прерви процесс после сохранения файла. При повторном запуске найди висящее задание и заверши его без
второй учётной операции.

Рабочая папка investor/labs/m14. Подготовь CSV с заголовком id,cash и строками 1,10 … 100,10. До
импорта точная сумма равна 1000 копеек. Остановись после PUT. Сверь байты отдельно от числа учтённых
операций.

## Критерии приёмки

При восстановлении дважды получи ready для одного P1-7. После импорта сумма 1000 и ровно 100
различных ID. Замена одной цифры в файле даёт отказ по исходному хешу.


Для файла брокера из 100 строк смоделируй обрыв после сохранения оригинала. Повтор не должен создать
второй журнал сделок.

<details>
<summary>Разбор решения</summary>

Скопируй [archive.py](пример/archive.py) в рабочую папку. Запусти в том же бакете с новым ключом и
новой локальной БД.

```sh
awk 'BEGIN {print "id,cash"; for(i=1;i<=100;i++) print i ",10"}' > report.csv
python3 archive.py P1-7 report.csv --stop-after-put
sqlite3 archive.db 'SELECT job,status,size FROM uploads'
python3 archive.py P1-7 report.csv
python3 archive.py P1-7 report.csv
curl -fsS "$S3_ENDPOINT/reports/P1-7" -o recovered.csv
cmp recovered.csv report.csv
```

```text
P1-7|pending|600
P1-7 600 ready
P1-7 600 ready
```

Создай таблицу импорта с PRIMARY KEY по счёту и id. Разрешай чтение recovered.csv после проверки
ready. Для двух загрузок сопоставь count(*), count(DISTINCT id), sum(cash) с независимыми 100, 100,
1000. Сам загрузчик ведёт только квитанции оригиналов.

</details>

## Доведи сохранённый оригинал до движения денег

После сверки скачанного recovered.csv с квитанцией перенеси операции в отдельный учебный журнал. Ответ ready сам по себе не доказывает однократное зачисление.

<details>
<summary>Рабочее решение и повторный прогон</summary>

### Установи уникальность бизнес-события

Сохрани в investor/labs/m14 файл book_report.py. Запись принадлежит счёту. Под одним ID разрешена только прежняя сумма. Транзакция охватывает весь файл.

```python
import csv
from pathlib import Path
import sqlite3
import sys

account, filename = sys.argv[1:]
with sqlite3.connect("book.db") as db:
    db.execute("""CREATE TABLE IF NOT EXISTS movements(
        account TEXT, op TEXT, amount INTEGER NOT NULL,
        PRIMARY KEY(account,op))""")
    with Path(filename).open(newline="", encoding="utf-8") as f:
        rows = csv.DictReader(f)
        if rows.fieldnames != ["id", "cash"]:
            raise ValueError("заголовок")
        for row in rows:
            key = account, row["id"]
            amount = int(row["cash"])
            old = db.execute("SELECT amount FROM movements WHERE account=? AND op=?", key).fetchone()
            if old is None:
                db.execute("INSERT INTO movements VALUES(?,?,?)", (*key, amount))
            elif old != (amount,):
                raise ValueError("конфликт операции " + row["id"])
    print(*db.execute("""SELECT count(*),count(DISTINCT op),sum(amount)
        FROM movements WHERE account=?""", (account,)).fetchone())
```

### Повтори один файл

После создания recovered.csv запусти разбор дважды. Сверь количество строк, количество разных операций и произведение 100×10.

```sh
python3 book_report.py P1 recovered.csv
python3 book_report.py P1 recovered.csv
```

```text
100 100 1000
100 100 1000
```

### Внеси конфликт во второй строке

Операция 101 стоит перед известной операцией 1 с изменённой суммой. Проверь откат первой строки независимым подключением.

```sh
printf 'id,cash\n101,5\n1,11\n' > broken.csv
python3 book_report.py P1 broken.csv
sqlite3 book.db "SELECT count(*),sum(amount) FROM movements; SELECT count(*) FROM movements WHERE op='101';"
```

```text
ValueError: конфликт операции 1
100|1000
0
```

</details>

## Вопросы

**Почему храним отдельные ключи P1-7 и upload-7?**

<details>
<summary>Ответ</summary>

Один объект принадлежит отчёту счёта, другой — заданию магазина. Полный ключ должен различать эти
области.

</details>

**Чего ожидать сразу после искусственного обрыва?**

<details>
<summary>Ответ</summary>

В SQL одна запись pending. Объект доступен по тому же ключу и содержит полный исходный CSV.

</details>

**Какой размер имеет учебный файл?**

<details>
<summary>Ответ</summary>

При заголовке id,cash и строках 1,10 … 100,10 с переводами LF получилось 600 байтов. Другие переводы
строк изменят байтовую сумму.

</details>

**Как проверить восстановленные байты независимо?**

<details>
<summary>Ответ</summary>

Скачать объект другим запросом и сравнить с исходным файлом через cmp или отдельный SHA-256.

</details>

**Что делать, если размер тот же, а хеш изменился?**

<details>
<summary>Ответ</summary>

Остановить автоматическую публикацию, оставить состояние для разбора и сохранить обе контрольные суммы.

</details>

**Почему число квитанций не доказывает однократный учёт?**

<details>
<summary>Ответ</summary>

Один файл можно разобрать повторно разными попытками. Бизнес-журнал дополнительно сверяют по ключам
операций.

</details>

**Какой контроль должен пережить второй запуск?**

<details>
<summary>Ответ</summary>

Один готовый объект, один ожидаемый хеш, 100 разных операций и сумма 1000. Каждый из этих
показателей проверяет свою границу.

</details>

## Навигация

[← M13c · Алгоритмический тренинг — структуры и обходы](../M13c-алгоритмы-структуры-и-обходы/01-Теория%20(Алгоритмический%20тренинг%20—%20структуры%20и%20обходы).md) · [Далее · M15 · Redis и кэширование](../M15-redis-и-кэширование/01-Теория%20(Redis%20и%20кэширование).md)

Смежные уроки — [M12 · SQL под нагрузкой](../M12-sql-под-нагрузкой/01-Теория%20(SQL%20под%20нагрузкой).md).
