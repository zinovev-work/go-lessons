---
уровень: "Middle"
урок: "M16a"
тема: "Нативный pgxpool, sqlc и пагинация"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M16a Практика — Нативный pgxpool, sqlc и пагинация"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/хранение"
---

# M16a. Нативный pgxpool, sqlc и пагинация · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Нативный%20pgxpool,%20sqlc%20и%20пагинация).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Нативный%20pgxpool,%20sqlc%20и%20пагинация).md)

## Что делаем

1. Настрой `pgxpool` с `MaxConns=16` и `MinConns=2`, разбери ошибки `23505` и `40P01` через `pgconn.PgError`.
2. Подготовь `pgx.Batch` для пакетной вставки заказов и описание запросов в `sqlc.yaml` и `queries.sql`.
3. На пяти заказах маркетплейса проверь keyset-пагинацию при вставке новой записи: вторая страница должна вернуть ID `3` и `2` без дубликата.

## Контрольный прогон

Открой [пример модуля](пример). В одном запуске `go test -race` проверяются четыре вещи: параметры пула `pgxpool.Config`, классификация кодов PostgreSQL `23505` (`unique_violation`) и `40P01` (`deadlock_detected`), сборка пакета `pgx.Batch` из 5 заказов и выдача второй страницы по курсору после конкурентной вставки 6-го заказа в начало списка. Для проверки на живой БД PostgreSQL 17 в той же папке лежит [compose.yaml](пример/compose.yaml).

## Шаг 1. Подготавливаем рабочий модуль магазина

Скопируй файлы из [примера](пример) в `marketplace/labs/m16a` или запусти проверку прямо из папки примера. Посмотри на зависимости и конфигурацию генерации `sqlc`:

```yaml
version: "2"
sql:
  - engine: "postgresql"
    queries: "queries.sql"
    schema: "schema.sql"
    gen:
      go:
        package: "pgxstore"
        out: "."
        sql_package: "pgx/v5"
```

```sql
-- name: ListOrdersPage :many
SELECT id, sku, price_kopecks, created_at
FROM orders
WHERE (created_at, id) < ($1, $2)
ORDER BY created_at DESC, id DESC
LIMIT $3;

-- name: InsertOrderBatch :batchexec
INSERT INTO orders (id, sku, price_kopecks, created_at)
VALUES ($1, $2, $3, $4);
```

- Секция `sql_package: "pgx/v5"` указывает `sqlc` генерировать код прямо под нативный пул `pgxpool.Pool` и `pgx.Batch`, минуя обёртку `database/sql`.
- Аннотация `:batchexec` создаёт пакетный метод записи с закрытием `BatchResults` и пошаговой проверкой ошибок.
- Для ключа сортировки `(created_at DESC, id DESC)` в схеме таблицы нужен составной индекс `CREATE INDEX orders_created_id_idx ON orders (created_at DESC, id DESC)`.

## Шаг 2. Разбираем конфигурацию пула и коды PostgreSQL

Открой [реализацию](пример/store.go) и проследи две функции — подготовку конфигурации пула и классификацию ошибок БД:

```go
func BuildPoolConfig(dsn string, maxConns, minConns int32) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	return cfg, nil
}

func ClassifyPGError(err error) error {
	if err == nil {
		return nil
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case "23505": // unique_violation
			return fmt.Errorf("%s: %w", pgErr.ConstraintName, ErrDuplicate)
		case "40P01", "40001": // deadlock_detected, serialization_failure
			return fmt.Errorf("%s: %w", pgErr.Code, ErrRetryable)
		}
	}
	return err
}
```

Проверь это на тесте `TestPoolConfigAndPGErrorClassification`:

```sh
cd пример
go test -race -v -run '^TestPoolConfigAndPGErrorClassification$' .
```

```text
=== RUN   TestPoolConfigAndPGErrorClassification
--- PASS: TestPoolConfigAndPGErrorClassification (0.00s)
PASS
```

За счёт `errors.AsType[*pgconn.PgError]` вызывающий HTTP-обработчик отличит дубль ключа (`409 Conflict`) от взаимной блокировки (`40P01`, повтор транзакции), даже если ошибка по пути прошла через несколько слоёв и обёрток `%w`.

## Шаг 3. Сравниваем OFFSET и keyset при вставке нового заказа

Пусть в магазине уже есть пять заказов, отсортированных от свежих к старым:

| ID | Артикул | Цена, коп. | Время `created_at` | Пояснение |
|---:|---|---:|---|---|
| `5` | `E` | `500` | `+4s` | Первая строка на странице 1 |
| `4` | `D` | `400` | `+3s` | Вторая строка на странице 1; время совпадает с `3` |
| `3` | `C` | `300` | `+3s` | Первая строка на странице 2 (разделяется по `id`) |
| `2` | `B` | `200` | `+2s` | Вторая строка на странице 2 |
| `1` | `A` | `100` | `+1s` | Остаётся на третью страницу |

После выдачи первой страницы `[5, 4]` на витрину поступает новый заказ с `ID = 6` (`+5s`). Посмотри, что случилось бы при `OFFSET 2` и что делает keyset-курсор:

```text
OFFSET 2  -> после вставки ID=6 первые две строки [6, 5], третья и четвёртая -> [4, 3] (дубликат ID=4!)
Keyset    -> условие (created_at, id) < (+3s, 4) сразу даёт [3, 2]
```

В коде [store.go](пример/store.go) это реализовано через `EncodeCursor` / `DecodeCursor` и `KeysetPage`:

