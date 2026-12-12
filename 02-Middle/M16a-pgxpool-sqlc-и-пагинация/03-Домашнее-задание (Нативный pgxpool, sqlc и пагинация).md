---
уровень: "Middle"
урок: "M16a"
тема: "Нативный pgxpool, sqlc и пагинация"
тип: "Домашнее задание"
проект: инвестпортфель
aliases:
  - "M16a Домашнее задание — Нативный pgxpool, sqlc и пагинация"
tags:
  - "курс/middle"
  - "материал/домашнее-задание"
  - "тема/хранение"
---

# M16a. Нативный pgxpool, sqlc и пагинация · Домашнее задание

[Middle](../README.md) · [Теория](01-Теория%20(Нативный%20pgxpool,%20sqlc%20и%20пагинация).md) → [Практика](02-Практика%20(Нативный%20pgxpool,%20sqlc%20и%20пагинация).md) → **Домашнее задание**

## Как это связано с практикой

| В маркетплейсе | В инвестпортфеле |
|---|---|
| Заказы отсортированы по `(created_at DESC, id DESC)` | Операции портфеля отсортированы по `(executed_at DESC, id DESC)` |
| Разбор `23505` при повторе заказа и `40P01` при гонке | Разбор `23505` по уникальному ключу операции брокера `(broker_id, external_op_id)` и `40001` на `Repeatable Read` |
| `pgx.Batch` для загрузки пяти позиций | `pgx.Batch` для записи 10 строк отчёта за один сетевой цикл |

## Инвестпортфель · самостоятельная задача

Перенеси нативный пул `pgxpool`, разбор кодов `SQLSTATE` и keyset-пагинацию на журнал операций в `investor/labs/m16a`.

1. Настрой `pgxpool.Config` с явными `MaxConns`, `MinConns`, `HealthCheckPeriod` и классифицируй ошибки PostgreSQL: `23505` (повторный импорт операции брокера), `23503` (ссылка на неизвестный счёт портфеля) и `40001` (конфликт сериализации).
2. Опиши SQL-запрос постраничного чтения операций одного счёта в `queries.sql` с условием `(executed_at, id) < ($2, $3)` и составным индексом `(account_id, executed_at DESC, id DESC)`.
3. Напиши пакетную запись 10 операций через `pgx.Batch` и докажи модульным тестом, что после отдачи первой страницы из двух записей вставка новой операции с более поздним временем не приводит ни к дубликату, ни к потере записи с совпадающим `executed_at`.

<details>
<summary>Разбор решения</summary>

1. Создай таблицу операций с внешним ключом на счёт, уникальным ограничением `(broker_id, external_op_id)` и индексом `(account_id, executed_at DESC, id DESC)`.
2. Для функции разбора `SQLSTATE` добавь ветку `case "23503":` (неизвестный счёт) к разбору `*pgconn.PgError`, сохраняя цепочку через `%w`.
3. В тесте ленты операций задай две записи на одну и ту же дату/секунду (например, покупку `ALFA` и комиссию брокера `id=4` и `id=3`), сними первую страницу, вставь свежую операцию `id=6` и проверь, что вторая страница возвращает строго `[3, 2]`, а повреждённый Base64-курсор возвращает ошибку `ErrBadCursor`.
4. При наличии запущенного PostgreSQL 17 из `compose.yaml` проверь отправку `pgx.Batch` из 10 операций внутри `tx.SendBatch(ctx, batch)` и убедись, что ошибка в десятой строке откатывает весь пакет целиком.

</details>

## Критерии приёмки

1. Конфигурация пула задаёт ограничения соединений (`MaxConns` и `MinConns`) и время жизни без значения по умолчанию «без лимита».
2. Классификатор ошибок разбирает `*pgconn.PgError` по кодам `23505`, `23503` и `40001`/`40P01` даже при многослойном оборачивании `%w`.
3. Keyset-пагинация включает tie-breaker `id` и URL-safe Base64 курсор, а тест проверяет одновременную вставку новой операции и две операции с одинаковым `executed_at`.
4. Пакетная запись 10 операций собирается в один `pgx.Batch` и в транзакции не оставляет частичных записей при ошибке последней строки.
5. `go vet ./...` и `go test -race -count=1 ./...` проходят без предупреждений и гонок.

