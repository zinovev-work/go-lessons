---
уровень: "Middle"
урок: "M16"
тема: "SQL под нагрузкой"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M16 Практика — SQL под нагрузкой"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/хранение"
---

# M16. SQL под нагрузкой · Практика

[Middle](../README.md) · [Теория](01-Теория%20(SQL%20под%20нагрузкой).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(SQL%20под%20нагрузкой).md)

## Что делаем

Продавец открыл список последних заказов. Нас интересует, сколько работы делает PostgreSQL, чтобы показать первую страницу. Сначала запишем сами номера заказов. Даже если второй запрос окажется быстрее, надо убедиться, что это по-прежнему та же страница.

1. Заполни orders данными через generate_series(1,100000), продавец — остаток ID по модулю 100.
2. Сними EXPLAIN (ANALYZE,BUFFERS) для WHERE seller_id=7 ORDER BY id DESC LIMIT 50.
3. Добавь индекс (seller_id,id), выполни ANALYZE и повтори.
4. Сверь 50 ID и план.

## Контрольный прогон

Скопируй результаты EXPLAIN в отдельный файл, затем рассчитай, сколько строк было просмотрено на
одну возвращённую запись. Добавь перекошенное распределение и снова запусти ANALYZE. Сравни для
частого и редкого продавца отдельно.

## Проверка на PostgreSQL

Составной индекс должен дать ту же страницу из 50 заказов. Сначала зафиксируй результат запроса,
затем меняй способ доступа к данным. Из корня marketplace создай `labs/m16` и сохрани в нём
`check.sql`.

```sql
CREATE TEMP TABLE orders AS SELECT id,id%100 AS seller_id FROM generate_series(1,100000) AS id;
ANALYZE orders;
CREATE TEMP VIEW page AS SELECT id FROM orders WHERE seller_id=7 ORDER BY id DESC LIMIT 50;
CREATE TEMP TABLE expected AS SELECT * FROM page;
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM page;
CREATE INDEX orders_seller_id_idx ON orders(seller_id,id);
ANALYZE orders;
EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM page;
SELECT count(*),max(id),min(id) FROM page;
SELECT count(*) FROM ((TABLE expected EXCEPT ALL TABLE page) UNION ALL (TABLE page EXCEPT ALL TABLE expected)) AS difference;
```

```sh
docker exec -i shop-j25 psql -XqAt -v ON_ERROR_STOP=1 -U shop -d shop < labs/m16/check.sql
```

Контрольные строки одного прогона приведены без промежуточных узлов плана. Время и число буферов
зависят от прогрева.

```text
Rows Removed by Filter: 99000
50|99907|95007
0
```

Убери `ORDER BY` из определения страницы и повтори сравнение. `LIMIT 50` может по-прежнему вернуть
50 строк. При исходном плане верхняя граница и множество ID меняются. Верни сортировку и считай
разность в обе стороны.

## Сними план и проверь результат при неоднозначной сортировке

Создай второй файл page.sql в marketplace/labs/m16. В этом опыте у заказов продавца есть дни, внутри одного дня несколько заказов. Задача по-прежнему про последние записи, но теперь видна обязанность разрешать равенство дат.

### Подготовь подмножества с разным распределением

```sql
CREATE TEMP TABLE activity AS
SELECT i AS id,
       CASE WHEN i % 100=7 THEN 7 ELSE 1 END AS seller,
       DATE '2025-01-01' + (i / 1000) AS day
FROM generate_series(1,100000) AS i;
ANALYZE activity;
SELECT seller,count(*),count(DISTINCT day)
FROM activity GROUP BY seller ORDER BY seller;
```

```text
1|99000|101
7|1000|100
```

У большого продавца почти весь набор. Для редкого продавца всё ещё достаточно данных для страницы. Результат измерения относится к этому распределению, поэтому приложи к плану и эти два числа.

### Реши вручную задачу для верхних трёх ID

```sql
CREATE TEMP VIEW last3 AS
SELECT id,day FROM activity WHERE seller=7
ORDER BY day DESC,id DESC LIMIT 3;
SELECT * FROM last3;
```

```text
99907|2025-04-10
99807|2025-04-10
99707|2025-04-10
```

Последний подходящий ID не обязан равняться числу сгенерированных строк. Условие i % 100 = 7 даёт 99907, 99807, 99707. Все лежат в одном дне, поэтому сортировка только по day не определяет их взаимный порядок.

### Сохрани весь эталон до индекса

```sql
CREATE TEMP TABLE baseline AS
SELECT row_number() OVER (ORDER BY day DESC,id DESC) AS pos,id,day
FROM last3;
SELECT pos,id FROM baseline ORDER BY pos;
```

```text
1|99907
2|99807
3|99707
```

В эталоне есть явный номер позиции. Теперь перестановку страниц можно обнаружить SQL-сравнением, даже когда в обеих все те же три заказа.

### Прочитай план без стоимости в рублях или миллисекундах