```go
func EncodeCursor(c Cursor) string {
	raw := fmt.Sprintf("%d:%d", c.CreatedAt.UTC().UnixNano(), c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func KeysetPage(all []OrderRow, cur *Cursor, limit int) (items []OrderRow, nextCursor string) {
	if limit <= 0 {
		return nil, ""
	}
	for _, r := range all {
		if cur != nil {
			if r.CreatedAt.After(cur.CreatedAt) {
				continue
			}
			if r.CreatedAt.Equal(cur.CreatedAt) && r.ID >= cur.ID {
				continue
			}
		}
		items = append(items, r)
		if len(items) == limit {
			break
		}
	}
	if len(items) == limit {
		last := items[len(items)-1]
		nextCursor = EncodeCursor(Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	return items, nextCursor
}
```

Запусти оба теста и `go vet` целиком:

```sh
cd пример
go vet ./... && go test -race -v -count=1 ./...
```

```text
=== RUN   TestPoolConfigAndPGErrorClassification
--- PASS: TestPoolConfigAndPGErrorClassification (0.00s)
=== RUN   TestKeysetStableUnderConcurrentInsertsAndBatch
    store_test.go:72: verified: page1=[5,4] page2=[3,2] batch=5
--- PASS: TestKeysetStableUnderConcurrentInsertsAndBatch (0.00s)
PASS
ok  	example.com/pgxstore	1.276s
```

## Шаг 4. Ломаем разрешение равенства курсора и проверяем реакцию теста

В [store.go](пример/store.go) временно замени строку:

```go
if r.CreatedAt.Equal(cur.CreatedAt) && r.ID >= cur.ID {
```

на условие, которое всегда пропускает все записи с равным временем (`if r.CreatedAt.Equal(cur.CreatedAt) {`), или, наоборот, убери сравнение `id`. Повтори запуск:

```sh
go test -v -run '^TestKeysetStableUnderConcurrentInsertsAndBatch$' .
```

```text
=== RUN   TestKeysetStableUnderConcurrentInsertsAndBatch
    store_test.go:64: unexpected page2 after concurrent insert: [{ID:2 ...} {ID:1 ...}]
--- FAIL: TestKeysetStableUnderConcurrentInsertsAndBatch (0.00s)
```

Заказ `ID = 3`, созданный в ту же секунду `+3s`, что и `ID = 4`, бесследно выпал из выдачи! Верни исходную строку `r.CreatedAt.Equal(cur.CreatedAt) && r.ID >= cur.ID` и повторно прогони `go test -race -count=1 ./...`.

## Шаг 5. Запускаем схему и пакет запросов на PostgreSQL 17

Если хочешь прогнать реальный `EXPLAIN (ANALYZE, BUFFERS)` и `sqlc generate` на PostgreSQL 17:

```sh
cd пример
docker compose up -d
```

Примени индекс `CREATE INDEX orders_created_id_idx ON orders (created_at DESC, id DESC)`, вставь 10 000 заказов через `generate_series` и сравни число прочитанных буферов для `OFFSET 9000` и keyset-условия `WHERE (created_at, id) < ($1, $2)`.

## Шаг 6. Проверяем полный чеклист сгенерированного и ручного кода

Чтобы увидеть, как `sqlc` и нативный `pgxpool` работают в реальном обработчике HTTP-списка заказов, разберём типичный поток запроса сверху вниз:

```go
func handleOrdersPage(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var cur Cursor
		if token := r.URL.Query().Get("cursor"); token != "" {
			var err error
			cur, err = DecodeCursor(token)
			if err != nil {
				http.Error(w, "некорректный курсор", http.StatusBadRequest)
				return
			}
		} else {
			// На первой странице ставим верхнюю границу времени и ID.
			cur = Cursor{CreatedAt: time.Now().UTC().Add(time.Second), ID: math.MaxInt64}
		}
		rows, err := pool.Query(r.Context(),
			"SELECT id, sku, price_kopecks, created_at FROM orders WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT $3",
			cur.CreatedAt, cur.ID, 21,
		)
		if err != nil {
			http.Error(w, "каталог недоступен", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		// Собираем до 20 элементов; 21-й элемент означает наличие следующей страницы.
		_ = rows
	}
}
```

Проверь три ключевых детали этого обработчика:
- при передаче битого `cursor` сервер возвращает `400 Bad Request` ещё до обращения к пулу соединений;
- запрос просит `limit + 1` строк (здесь 21), чтобы точно знать о существовании следующей страницы без `SELECT COUNT(*)`;
- `defer rows.Close()` гарантированно возвращает соединение обратно в `pgxpool` даже при обрыве клиентского запроса по `r.Context().Done()`.

После проверки в PostgreSQL останови учебный стенд:

```sh
docker compose down -v
```

## Что получилось

1. Параметры `pgxpool` настроены (`MaxConns=16`, `MinConns=2`), а ошибки `23505` и `40P01` переводятся в типизированные ошибки приложения через `pgconn.PgError`.
2. Описан контракт `sqlc.yaml` + `queries.sql` для генерации типобезопасного слоя под `pgx/v5` и собран пакет `pgx.Batch`.
3. Доказано тестом, что keyset-пагинация по `(created_at DESC, id DESC)` выдерживает вставку нового заказа на первую страницу и сохраняет одинаковые временные метки (`ID = 4` и `ID = 3`).

## Навигация

[← M16 · SQL под нагрузкой](../M16-sql-под-нагрузкой/01-Теория%20(SQL%20под%20нагрузкой).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Нативный%20pgxpool,%20sqlc%20и%20пагинация).md)

Смежные уроки — [M17 · Устройство среза, словаря, строки и интерфейса](../M17-устройство-значений-go/01-Теория%20(Устройство%20среза,%20словаря,%20строки%20и%20интерфейса).md) · [M36 · Обзор экосистемных библиотек](../M36-обзор-экосистемных-библиотек/01-Теория%20(Обзор%20экосистемных%20библиотек).md).
