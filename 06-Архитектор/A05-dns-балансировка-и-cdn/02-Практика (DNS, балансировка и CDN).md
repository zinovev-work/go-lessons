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

У маркетплейса два маршрута. Картинку с версией в имени можно показать всем.
Ответ `/orders/me` зависит от сессии. При сбое origin хотим сохранить доступ к уже запрошенной картинке.
Гипотезу опровергнет ошибка для свежей копии или успешная выдача сохранённого личного ответа при выключенном origin.

## С чего начинаем

Нужны Docker Compose с поддержкой `up --wait`, curl и оболочка sh, bash или zsh.
В новой пустой папке создай четыре файла. Приложение-источник и общий кэш будут работать в разных контейнерах.
На машине публикуется один случайный порт на петлевом адресе.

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

При первом запросе ответил origin. При втором запросе байты вернул edge.
Проверь обращения на origin командой `docker compose logs origin`.
HTTP-код 200 встречается в обеих строках и сам по себе не указывает источник.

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

Несколько предыдущих запросов не создают тёплой записи для `/orders/me`.
При верхнеуровневой проверке важны и источник, и тело. Разные учётные записи получают свои результаты.

## Шаг 3. Останавливаем только источник

Выполни этот шаг до истечения десятиминутного TTL у первой версии.
Балансировщик в опыте имеет один origin. Запасного источника нет.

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

Здесь сеть дождалась таймаута соединения. При немедленном отказе соединения возможен 502.
Зафиксируй фактический статус. Критерий опыта для холодного запроса и личного пути — ошибка при обращении к источнику.
Если ранее кто-то запрашивал и вторую версию через тот же edge, начни с чистого стенда.

## Что получилось

| Путь и состояние | Origin работает | Origin остановлен |
|---|---|---|
| Публичный, записи ещё нет | 200, MISS, сохраняем | Ошибка, MISS |
| Публичный, запись свежая | 200, HIT | 200, HIT до конца свежести |
| Личный, первый запрос | 200 для действующей сессии, BYPASS | Ошибка, BYPASS |
| Личный, повторный запрос | 200 с личным телом, BYPASS | Ошибка, BYPASS |

Возраст свежей копии в этом опыте ограничен 600 секундами. Для оценки прошедшего времени запиши время первого MISS и каждого HIT.
Наблюдения относятся к одному экземпляру edge и к направлению edge → origin.
Здесь нет регионов, TLS и глобальной системы DNS. Для архитектурной схемы укажи, где завершишь клиентский TLS, как защитишь следующее соединение и какие метрики снимешь в каждом регионе.

После опыта удали созданные этим Compose-проектом контейнеры и локальные образы.
При новом запуске кэш окажется пустым.

```sh
docker compose down --rmi local
```

## Навигация

[← A04 · Расчёт ёмкости](../A04-расчёт-ёмкости/01-Теория%20(Расчёт%20ёмкости).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(DNS,%20балансировка%20и%20CDN).md)

Смежные уроки — [A08 · Отказоустойчивость и риски](../A08-отказоустойчивость-и-риски/01-Теория%20(Отказоустойчивость%20и%20риски).md).