### Образец теста для ленты операций

```go
func TestInvestorOperationsKeysetAndBatch(t *testing.T) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	ops := []Operation{
		{ID: 5, Ticker: "ALFA", AmountKopecks: -110000, ExecutedAt: base.Add(4 * time.Second)},
		{ID: 4, Ticker: "ALFA", AmountKopecks: -50, ExecutedAt: base.Add(3 * time.Second)},
		{ID: 3, Ticker: "BETA", AmountKopecks: -80000, ExecutedAt: base.Add(3 * time.Second)},
		{ID: 2, Ticker: "BETA", AmountKopecks: -40, ExecutedAt: base.Add(2 * time.Second)},
		{ID: 1, Ticker: "CASH", AmountKopecks: 200000, ExecutedAt: base.Add(1 * time.Second)},
	}
	page1, next1 := PageOps(ops, nil, 2)
	withNew := append([]Operation{{ID: 6, Ticker: "DIV", AmountKopecks: 1200, ExecutedAt: base.Add(5 * time.Second)}}, ops...)
	cur, err := DecodeCursor(next1)
	if err != nil {
		t.Fatal(err)
	}
	page2, _ := PageOps(withNew, &cur, 2)
	if len(page1) != 2 || len(page2) != 2 || page2[0].ID != 3 || page2[1].ID != 2 {
		t.Fatalf("unexpected pages: p1=%+v p2=%+v", page1, page2)
	}
}
```

```text
=== RUN   TestInvestorOperationsKeysetAndBatch
--- PASS: TestInvestorOperationsKeysetAndBatch (0.00s)
=== RUN   TestInvestorBatchTenRowsAtomic
    ops_test.go:48: verified: batch=10 rollback_count=0
--- PASS: TestInvestorBatchTenRowsAtomic (0.00s)
```

Если 10-я строка пакета нарушает ограничение внешнего ключа `23503`, откат `tx.Rollback(ctx)` возвращает число операций к прежнему состоянию:

```text
rollback_count=0 sqlstate=23503
```

### Схема и индекс для инвестпортфеля

Подготовь миграцию таблицы операций и проверь её на пустой базе PostgreSQL 17:

```sql
CREATE TABLE portfolio_operations (
    id              BIGSERIAL PRIMARY KEY,
    account_id      BIGINT NOT NULL REFERENCES accounts(id),
    broker_id       TEXT NOT NULL,
    external_op_id  TEXT NOT NULL,
    ticker          TEXT NOT NULL,
    amount_kopecks  BIGINT NOT NULL,
    executed_at     TIMESTAMPTZ NOT NULL,
    UNIQUE (broker_id, external_op_id)
);

CREATE INDEX idx_portfolio_ops_keyset
    ON portfolio_operations (account_id, executed_at DESC, id DESC);
```

Опиши соответствующие запросы в `queries.sql` для `sqlc`:

```sql
-- name: ListAccountOperations :many
SELECT id, ticker, amount_kopecks, executed_at
FROM portfolio_operations
WHERE account_id = $1
  AND (executed_at, id) < ($2, $3)
ORDER BY executed_at DESC, id DESC
LIMIT $4;
```

### Пошаговый чеклист самопроверки

- [ ] `BuildPoolConfig` явно ограничивает `MaxConns`, `MinConns`, `MaxConnLifetime` и `HealthCheckPeriod`.
- [ ] `ClassifyPGError` различает `23505` (повторный импорт), `23503` (несуществующий счёт) и `40001`/`40P01` (повторяемый конфликт).
- [ ] Курсор кодируется в Base64, включает оба поля `(executed_at, id)` и не допускает выпадения или дублирования строк при одновременной вставке.
- [ ] Пакет `pgx.Batch` из 10 строк выполняется внутри транзакции `tx.SendBatch(ctx, batch)` и откатывается целиком при ошибке в 10-й строке.
- [ ] Оба теста и `go vet ./...` проходят с `-race`.

