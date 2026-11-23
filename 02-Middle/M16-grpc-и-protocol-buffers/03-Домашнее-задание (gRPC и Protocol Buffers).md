---
уровень: "Middle"
урок: "M16"
тема: "gRPC и Protocol Buffers"
тип: "Домашнее задание"
проект: инвестпортфель
aliases:
  - "M16 Домашнее задание — gRPC и Protocol Buffers"
tags:
  - "курс/middle"
  - "материал/домашнее-задание"
  - "тема/api"
  - "тема/распределённые-системы"
---

# M16. gRPC и Protocol Buffers · Домашнее задание

[Middle](../README.md) · [Теория](01-Теория%20(gRPC%20и%20Protocol%20Buffers).md) → [Практика](02-Практика%20(gRPC%20и%20Protocol%20Buffers).md) → **Домашнее задание**

## Как это связано с практикой

| В магазине | В портфеле |
|---|---|
| GetPrices для нескольких SKU | Оценка набора бумаг с частичным результатом |

## Инвестпортфель · самостоятельная работа

Сгенерируй клиент и сервер, проверь пустой запрос, частичный ответ и превышение deadline. Отобрази
сбои в контракт внешнего HTTP API.

В investor/labs/m16 повтори генерацию пакета. Задай AAA=11000, ZERO=0 и пропуск MISSING. Верни в
ответе тот же порядок кодов, включая повтор AAA.

## Критерии приёмки

Пустой запрос отклонён целиком, у MISSING found=false, у ZERO found=true. При дедлайне верни
внешнему клиенту ошибку зависимости и проверь следующий запрос с достаточным временем.


В приложении инвестора встретились бесплатная цена в тестовом источнике и неизвестная цена. Проверь
различимость обоих исходов по схеме ответа.

<details>
<summary>Разбор решения</summary>

В [main.go](пример/main.go) измени amounts при регистрации сервера. Сгенерируй код по общей
[схеме](пример/price.proto), затем вызови `./prices AAA ZERO MISSING AAA`. Независимая проверка:
четыре строки, сумма двух известных AAA и ZERO равна 22000. Частичный ответ с отсутствующей
четвёртой строкой нарушает кратность. В HTTP-обёртке сопоставь InvalidArgument с 400,
DeadlineExceeded с 504; для частичного пакета передай список с found.

</details>

## Поймай потерю позиции и дождись завершения вызова

Проверь отдельно результат функции и сгенерированного клиента. Первый контроль объясняет ошибку данных, второй охватывает сериализацию и настоящий статус RPC.

<details>
<summary>Решение и сверка</summary>

### Сформируй ожидание для всего ответа

Помести этот тест в rpc_test.go рядом с main.go после генерации пакета gen. Источник уже нормализует данные в копейки. Кортеж сравнивает ещё имя и наличие.

```go
package main

import (
	"context"
	price "example.com/prices/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"slices"
	"testing"
	"time"
)

type observed struct {
	sku    string
	amount int64
	found  bool
}

func TestCatalog(t *testing.T) {
	server := catalog{amounts: map[string]int64{"AAA": 11000, "ZERO": 0}}
	reply, err := server.GetPrices(context.Background(), &price.PricesRequest{Sku: []string{"AAA", "ZERO", "Q", "AAA"}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []observed
	for _, p := range reply.Prices {
		rows = append(rows, observed{p.Sku, p.AmountKopecks, p.Found})
	}
	want := []observed{{"AAA", 11000, true}, {"ZERO", 0, true}, {"Q", 0, false}, {"AAA", 11000, true}}
	t.Log(rows)
	if !slices.Equal(rows, want) {
		t.Fatal("потеряна кратность, порядок или признак наличия")
	}
	_, err = server.GetPrices(context.Background(), &price.PricesRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	t.Log("пустой пакет", status.Code(err))
}
```

### Отмени ожидание у источника

К тому же файлу допиши второй тест. Часовой таймер создает длинную операцию, которую обработчик обязан прервать сразу после отмены. Канал done свидетельствует о выходе самой функции.

