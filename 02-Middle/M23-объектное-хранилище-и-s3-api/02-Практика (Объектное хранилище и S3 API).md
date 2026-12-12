---
уровень: "Middle"
урок: "M23"
тема: "Объектное хранилище и S3 API"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M23 Практика — Объектное хранилище и S3 API"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/хранение"
---

# M23. Объектное хранилище и S3 API · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Объектное%20хранилище%20и%20S3%20API).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Объектное%20хранилище%20и%20S3%20API).md)

## Что делаем

1. Для отчёта продавца создай pending с ID upload-7.
2. Передай файл локальному S3 через поток и посчитай SHA-256 при чтении.
3. До изменения статуса на ready останови процесс.
4. При повторе найди объект по устойчивому ключу, сверь размер и хеш и заверши ту же запись.

## Контрольный прогон

Для каждого из трёх состояний запиши результат операции HEAD и записи БД. Прогони восстановитель
дважды. После второго прогона число готовых файлов и метаданные должны совпадать с первым.

## Локальная загрузка и сверка содержимого

> **Основной путь курса — на Go:** полный Go-стенд S3-загрузчика (`HEAD → условный PUT → SHA-256 → ready`) и `compose.yaml` лежат в [Go-стенде](пример/go) (разбор запуска ниже в разделе «Go-клиент и docker compose для S3»). Старый CLI-скрипт [archive.py](пример/archive.py) оставлен ниже только как вспомогательный вариант.

Чтобы исследовать S3 API, используй S3Mock. В рабочем каталоге создай prices.csv и запусти
`docker run --rm -d --name shop-s3 -p 127.0.0.1:9090:9090 adobe/s3mock`. Команды ниже используют
AWS CLI в терминале. Параметр --no-sign-request подходит для этого эмулятора, регион и endpoint
переданы явно. Учетная запись облака не нужна.

```sh
aws --no-sign-request --region us-east-1 --endpoint-url http://127.0.0.1:9090 s3api create-bucket --bucket shop-reports
aws --no-sign-request --region us-east-1 --endpoint-url http://127.0.0.1:9090 s3api put-object --bucket shop-reports --key seller/7/report.csv --body prices.csv
aws --no-sign-request --region us-east-1 --endpoint-url http://127.0.0.1:9090 s3api head-object --bucket shop-reports --key seller/7/report.csv
aws --no-sign-request --region us-east-1 --endpoint-url http://127.0.0.1:9090 s3api get-object --bucket shop-reports --key seller/7/report.csv copy.csv
```

Сравни ContentLength с числом байтов файла, затем хеши prices.csv и copy.csv через `shasum -a 256`
на macOS, `sha256sum` на Linux, `Get-FileHash` в PowerShell. HEAD показывает метаданные без
скачивания тела. Для своей проверки содержимого храни SHA-256 в записи импорта. Не выводи хеш из
ETag: его смысл зависит в том числе от способа загрузки. Эмулятор подходит для опыта с отказом между
БД и загрузкой объекта. Срок действия подписанных ссылок им не проверяется.
[S3Mock](https://github.com/adobe/S3Mock) · [Установщик AWS
CLI](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html)

## Верни квитанцию после остановки процесса

Из корня marketplace создай `labs/m23`. Скопируй туда файл из J30 и [загрузчик](пример/archive.py)
под именами `report.csv` и `archive.py`. В новом каталоге задай адрес работающего S3Mock. Команды
рассчитаны на пустой бакет отдельного стенда.

```sh
export S3_ENDPOINT=http://127.0.0.1:9090
curl -fsS -X PUT "$S3_ENDPOINT/reports"
python3 archive.py upload-7 report.csv --stop-after-put
sqlite3 archive.db 'SELECT job,status,size FROM uploads'
python3 archive.py upload-7 report.csv
python3 archive.py upload-7 report.csv
sqlite3 archive.db 'SELECT count(*),status FROM uploads GROUP BY status'
```
    
```text
объект записан, квитанция pending
upload-7|pending|53
upload-7 53 ready
upload-7 53 ready
1|ready
```

