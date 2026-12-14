---
уровень: "Middle"
урок: "M04"
тема: "Документная модель и PostgreSQL JSONB"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M04 Практика — Документная модель и PostgreSQL JSONB"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/хранение"
---

# M04. Документная модель и PostgreSQL JSONB · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Документная%20модель%20и%20PostgreSQL%20JSONB).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Документная%20модель%20и%20PostgreSQL%20JSONB).md)

## Что делаем

Покупатель выбрал размер M. Для футболки мы знаем, подходит ли она, а что делать с книгой и с футболкой, у которой продавец забыл указать размер? В результатах поиска обе могут отсутствовать. Но в отчёте о незаполненных карточках нас интересует только вторая. Посмотрим, какую часть этого решения берёт на себя запрос.

1. Создай products(sku text primary key, attrs jsonb).
2. Добавь книгу с автором и футболку с размером M.
3. Запрос WHERE attrs->>'size'='M' должен вернуть только футболку.
4. Добавь товар без size и запиши политику для пропуска и неизвестного размера.

## Контрольный прогон

Выполни SELECT sku, attrs->>'size' AS size FROM products. Затем проверь WHERE attrs ? 'size' для
наличия ключа. Для JSON null отдельно сравни attrs->'size' с 'null'::jsonb. Результат сравни на трёх
карточках: M, явный null и отсутствующий ключ.

## Проверка на PostgreSQL

Оставь общие поля карточки в колонках. В JSONB помести свойства, которые меняются вместе с
карточкой. Поиск футболки и список незаполненных карточек отвечают на разные вопросы. Из корня
marketplace создай `labs/m04` и сохрани в нём `check.sql`.

```sql
CREATE TEMP TABLE cards(sku text PRIMARY KEY, attrs jsonb NOT NULL CHECK(jsonb_typeof(attrs)='object'));
INSERT INTO cards VALUES ('BOOK','{"author":"Усачёв"}'),('SHIRT','{"size":"M"}'),('NEW','{"size":null}');
SELECT sku, attrs ? 'size' AS has_key, jsonb_typeof(attrs->'size') AS kind
FROM cards ORDER BY sku;
SELECT sku FROM cards WHERE attrs->>'size'='M';
SELECT sku FROM cards WHERE attrs->>'size' IS NULL ORDER BY sku;
```

```sh
docker exec -i shop-j25 psql -XqAt -v ON_ERROR_STOP=1 -U shop -d shop < labs/m04/check.sql
```

Контрольные строки одного прогона.

```text
BOOK|f|
NEW|t|null
SHIRT|t|string
SHIRT
BOOK
NEW
```

Убери проверку существования ключа и сравни `attrs->>'size' IS NULL` для BOOK и NEW. Обе карточки
попадают в результат. Верни `?` и `jsonb_typeof`, чтобы редактор мог отличить незаполненную форму
от ответа «неизвестно».

## Преврати разовый фильтр в проверяемый контракт карточки

Из marketplace/labs/m04 сохрани следующие шаги в audit.sql. Работай в новом соединении: таблицы временные. Проверяй промежуточные ответы между изменениями. Этот опыт добавляет ещё одну футболку и позволяет заметить ошибку даже при непустом результате фильтра.

### Подай четыре карточки

```sql
CREATE TEMP TABLE products (
    sku text PRIMARY KEY,
    category text NOT NULL,
    attrs jsonb NOT NULL CHECK (jsonb_typeof(attrs)='object')
);
INSERT INTO products VALUES
    ('BOOK','book','{"author":"Барто"}'),
    ('BLUE','shirt','{"size":"M","color":"blue"}'),
    ('GREEN','shirt','{"size":null,"color":"green"}'),
    ('WHITE','shirt','{"color":"white"}');
SELECT category, count(*) FROM products GROUP BY category ORDER BY category;
```

```text
book|1
shirt|3
```

Три строки относятся к одной категории. Значит, общая категория сама по себе ничего не обещает о заполнении размера. По данным каталога пока можно предложить выбор ровно одного известного размера.

### Назови причину каждой пустой ячейки

```sql
CREATE TEMP VIEW sizes AS
SELECT sku, attrs->>'size' AS size,
       CASE
           WHEN category<>'shirt' THEN 'не применяется'
           WHEN NOT attrs ? 'size' THEN 'не прислан'
           WHEN attrs->'size'='null'::jsonb THEN 'неизвестен'
           WHEN jsonb_typeof(attrs->'size')<>'string' THEN 'ошибка типа'
           ELSE 'указан'
       END AS status
FROM products;
SELECT sku,coalesce(size,'—'),status FROM sizes ORDER BY sku;
```

```text
BLUE|M|указан
BOOK|—|не применяется
GREEN|—|неизвестен
WHITE|—|не прислан
```

Сначала проверяется применимость атрибута. Для футболки дальше проверяются присутствие ключа, явный null и тип. Если сразу применить COALESCE к извлечённому тексту, три причины попадут в одну категорию.

### Раздели поиск для покупателя и список на исправление