## Вопросы

**1. Почему для операций одного счёта в индекс ставят `account_id` первым столбцом перед `(executed_at DESC, id DESC)`?**

<details>
<summary>Ответ</summary>

Потому что запрос сначала сужает выборку условием равенства `account_id = $1`, а уже внутри одного счёта читает отсортированный хвост истории. При таком порядке колонок PostgreSQL сразу находит нужный диапазон и не сканирует операции чужих портфелей.

</details>

**2. Что произойдёт, если в таблице операций `broker_id` допускает дубль по `external_op_id` только в одной валюте, и брокер пришлёт строку повторно?**

<details>
<summary>Ответ</summary>

Повтор нарушит уникальное ограничение, PostgreSQL вернёт `pgconn.PgError` с `Code == "23505"`. Обработчик импорта должен перехватить этот код, сверить сумму с уже записанной операцией и либо подтвердить идемпотентный повтор, либо остановить пакет как конфликт данных.

</details>

**3. Зачем для проверки последней страницы передавать в SQL `LIMIT N + 1` вместо `LIMIT N`?**

<details>
<summary>Ответ</summary>

Дополнительная строка сразу показывает, есть ли продолжение (`has_more`), без выполнения второго запроса `SELECT COUNT(*)`, который на большом журнале операций стоит дорого и всё равно успеет устареть к следующему запросу.

</details>

**4. Чем `pool.SendBatch(ctx, batch)` отличается от `tx.SendBatch(ctx, batch)` при загрузке 10 строк отчёта?**

<details>
<summary>Ответ</summary>

Без явной транзакции каждая команда пакета фиксируется отдельно: сбой десятой строки оставит первые девять записанными. Отправка через `tx.SendBatch` удерживает весь пакет в одной транзакции, и откат убирает все десять строк целиком.

</details>

**5. Как `sqlc` помогает при переименовании колонки `executed_at` в миграции?**

<details>
<summary>Ответ</summary>

После изменения схемы `sqlc generate` сразу укажет на все SQL-запросы, где осталось старое имя столбца, а компилятор Go подсветит поля структур до запуска сервисов.

</details>

**6. Почему при `OFFSET 10` и вставке новой операции клиент видит дубликат на второй странице?**

<details>
<summary>Ответ</summary>

Смещение считается заново от текущего начала отсортированного списка: новая запись сдвигает все старые позиции на единицу вниз, и последняя строка первой страницы попадает в выборку второй.

</details>

**7. Зачем при возврате ошибки клиенту API заменять сырой текст `*pgconn.PgError` на прикладную ошибку?**

<details>
<summary>Ответ</summary>

Внутренние имена таблиц и ограничений PostgreSQL не принадлежат внешнему контракту API и раскрывают детали схемы. Клиенту отдают согласованный код ошибки и HTTP-статус (`409`, `422`, `503`), а детали `ConstraintName` и `SQLSTATE` пишут только в серверный лог.

</details>

## Навигация

[← M16 · SQL под нагрузкой](../M16-sql-под-нагрузкой/01-Теория%20(SQL%20под%20нагрузкой).md) · [Далее · M17 · Устройство среза, словаря, строки и интерфейса](../M17-устройство-значений-go/01-Теория%20(Устройство%20среза,%20словаря,%20строки%20и%20интерфейса).md)

Смежные уроки — [M17 · Устройство среза, словаря, строки и интерфейса](../M17-устройство-значений-go/01-Теория%20(Устройство%20среза,%20словаря,%20строки%20и%20интерфейса).md) · [M36 · Обзор экосистемных библиотек](../M36-обзор-экосистемных-библиотек/01-Теория%20(Обзор%20экосистемных%20библиотек).md).
