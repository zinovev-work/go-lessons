---
уровень: "Архитектор"
урок: "A05"
тема: "DNS, балансировка и CDN"
тип: "Практика"
проект: маркетплейс
aliases:
  - "A05 Практика — DNS, балансировка и CDN"
tags:
  - "курс/архитектор"
  - "материал/практика"
  - "тема/эксплуатация"
  - "тема/архитектура"
---

# A05. DNS, балансировка и CDN · Практика

[Архитектор](../README.md) · [Теория](01-Теория%20(DNS,%20балансировка%20и%20CDN).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(DNS,%20балансировка%20и%20CDN).md)

## Что проверяем

У нашего маркетплейса два разных маршрута: публичную картинку с версией в
имени можно смело показывать всем из общего кэша, а вот ответ `/orders/me`
зависит от сессии конкретного пользователя. Нам нужно проверить, что при сбое
основного сервера (`origin`) уже закешированная картинка продолжит
отдаваться, а личный ответ в кэш не попадёт.

Гипотеза провалится, если свежая копия картинки не откроется при живом или
упавшем источнике, либо если после отключения `origin` вдруг отдастся чей-то
личный ответ.

## С чего начинаем

Тебе понадобятся Docker Compose с поддержкой `up --wait`, `curl` и обычная
оболочка `sh`, `bash` или `zsh`. В новой пустой папке создай четыре файла:
приложение-источник (`origin`) и пограничный прокси (`edge`) будут крутиться в
разных контейнерах, а наружу на `127.0.0.1` мы выведем один случайный порт.

`Dockerfile` добавляет выбранную конфигурацию к одному и тому же образу.

```dockerfile
FROM nginx:1.28-alpine
ARG CONFIG
COPY ${CONFIG} /etc/nginx/conf.d/default.conf
```

В `compose.yaml` опиши два сервиса.
Проверка готовности origin идёт напрямую и не прогревает общий кэш.
Проверка edge обращается к служебному пути.

```yaml
services:
  origin:
    build:
      context: .
      args: {CONFIG: origin.conf}
    healthcheck:
      test: ["CMD", "wget", "-qO", "/dev/null", "http://127.0.0.1:8080/assets/item.v2.svg"]
      interval: 1s
      retries: 15
  edge:
    build:
      context: .
      args: {CONFIG: edge.conf}
    depends_on:
      origin:
        condition: service_healthy
    ports: ["127.0.0.1::8080"]
    healthcheck:
      test: ["CMD", "wget", "-qO", "/dev/null", "http://127.0.0.1:8080/ready"]
      interval: 1s
      retries: 15
```

В `origin.conf` две учебные сессии возвращают разные JSON. Заголовок сессии в опыте имитирует уже проверенную личность.
На реальной системе проверку личности выполняет доверенный компонент.
По тому же пути без сессии источник возвращает 401.

```nginx
map $http_x_demo_session $personal {
    default "";
    A '{"owner":"A","value":17}';
    B '{"owner":"B","value":42}';
}

server {
    listen 8080;
    location ~ ^/assets/(item|chart)[.]v[12][.]svg$ {
        default_type image/svg+xml;
        add_header Cache-Control "public, max-age=600";
        return 200 '<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><circle cx="4" cy="4" r="3"/></svg>';
    }
    location ~ ^/(orders|portfolio)/me$ {
        default_type application/json;
        add_header Cache-Control "private, no-store" always;
        if ($personal = "") { return 401; }
        return 200 $personal;
    }
}
```

Файл `edge.conf` задаёт правила чтения и записи в общий кэш.
Ветка `/assets/` наследует кэш и получает разрешение на хранение из публичного ответа.
Для остальных путей `proxy_cache_bypass` отключает использование имеющейся записи, `proxy_no_cache` исключает сохранение ответа.
`X-Cache` показывает решение конкретного прокси, в том числе при ошибке.

```nginx
proxy_cache_path /var/cache/nginx/lesson keys_zone=assets:1m;
server {
    listen 8080;
    proxy_connect_timeout 1s;
    proxy_cache assets;
    proxy_cache_key "$scheme|$host|$request_uri";
    add_header X-Cache $upstream_cache_status always;

    location = /ready { return 200; }
    location /assets/ {
        proxy_pass http://origin:8080;
    }
    location / {
        proxy_cache_bypass 1;
        proxy_no_cache 1;
        proxy_pass http://origin:8080;
    }
}
```

