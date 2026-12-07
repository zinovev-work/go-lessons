---
уровень: "Middle"
урок: "M25"
тема: "gRPC и Protocol Buffers"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M25 Практика — gRPC и Protocol Buffers"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/api"
  - "тема/распределённые-системы"
---

# M25. gRPC и Protocol Buffers · Практика

[Middle](../README.md) · [Теория](01-Теория%20(gRPC%20и%20Protocol%20Buffers).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(gRPC%20и%20Protocol%20Buffers).md)

## Что делаем

1. Опиши rpc GetPrices(PricesRequest) returns (PricesReply); во входе repeated string sku = 1, в ответе repeated Price с sku, amount_kopecks и признаком наличия.
2. Подключи реализацию к каталогу A=199.
3. Вызови метод для A,B и проверь частичное отсутствие B; отдельно задержи сервер сверх deadline.

## Контрольный прогон

В proto используй явный признак наличия или вариант oneof, чтобы цена 0 отличалась от пропуска. При
создании клиента передай context.WithTimeout и отложи cancel. На сервере прекрати ожидание при
ctx.Done(). Сними ответы для валидного, пустого и просроченного запроса.

## Сначала контракт и два вызова

Скопируй содержимое [примера](пример) в marketplace/labs/m25. В этой папке собственный go.mod. Оба
бинарных режима собираются из main.go. Для генерации положи protoc в PATH и установи плагины; версии
ниже соответствуют примеру.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
export PATH="$(go env GOPATH)/bin:$PATH"
protoc -I. --go_out=. --go_opt=module=example.com/prices --go-grpc_out=. --go-grpc_opt=module=example.com/prices price.proto
go mod tidy
go build -o prices .
./prices -serve -delay 150ms
```

Во втором терминале из той же папки выполни

```sh
./prices A B ZERO
./prices
./prices -timeout 30ms A
```

```text
A 199 true
B 0 false
ZERO 0 true
```

Пустой пакет возвращает InvalidArgument. Короткий бюджет заканчивается DeadlineExceeded. На сервере
select прекращает ожидание по ctx.Done(). Повтори с секундным бюджетом. Номер порта меняется флагом
-addr у обоих процессов.

## Прочитай ответ целиком

Присутствие строки в ответе гарантирует сопоставление с запросом. Поле found сообщает, нашёл ли
источник цену для этого SKU. Для пакета A,B,A проверь длину три и порядок входов.

## Как собрать main.go

В рабочей копии открой `main.go`.

### Встрой сгенерированную основу сервиса

Типы request и reply находятся в gen. UnimplementedPricesServer даёт совместимую основу реализации.
Состояние каталога передаётся при регистрации, поэтому вызовы не зависят от текущей папки.

```go
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	price "example.com/prices/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type catalog struct {
	price.UnimplementedPricesServer
	delay   time.Duration
	amounts map[string]int64
}
```

### Сохрани порядок каждого входа

Откажи при пустом пакете. Задержка имитирует источник и прерывается отменой. При проходе по in.Sku
возьми оба результата чтения map. Одна и та же сумма 0 теперь имеет два возможных признака наличия.

```go
func (c *catalog) GetPrices(ctx context.Context, in *price.PricesRequest) (*price.PricesReply, error) {
	if len(in.Sku) == 0 {
		return nil, status.Error(codes.InvalidArgument, "нужен хотя бы один код")
	}
	timer := time.NewTimer(c.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	out := new(price.PricesReply)
	for _, sku := range in.Sku {
		amount, ok := c.amounts[sku]
		out.Prices = append(out.Prices, &price.Price{Sku: sku, AmountKopecks: amount, Found: ok})
	}
	return out, nil
}
```

### Разведи два процесса

Флаг serve открывает слушатель и регистрирует реализацию метода. Без этого флага программа выступает
клиентом. Выбрав неверный адрес, можно получить ошибку транспорта до исполнения метода; это
отдельный исход от неизвестного SKU.

```go
func run() error {
	listen := flag.Bool("serve", false, "запустить сервер")
	addr := flag.String("addr", "127.0.0.1:50051", "адрес gRPC")
	delay := flag.Duration("delay", 0, "задержка источника")
	budget := flag.Duration("timeout", time.Second, "бюджет клиента")
	flag.Parse()
	if *listen {
		l, err := net.Listen("tcp", *addr)
		if err != nil {
			return err
		}
		server := grpc.NewServer()
		price.RegisterPricesServer(server, &catalog{delay: *delay, amounts: map[string]int64{"A": 199, "ZERO": 0}})
		return server.Serve(l)
	}
```

### Сохрани границу времени

Создание клиента ещё не доказывает работоспособность сервера. Выполни реальный вызов на контексте с
бюджетом и закрой соединение после завершения. Проверь статус RPC до обращения к полям результата.

```go
	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), *budget)
	defer cancel()
	reply, err := price.NewPricesClient(conn).GetPrices(ctx, &price.PricesRequest{Sku: flag.Args()})
	if err != nil {
		return err
	}
	for _, p := range reply.Prices {
		fmt.Println(p.Sku, p.AmountKopecks, p.Found)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
```

## Поймай потерю позиции и дождись завершения вызова

Проверь отдельно результат функции и сгенерированного клиента. Первый контроль объясняет ошибку данных, второй охватывает сериализацию и настоящий статус RPC.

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
	server := catalog{amounts: map[string]int64{"A": 199, "ZERO": 0}}
	reply, err := server.GetPrices(context.Background(), &price.PricesRequest{Sku: []string{"A", "ZERO", "Q", "A"}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []observed
	for _, p := range reply.Prices {
		rows = append(rows, observed{p.Sku, p.AmountKopecks, p.Found})
	}
	want := []observed{{"A", 199, true}, {"ZERO", 0, true}, {"Q", 0, false}, {"A", 199, true}}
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
	go func() { _, err := server.GetPrices(ctx, &price.PricesRequest{Sku: []string{"A"}}); done <- err }()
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
    rpc_test.go:30: [{A 199 true} {ZERO 0 true} {Q 0 false} {A 199 true}]
    rpc_test.go:38: пустой пакет InvalidArgument
--- PASS: TestCatalog (0.00s)
PASS
ok  	example.com/prices	0.381s
```

```sh
go test -v -count=1 -run "^TestCancelledSource$" .
```

```text
=== RUN   TestCancelledSource
    rpc_test.go:51: обработчик вышел Canceled
--- PASS: TestCancelledSource (0.00s)
PASS
ok  	example.com/prices	0.182s
```

## Что получилось

Контракт сохраняет известный ноль и даёт отдельный статус для ошибки всего вызова.

## Навигация

[← M24 · Redis и кэширование](../M24-redis-и-кэширование/01-Теория%20(Redis%20и%20кэширование).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(gRPC%20и%20Protocol%20Buffers).md)

Смежные уроки — [M27 · Поток данных в браузер](../M27-поток-данных-в-браузер/01-Теория%20(Поток%20данных%20в%20браузер).md) · [M11 · Внешний API и context](../M11-внешний-api-и-context/01-Теория%20(Внешний%20API%20и%20context).md) · [M18 · Горутины, каналы и синхронизация](../M18-горутины-каналы-и-синхронизация/01-Теория%20(Горутины,%20каналы%20и%20синхронизация).md).