```sql
SELECT sku FROM sizes
WHERE status='указан' AND size='M'
ORDER BY sku;
SELECT sku,status FROM sizes
WHERE status IN ('не прислан','неизвестен','ошибка типа')
ORDER BY sku;
```

```text
BLUE
GREEN|неизвестен
WHITE|не прислан
```

В фильтре размера покупатель видит BLUE. Список продавца возвращает две другие футболки с различными причинами. Запиши оба ожидаемых результата, прежде чем исправлять GREEN.

### Воспроизведи ошибку типа

```sql
UPDATE products SET attrs=jsonb_set(attrs,'{size}','42'::jsonb)
WHERE sku='GREEN';
SELECT sku,attrs->>'size',jsonb_typeof(attrs->'size')
FROM products WHERE sku='GREEN';
SELECT sku,status FROM sizes WHERE sku='GREEN';
```

```text
GREEN|42|number
GREEN|ошибка типа
```

Простая проверка извлечённого текста на непустоту приняла бы число 42. Здесь статус «ошибка типа» сохранился, хотя на экране значение выглядит вполне читаемым.

### Внеси правку без потери остальных свойств

```sql
UPDATE products SET attrs=jsonb_set(attrs,'{size}','"M"'::jsonb)
WHERE sku='GREEN';
SELECT sku,attrs->>'color' FROM products
WHERE attrs @> '{"size":"M"}'::jsonb
ORDER BY sku;
```

```text
BLUE|blue
GREEN|green
```

Проверь, что цвет green пережил обновление. Присваивание нового целого документа вместо изменения одного ключа могло бы убрать цвет; короткий фильтр только по размеру этого не заметит.

### Проверь спорный документ в транзакции

```sql
BEGIN;
UPDATE products SET attrs='{"size":"M"}' WHERE sku='GREEN';
SELECT attrs ? 'color' FROM products WHERE sku='GREEN';
ROLLBACK;
SELECT attrs ? 'color' FROM products WHERE sku='GREEN';
```

```text
f
t
```

Первый результат показывает потерю свойства при полной замене. Второй подтверждает откат. Эти два запроса образуют регрессионную проверку для будущей формы редактирования карточки.

### Сверь полноту каталога

```sql
SELECT count(*) AS cards,
       count(*) FILTER (WHERE status='указан') AS sized,
       count(*) FILTER (WHERE status='не прислан') AS missing,
       count(*) FILTER (WHERE status='не применяется') AS other
FROM sizes;
SELECT sku,size FROM sizes WHERE status='указан' ORDER BY sku;
```

```text
4|2|1|1
BLUE|M
GREEN|M
```

После исправления 2+1+1 покрывает все 4 карточки. Список ID проверяет, что подходящими стали именно две футболки. Итоги по категориям не заметили бы перестановку SKU.

### Добавь границу на будущую запись

```sql
ALTER TABLE products ADD CHECK (
    NOT attrs ? 'size' OR
    jsonb_typeof(attrs->'size') IN ('string','null')
);
SELECT convalidated FROM pg_constraint
WHERE conrelid='pg_temp.products'::regclass
  AND pg_get_constraintdef(oid) LIKE '%size%';
```

```text
t
```

Ограничение проверило существующие данные. Повтори отдельным запросом присваивание числа 42 и проверь отказ. Следом SELECT цвета и размера должен вернуть green и M. При старой строке с числом добавление ограничения само завершилось бы ошибкой.

## Два фильтра дают разные каталоги

Служба выдачи просит выделить товары с явным отказом в доставке. Предскажи результат для документа без такого поля.

### Проверь значения

```sql
WITH offers(id,doc) AS (
 VALUES ('A','{"delivery":false}'::jsonb),('B','{}'::jsonb),('C','{"delivery":true}'::jsonb)
)
SELECT id,doc ? 'delivery',doc @> '{"delivery":false}' FROM offers ORDER BY id;
```

```text
A|t|t
B|f|f
C|t|f
```

У B отсутствует принятое решение, у A сохранён явный отказ.

### Воспроизведи расхождение

```sql
WITH offers(id,doc) AS (
 VALUES ('A','{"delivery":false}'::jsonb),('B','{}'::jsonb),('C','{"delivery":true}'::jsonb)
)
SELECT id FROM offers WHERE NOT doc @> '{"delivery":true}' ORDER BY id;
```

```text
A
B
```

Отрицание захватило B. Для выдачи именно с отказом используй положительное вхождение false.

## Что получилось

Карточки BOOK и NEW различаются по наличию ключа, хотя у обеих текстовое извлечение размера даёт SQL
NULL.

## Навигация

[← M03 · Контракт файла и адаптеры](../M03-контракт-файла-и-адаптеры/01-Теория%20(Контракт%20файла%20и%20адаптеры).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Документная%20модель%20и%20PostgreSQL%20JSONB).md)

Смежные уроки — [M16 · SQL под нагрузкой](../M16-sql-под-нагрузкой/01-Теория%20(SQL%20под%20нагрузкой).md) · [M02 · Несколько портфелей, счетов и источников](../M02-несколько-портфелей-счетов-и-источников/01-Теория%20(Несколько%20портфелей,%20счетов%20и%20источников).md).