Запусти в этой папке. Оставь переменную и функцию в той же оболочке для следующих шагов.

```sh
docker compose up -d --build --wait
edge_url="http://$(docker compose port edge 8080)"
probe() {
    curl -sS -D - -o /dev/null "$@" | tr -d '\r' | grep -Ei '^HTTP/|^X-Cache:'
}
```

## Шаг 1. Прогреваем одну версию

Используй один и тот же URL дважды. Вторую версию пока оставь холодной.
Локальный curl не сохраняет ответ между вызовами.

```sh
probe "$edge_url/assets/item.v1.svg"
probe "$edge_url/assets/item.v1.svg"
```

```text
HTTP/1.1 200 OK
X-Cache: MISS
HTTP/1.1 200 OK
X-Cache: HIT
```

На первый взгляд в обоих ответах одинаковый `200 OK`, так что сам статус не
выдаёт источник — зато по `X-Cache` и по `docker compose logs origin` сразу
видно, что в первый раз запрос дошёл до источника (`MISS`), а во второй его
отдал уже `edge` (`HIT`).

## Шаг 2. Запрашиваем один URL из двух сессий

```sh
probe -H 'X-Demo-Session: A' "$edge_url/orders/me"
curl -sS -H 'X-Demo-Session: A' "$edge_url/orders/me"
echo
curl -sS -H 'X-Demo-Session: B' "$edge_url/orders/me"
echo
```

```text
HTTP/1.1 200 OK
X-Cache: BYPASS
{"owner":"A","value":17}
{"owner":"B","value":42}
```

Сколько раз ни повторяй запрос на `/orders/me`, `edge` не складывает его к
себе (`X-Cache: BYPASS`), а каждый клиент получает строго свои данные. Здесь
хорошо видно, почему при проверке важно смотреть сразу и на заголовок
источника ответа, и на само тело.

## Шаг 3. Останавливаем только источник

Проделай этот шаг, пока не истёк десятиминутный TTL первой картинки (у нас
запасной реплики нет, так что `origin` один):

```sh
docker compose stop origin
probe "$edge_url/assets/item.v1.svg"
probe "$edge_url/assets/item.v2.svg"
probe -H 'X-Demo-Session: A' "$edge_url/orders/me"
```

```text
HTTP/1.1 200 OK
X-Cache: HIT
HTTP/1.1 504 Gateway Time-out
X-Cache: MISS
HTTP/1.1 504 Gateway Time-out
X-Cache: BYPASS
```

Здесь `edge` дождался таймаута соединения (при мгновенном обрыве может
прийти `502` — просто зафиксируй реальный статус). Главный итог на месте:
прогретая `v1` спокойно отдаётся из кэша (`HIT`), а вот холодная `v2` и личный
маршрут при выключенном источнике честно падают (если же ты успел раньше
прогреть и `v2`, пересоздай стенд с нуля).

## Что получилось

| Путь и состояние | Origin работает | Origin остановлен |
|---|---|---|
| Публичный, записи ещё нет | 200, MISS, сохраняем | Ошибка, MISS |
| Публичный, запись свежая | 200, HIT | 200, HIT до конца свежести |
| Личный, первый запрос | 200 для действующей сессии, BYPASS | Ошибка, BYPASS |
| Личный, повторный запрос | 200 с личным телом, BYPASS | Ошибка, BYPASS |

Срок жизни свежей копии в этом стенде задан в 600 секунд (чтобы точно
замерить возраст, фиксируй время первого `MISS` и каждого `HIT`). Помни о
границах модели: здесь один `edge`, нет регионов, TLS и глобального DNS —
когда будешь рисовать боевую схему, явно покажи, где терминируешь TLS от
клиентов, как защитишь плечо `edge → origin` и какие метрики снимешь по
регионам.

В конце аккуратно погаси стенд и удали локальные образы проекта (при
следующем запуске кэш снова будет пустым):

```sh
docker compose down --rmi local
```

## Навигация

[← A04 · Расчёт ёмкости](../A04-расчёт-ёмкости/01-Теория%20(Расчёт%20ёмкости).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(DNS,%20балансировка%20и%20CDN).md)

Смежные уроки — [A08 · Отказоустойчивость и риски](../A08-отказоустойчивость-и-риски/01-Теория%20(Отказоустойчивость%20и%20риски).md).