Первый процесс фиксирует размер и SHA-256 до обращения по сети. PUT читает открытый файл порциями.
После обрыва второй процесс находит объект по ключу задания, читает его порциями и сравнивает хеш с
квитанцией. Объект того же размера с другим содержимым должен оставить запись pending. Проверь на
отдельном новом задании, заменив байт через PUT перед восстановлением.

## Как собрать archive.py

В рабочей копии открой `archive.py`.

### Подготовь контрольный размер и SHA-256

Цикл digest читает до пустого блока. Он увеличивает размер на длину действительно прочитанной порции
и обновляет одно хеш-состояние. Конкатенация отдельных дайджестов дала бы другое значение.

```python
"""Загрузка оригинала и восстановление квитанции. Запускай в рабочей папке опыта."""
import argparse
import hashlib
from http.client import HTTPConnection
import os
from pathlib import Path
import sqlite3
from urllib.parse import quote, urlsplit

def digest(stream):
    h = hashlib.sha256()
    size = 0
    for block in iter(lambda: stream.read(65536), b""):
        size += len(block)
        h.update(block)
    return size, h.hexdigest()
```

### Сохрани координаты ещё до обращения к объекту

Первый процесс связывает job с размером и хешем. Другой файл под тем же job обнаружится до PUT. Имя
ключа однозначно выводится из идентификатора задания.

```python
def upload(db, endpoint, job, path, stop):
    key = "/reports/" + quote(job, safe="")
    with path.open("rb") as src:
        size, expected = digest(src)
    with db:
        db.execute("INSERT OR IGNORE INTO uploads VALUES(?,?,?, 'pending')", (job, size, expected))
    saved = db.execute("SELECT size,sha FROM uploads WHERE job=?", (job,)).fetchone()
    if saved != (size, expected):
        raise ValueError("другой оригинал для существующего задания")
```

### Разбери ответы HEAD

404 на ключе в уже созданном бакете разрешает загрузить. Для остальных неуспешных статусов заверши попытку с ошибкой. Иначе временный отказ сервиса станет ошибочным разрешением начать новый импорт.

```python
conn = HTTPConnection(endpoint.hostname, endpoint.port, timeout=10)
    try:
        conn.request("HEAD", key)
        head = conn.getresponse()
        head.read()
        if head.status == 404:
            with path.open("rb") as src:
                conn.request("PUT", key, src, {"Content-Length": str(size)})
                result = conn.getresponse()
                result.read()
                if result.status != 200:
                    raise RuntimeError(f"PUT {result.status}")
        elif head.status != 200:
            raise RuntimeError(f"HEAD {head.status}")
```

### Проверь именно сохранённые байты

Контрольная остановка находится после PUT и до UPDATE. Построй таблицу из состояний до и после этой
строчки. При возобновлении GET читает содержимое по тому же ключу, а готовность меняется только
после сравнения.

```python
if stop:
            raise SystemExit("объект записан, квитанция pending")
        conn.request("GET", key)
        result = conn.getresponse()
        if result.status != 200 or digest(result) != saved:
            raise ValueError("содержимое объекта расходится с квитанцией")
        with db:
            db.execute("UPDATE uploads SET status='ready' WHERE job=?", (job,))
        print(job, size, "ready")
    finally:
        conn.close()
```

### Запусти восстановитель как отдельный процесс

Каждая команда заново открывает БД. Если исходящая операция успела завершиться, новый процесс узнаёт
это по объекту и квитанции, без переменных прежнего процесса.

```python
if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("job")
    parser.add_argument("file", type=Path)
    parser.add_argument("--stop-after-put", action="store_true")
    args = parser.parse_args()
    with sqlite3.connect("archive.db") as db:
        db.execute("CREATE TABLE IF NOT EXISTS uploads(job TEXT PRIMARY KEY,size INTEGER,sha TEXT,status TEXT)")
        upload(db, urlsplit(os.environ["S3_ENDPOINT"]), args.job, args.file, args.stop_after_put)
```

## Повреди копию того же размера и восстанови её

Используй только отдельный ключ audit-14 в том же учебном бакете. Эту копию можно перезаписывать в эксперименте. Начни с новой заявки и байтов J30.

### Сверь три независимых источника

Сохрани object_control.py рядом с загрузчиком. Программа отдельно читает оригинал на диске, квитанцию из SQL и байты с HTTP. Вычисление ожидаемого значения из скачанной копии скрыло бы дефект.

