---
уровень: "Middle"
урок: "M24"
тема: "Бенчмарки и pprof"
тип: "Практика"
проект: маркетплейс
aliases:
  - "M24 Практика — Бенчмарки и pprof"
tags:
  - "курс/middle"
  - "материал/практика"
  - "тема/тестирование"
  - "тема/наблюдаемость"
---

# M24. Бенчмарки и pprof · Практика

[Middle](../README.md) · [Теория](01-Теория%20(Бенчмарки%20и%20pprof).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Бенчмарки%20и%20pprof).md)

## Что делаем

1. Для каталога из 10000 строк напиши BenchmarkParse, подготовь вход до начала измерения.
2. Запусти go test -run '^$' -bench . -benchmem -memprofile mem.out.
3. Открой go tool pprof -sample_index=alloc_space mem.out, используй top.
4. Повтори для inuse_space и объясни различие.

## Контрольный прогон

Отдельно измерь ns/op, B/op и allocs/op. Сохрани результат до изменения, повтори несколько раз
после. Прежде чем сравнить скорость, сравни значения выходных записей, включая последнюю строку и
ошибки формата.

## Как получить собственный профиль

В каталоге `valuation` из J13 создай price_bench_test.go. Объяви эталонную реализацию источника со
значением 125 через тип FixedPrice из своего проекта. Добавь к файлу импорт testing и этот
benchmark.

```go
var benchmarkValue int64

func BenchmarkBasket(b *testing.B) {
	source := FixedPrice(125)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		v, err := Value(source, "A", 3)
		if err != nil {
			b.Fatal(err)
		}
		benchmarkValue = v
	}
}
```

Из каталога пакета выполни `go test -run '^$' -bench BenchmarkBasket -benchmem -count 5`, затем
`go test -run '^$' -bench BenchmarkBasket -benchtime 3s -cpuprofile cpu.out`. Открой
`go tool pprof -top cpu.out`. Колонки flat и cum различаются: первая учитывает время в самой
функции, вторая включает её вызовы. Если Value слишком коротка и встроена компилятором, исследуй
полный путь чтения и разбора 1000 строк J14 тем же способом. Профиль одной функции с фиксированным
ответом не описывает скорость HTTP-сервера. Укажи версию Go, процессор и размер входа при сравнении
результатов.

## Опыт в рабочем модуле

Создай `marketplace/labs/m24` и скопируй туда Go-файлы из [примера](пример). Открой
[реализацию](пример/parse_test.go) и тест TestSummary. Сначала проверь полную таблицу из 10000
строк, затем измеряй разбор. Fixture готовится один раз перед запуском подбенчмарков. Каждая запись
обрабатывается до следующего Read, поэтому повторное использование среза полей безопасно.

```sh
go test -count=1 -v -run '^TestSummary$' .
```

```sh
go test -run '^$' -bench BenchmarkParse -benchmem -cpuprofile cpu.out -memprofile mem.out
go tool pprof -top cpu.out
go tool pprof -top -sample_index=alloc_space mem.out
go tool pprof -top -sample_index=inuse_space mem.out
```

В одном прогоне в alloc_space на readRecord пришлось 2375,56 МБ, в inuse_space среди первых строк
остались аллокации runtime. Профили семплируются. Сравнивай повторные замеры на своих данных.

Контрольные значения одного прогона

```text
copy   476033 B/op  20009 allocs/op
reuse  156064 B/op  10010 allocs/op
```

Удали проверку ошибки ParseInt. Повреждённая последняя запись тогда пройдёт с нулём. Запусти
TestSummary, верни проверку и лишь после этого сравни профили.

## Как собрать parse_test.go

В рабочей копии открой `parse_test.go`.

### Определи единицу полезного результата

Summary содержит число строк, сумму и последний код. Вместе они выявляют больше ошибок, чем одна
длина среза. Для опыта все значения и сумма помещаются в int64.

```go
package report

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
)

type Summary struct {
	Rows  int
	Total int64
	Last  string
}
```

### Сравни два режима одного и того же парсера

Read возвращает ровно два поля либо ошибку формата. Сразу обрабатывай число, сохраняя только строку
последнего идентификатора. При неверном числе верни пустой результат: частичный префикс нельзя
выдавать за полный отчёт.