```go
func TestCancelledSource(t *testing.T) {
	server := catalog{delay: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := server.GetPrices(ctx, &price.PricesRequest{Sku: []string{"AAA"}}); done <- err }()
	cancel()
	select {
	case err := <-done:
		if status.Code(err) != codes.Canceled {
			t.Fatal(err)
		}
		t.Log("обработчик вышел", status.Code(err))
	case <-time.After(2 * time.Second):
		t.Fatal("обработчик продолжил ожидать источник")
	}
}
```

```sh
go test -v -count=1 -run "^TestCatalog$" .
```

```text
=== RUN   TestCatalog
    rpc_test.go:30: [{AAA 11000 true} {ZERO 0 true} {Q 0 false} {AAA 11000 true}]
    rpc_test.go:38: пустой пакет InvalidArgument
--- PASS: TestCatalog (0.00s)
PASS
ok  	example.com/prices	0.301s
```

```sh
go test -v -count=1 -run "^TestCancelledSource$" .
```

```text
=== RUN   TestCancelledSource
    rpc_test.go:51: обработчик вышел Canceled
--- PASS: TestCancelledSource (0.00s)
PASS
ok  	example.com/prices	0.191s
```

### Сверь транспорт отдельным процессом

После изменения серверного словаря собери бинарник и на отдельном порту проверь четыре позиции. Оба процесса запускай из рабочей папки.

```sh
go build -o prices .
./prices -serve -addr 127.0.0.1:55166
# В другом терминале:
./prices -addr 127.0.0.1:55166 AAA ZERO MISSING AAA
```

```text
AAA 11000 true
ZERO 0 true
MISSING 0 false
AAA 11000 true
```

</details>

## Вопросы

**Сколько строк должно быть для запроса AAA ZERO MISSING AAA?**

<details>
<summary>Ответ</summary>

Четыре. Даже если внутреннее чтение для AAA выполнялось один раз, обе позиции присутствуют в ответе.

</details>

**Почему недостаточно сравнить общую сумму?**

<details>
<summary>Ответ</summary>

Отсутствующая строка ZERO и полноценная строка с нулём дадут одинаковую сумму. Проверь длину,
порядок и found.

</details>

**Как различить ошибку пакета и пропущенную бумагу?**

<details>
<summary>Ответ</summary>

Пустой запрос отклоняется общим статусом InvalidArgument. Для MISSING внутри допустимого запроса
возвращается отдельная запись found=false.

</details>

**Что увидит клиент с бюджетом 30 мс при задержке 150 мс?**

<details>
<summary>Ответ</summary>

DeadlineExceeded. Результат зависимого чтения не подтверждён и не должен превращаться в нулевую оценку.

</details>

**Что проверить на сервере при отмене?**

<details>
<summary>Ответ</summary>

Ожидание источника должно реагировать на ctx.Done. Прямой time.Sleep продолжил бы удерживать работника.

</details>

**Где допустим код 504?**

<details>
<summary>Ответ</summary>

На внешней HTTP-границе при истёкшем бюджете обращения к зависимости. Согласуй этот исход с OpenAPI.

</details>

**Какие файлы следует регенерировать при изменении proto?**

<details>
<summary>Ответ</summary>

Типы сообщений и клиентский/серверный gRPC-код. Сохрани старые номера полей и пересобери обе стороны.

</details>

## Навигация

[← M15 · Redis и кэширование](../M15-redis-и-кэширование/01-Теория%20(Redis%20и%20кэширование).md) · [Далее · M17 · Kafka и фоновая обработка](../M17-kafka-и-фоновая-обработка/01-Теория%20(Kafka%20и%20фоновая%20обработка).md)

Смежные уроки — [M18 · Поток данных в браузер](../M18-поток-данных-в-браузер/01-Теория%20(Поток%20данных%20в%20браузер).md) · [M09 · Внешний API и context](../M09-внешний-api-и-context/01-Теория%20(Внешний%20API%20и%20context).md) · [M13 · Горутины, каналы и синхронизация](../M13-горутины-каналы-и-синхронизация/01-Теория%20(Горутины,%20каналы%20и%20синхронизация).md).