```sql
EXPLAIN (COSTS OFF) SELECT * FROM last3;
```

```text
Limit
  ->  Sort
        Sort Key: activity.day DESC, activity.id DESC
        ->  Seq Scan on activity
              Filter: (seller = 7)
```

Найди путь от чтения activity до Limit. Этап фильтра выбирает продавца, сортировка упорядочивает кандидатов. COSTS OFF делает первый разбор короче. Он не означает отключения оценки стоимости в оптимизаторе.

### Добавь индекс под точный порядок

```sql
CREATE INDEX activity_page_idx ON activity(seller,day DESC,id DESC);
ANALYZE activity;
EXPLAIN (COSTS OFF) SELECT * FROM last3;
```

```text
Limit
  ->  Index Only Scan using activity_page_idx on activity
        Index Cond: (seller = 7)
```

Проверь границу Index Cond. Равенство seller ограничивает поиск участком нужного продавца. Остальные ключи уже лежат в порядке страницы. Если план отличается, сохрани actual rows, buffers и свою версию PostgreSQL.

### Проверь план на другой доле данных

```sql
EXPLAIN (COSTS OFF)
SELECT id,day FROM activity WHERE seller=1
ORDER BY day DESC,id DESC LIMIT 3;
EXPLAIN (COSTS OFF)
SELECT sum(id) FROM activity WHERE seller=1;
```

```text
Limit
  ->  Index Only Scan using activity_page_idx on activity
        Index Cond: (seller = 1)
Aggregate
  ->  Seq Scan on activity
        Filter: (seller = 1)
```

Даже для одного частого продавца это две разные работы. Верхние три записи можно получить ранней остановкой. Для суммы по почти всей таблице требуется учесть все подходящие строки. Наличие индекса не обязывает использовать его всюду.

### Сравни последовательности

```sql
WITH after_index AS (
    SELECT row_number() OVER (ORDER BY day DESC,id DESC) AS pos,id,day
    FROM last3
)
SELECT count(*) FROM baseline b FULL JOIN after_index a USING(pos)
WHERE (a.id,a.day) IS DISTINCT FROM (b.id,b.day);
```

```text
0
```

FULL JOIN по позиции проверяет и лишние строки одной стороны. IS DISTINCT FROM сравнивает значения вместе с SQL NULL. При удачном изменении плана результат нулевой.

### Испорти одно направление сортировки

```sql
WITH wrong AS (
    SELECT id,day FROM activity WHERE seller=7
    ORDER BY day DESC,id ASC LIMIT 3
)
SELECT id,day FROM wrong;
SELECT id,day FROM last3;
```

```text
99007|2025-04-10
99107|2025-04-10
99207|2025-04-10
99907|2025-04-10
99807|2025-04-10
99707|2025-04-10
```

Количество и день первых трёх совпали, но получены другие ID. Исправление здесь в договоре сортировки. Запиши оба результата рядом с планами, иначе ускорение легко принять за корректность.

## Проверь направление сортировки на границе страниц

В каталоге могут одновременно обновиться две цены. Если в курсоре только время, вторая страница потеряет одну запись.

### Подготовь наблюдения

```sql
CREATE TEMP TABLE page_prices(id integer PRIMARY KEY, stamp integer, price integer);
INSERT INTO page_prices VALUES(1,10,125),(2,10,150),(3,9,0);
CREATE INDEX page_stamp ON page_prices(stamp DESC,id DESC);
SELECT id,stamp FROM page_prices ORDER BY stamp DESC,id DESC LIMIT 1;
```

```text
2|10
```

Первая страница вернула id=2. Обе части сортировки убывают.

### Воспроизведи пропуск

```sql
SELECT id FROM page_prices WHERE stamp<10 ORDER BY stamp DESC,id DESC;
```

```text
3
```

Строка id=1 имеет то же время. В выдаче останется только 3.

### Исправь курсор

```sql
SELECT id FROM page_prices WHERE (stamp,id)<(10,2)
ORDER BY stamp DESC,id DESC;
```

```text
1
3
```

Составной ключ образует полный порядок. Индекс повторяет его, а правильность второй страницы можно проверить и без знания плана выполнения.

## Что получилось

Проверка сохранила все 50 ID, включая обе границы страницы. Узел сортировки после индекса больше не
понадобился.

## Навигация

[← M15 · Обобщения и итераторы](../M15-обобщения-и-итераторы/01-Теория%20(Обобщения%20и%20итераторы).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(SQL%20под%20нагрузкой).md)

Смежные уроки — [M23 · Объектное хранилище и S3 API](../M23-объектное-хранилище-и-s3-api/01-Теория%20(Объектное%20хранилище%20и%20S3%20API).md) · [M04 · Документная модель и PostgreSQL JSONB](../M04-документная-модель-и-postgresql-jsonb/01-Теория%20(Документная%20модель%20и%20PostgreSQL%20JSONB).md).