```go
func summarize(data string, reuse bool) (Summary, error) {
	r := csv.NewReader(strings.NewReader(data))
	r.FieldsPerRecord = 2
	r.ReuseRecord = reuse
	var s Summary
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return s, nil
		}
		if err != nil {
			return Summary{}, err
		}
		n, err := strconv.ParseInt(row[1], 10, 64)
		if err != nil {
			return Summary{}, err
		}
		s.Rows++
		s.Last = row[0]
		s.Total += n
	}
}
```

### Подготовь воспроизводимые данные

Строка номер i несёт значение i. Поэтому контрольную сумму можно посчитать на бумаге, не вызывая
summarize повторно. Запятая и перевод строки входят в измеряемые байты входа.

```go
func fixture() string {
	var b strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&b, "A%d,%d\n", i, i)
	}
	return b.String()
}
```

### Проверь оптимизацию до измерения времени

Обе версии должны дать одно значение. Дополнительный двухстрочный вход содержит ошибку в конце. Если
проигнорировать её, вернётся неправдоподобно быстрый частичный результат.

```go
func TestSummary(t *testing.T) {
	for _, reuse := range []bool{false, true} {
		got, err := summarize(fixture(), reuse)
		if err != nil || got != (Summary{10000, 49995000, "A9999"}) {
			t.Fatal(got, err)
		}
		got, err = summarize("A,125\nB,?\n", reuse)
		if err == nil || got != (Summary{}) {
			t.Fatal("частичный результат", got, err)
		}
	}
}
```

### Измерь только обработку

Подбенчмарки читают одну и ту же строку. ReportAllocs добавляет выделения к отчёту, SetBytes задаёт
знаменатель пропускной способности. Внутри цикла осталась и проверка минимального результата.

```go
func BenchmarkParse(b *testing.B) {
	data := fixture()
	for _, tc := range []struct {
		name  string
		reuse bool
	}{{"copy", false}, {"reuse", true}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				got, err := summarize(data, tc.reuse)
				if err != nil || got.Rows != 10000 {
					b.Fatal(got, err)
				}
			}
		})
	}
}
```

## Опыт с заведомо ошибочной версией

### Воспроизведи исходное поведение

Рабочий каталог — marketplace/labs/m24. В исходном файле 10 000 корректных строк. В отдельной двухстрочной выборке последняя сумма неизвестна. До запуска реши, допустима ли сводка по префиксу.

```sh
go test -v -count=1 -run "^TestSummary$" .
```

```text
=== RUN   TestSummary
--- PASS: TestSummary (0.01s)
```

### Измени одну предпосылку

В parse_test.go найди фрагмент

```go
		if err != nil {
			return Summary{}, err
		}
		s.Rows++
```

и замени его на

```go
if err != nil { n=0 }
		s.Rows++
```

Повтори команду. Вот содержательная часть вывода из прогона с дефектом.

```text
=== RUN   TestSummary
    parse_test.go:56: частичный результат {2 125 B} <nil>
--- FAIL: TestSummary (0.00s)
```

Сравни два поля одновременно: err и накопленную сводку. Возврат 125 без ошибки создаёт правдоподобный финансовый результат.

Восстанови сохранённый фрагмент. Запусти весь пакет и проверь, что прошли также остальные случаи.

```sh
go test -count=1 ./...
```

## Что получилось

Замена режима чтения убрала примерно одно выделение на строку при сохранении последнего SKU и полной
суммы.

## Навигация

[← M23 · Метрики и трассировка](../M23-метрики-и-трассировка/01-Теория%20(Метрики%20и%20трассировка).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Бенчмарки%20и%20pprof).md)

Смежные уроки — [S04 · Нагрузочный эксперимент](../../03-Senior/S04-нагрузочный-эксперимент/01-Теория%20(Нагрузочный%20эксперимент).md) · [M20 · Интеграционные тесты, проверка контракта и CI](../M20-интеграционные-тесты-проверка-контракта-и-ci/01-Теория%20(Интеграционные%20тесты,%20проверка%20контракта%20и%20CI).md) · [S09 · Планировщик Go и конкуренция](../../03-Senior/S09-планировщик-go-и-конкуренция/01-Теория%20(Планировщик%20Go%20и%20конкуренция).md).