```python
import argparse
import hashlib
from pathlib import Path
import sqlite3
import os
import urllib.request
import urllib.parse

parser = argparse.ArgumentParser()
parser.add_argument("job")
parser.add_argument("file", type=Path)
args = parser.parse_args()
key = urllib.parse.quote(args.job, safe="")
url = os.environ["S3_ENDPOINT"] + "/reports/" + key
with sqlite3.connect("archive.db") as db:
    row = db.execute("SELECT status,size,sha FROM uploads WHERE job=?", (args.job,)).fetchone()
if row is None:
    raise SystemExit("нет заявки")
status, size, expected = row
with urllib.request.urlopen(url, timeout=10) as response:
    h = hashlib.sha256()
    count = 0
    while block := response.read(65536):
        h.update(block)
        count += len(block)
with args.file.open("rb") as original:
    source = hashlib.sha256()
    for block in iter(lambda: original.read(65536), b""):
        source.update(block)
print("состояние", status, "байт", count, "ожидалось", size)
match = source.hexdigest() == expected == h.hexdigest()
print("совпали три отпечатка", match)
if count != size or not match:
    raise SystemExit(1)
```

### Остановись после PUT

Вызов со stop завершается ненулевым кодом. Проверь байты до восстановления квитанции.

```sh
python3 archive.py audit-14 report.csv --stop-after-put
python3 object_control.py audit-14 report.csv
```

```text
объект записан, квитанция pending
состояние pending байт 53 ожидалось 53
совпали три отпечатка True
```

### Подмени один байт в учебной копии

Поменяй 135 на 136. Оригинальный report.csv оставь на диске. HEAD по этому ключу продолжит показывать тот же размер.

```sh
python3 - <<'PY'
from pathlib import Path
p = Path('report.csv').read_bytes()
assert b'135' in p
Path('one-byte.csv').write_bytes(p.replace(b'135', b'136', 1))
PY
curl -fsS -X PUT --data-binary @one-byte.csv "$S3_ENDPOINT/reports/audit-14"
python3 object_control.py audit-14 report.csv
python3 archive.py audit-14 report.csv
```

```text
состояние pending байт 53 ожидалось 53
совпали три отпечатка False
ValueError: содержимое объекта расходится с квитанцией
```

### Восстанови из проверенного оригинала

Квитанция всё ещё pending. После возврата исходных байтов вызови восстановление той же заявки и прочитай объект ещё раз.

```sh
curl -fsS -X PUT --data-binary @report.csv "$S3_ENDPOINT/reports/audit-14"
python3 archive.py audit-14 report.csv
python3 object_control.py audit-14 report.csv
```

```text
audit-14 53 ready
состояние ready байт 53 ожидалось 53
совпали три отпечатка True
```

## Go-клиент и docker compose для S3

Тот же контракт загрузки (`HEAD → условный PUT → проверка SHA-256 по GET → ready`) реализован на чистом Go в [Go-стенд](пример/go) ([archive.go](пример/go/archive.go), [archive_test.go](пример/go/archive_test.go), [compose.yaml](пример/go/compose.yaml)). В рабочем сервисе поверх этого же S3-совместимого HTTP API обычно подключают `github.com/aws/aws-sdk-go-v2/service/s3`, а здесь транспорт подменяется в памяти без внешнего брокера или запускается против `docker compose up -d`:

```sh
cd пример/go
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestS3CrashRecoveryAndTamperDetection
    archive_test.go:99: verified: puts=1 status=ready size=24
--- PASS: TestS3CrashRecoveryAndTamperDetection (0.00s)
PASS
ok  	example.com/s3archive	1.304s
```

## Что получилось

У готового оригинала есть одна квитанция и проверенная последовательность байтов. Если уже учтены
операции из отчёта, повторное открытие оригинала использует ключ операции из M07.

## Навигация

[← M22 · time.Ticker и graceful shutdown](../M22-ticker-и-graceful-shutdown/01-Теория%20(time.Ticker%20и%20graceful%20shutdown).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Объектное%20хранилище%20и%20S3%20API).md)

Смежные уроки — [M16 · SQL под нагрузкой](../M16-sql-под-нагрузкой/01-Теория%20(SQL%20под%20нагрузкой).md).
