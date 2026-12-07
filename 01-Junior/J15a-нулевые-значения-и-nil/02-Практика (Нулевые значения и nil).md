---
уровень: "Junior"
урок: "J15a"
тема: "Нулевые значения и nil"
тип: "Практика"
проект: маркетплейс
aliases:
  - "J15a Практика — Нулевые значения и nil"
tags:
  - "курс/junior"
  - "материал/практика"
  - "тема/основы-go"
  - "тема/учёт"
---

# J15a. Нулевые значения и nil · Практика

[Junior](../README.md) · [Теория](01-Теория%20(Нулевые%20значения%20и%20nil).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Нулевые%20значения%20и%20nil).md) → [Задачник](04-Задачник%20(Нулевые%20значения%20и%20nil).md)

## Что делаем

Поставщик присылает складу файл с новыми товарами: по строке на товар. Сегодня файл пришёл пустым, в нём нет ни одной строки. Программа импорта должна ответить честно: принято 0 товаров, список пуст.

На пустом файле разберём, что Go кладёт в переменные, которые никто не заполнил:

1. Нулевое значение структуры: поля пустой карточки товара читаются без подготовки.
2. `nil`-срез и пустой срез: чем отличаются и как ведут себя `append` и `range`.
3. `nil`-словарь и `nil`-указатель: где чтение безопасно, а где паника.

Слово `nil` уже встречалось в J08, J09 и J10 в блоках «Хочу знать больше». Сегодня собираем всё вместе и доводим до отчёта, который не смутит поставщика.

Работаем в новой папке `labs/zero`. Программы `labs/inventory` и `cmd/checkout` из J15 не меняются: с ними продолжим в J16.

## С чего начинаем

Открой корень своего проекта `~/go-study/marketplace`. Все команды ниже выполняй из этой папки, рядом с `go.mod`.

Вспомни чтение файла из J14. Функция `ReadAll` пакета `encoding/csv` возвращает срез строк файла. Для пустого файла она возвращает не пустой срез, а `nil`: строк в файле нет вообще. Сегодня это и есть отправная точка.

Создай пустую папку:

```sh
mkdir labs/zero
```

## Шаг 1. Нулевое значение структуры

Создай `labs/zero/stock.go` с типом из J10:

```go
package main

type Stock struct {
	SKU      string
	Quantity int64
}
```

- Каждая папка с `package main` — отдельная программа (J13), поэтому тип записываем ещё раз.
- Здесь нужны только поля. Методы `Receive` и `Ship` в этой программе не понадобятся.

Создай `labs/zero/main.go`:

```go
package main

import "fmt"

func main() {
	var empty Stock
	fmt.Printf("нулевое значение: %+v\n", empty)
	fmt.Println("артикул пустой:", empty.SKU == "")
	fmt.Println("количество:", empty.Quantity)
}
```

Разбор по строкам:

- `var empty Stock` — переменная объявлена, но никто не задал её поля. Go сам заполняет поля нулевыми значениями.
- `%+v` в `Printf` печатает структуру вместе с именами полей. Привычный `%v` напечатал бы только значения.
- `empty.SKU == ""` — сравнение с пустой строкой. Для типа `string` нулевое значение — пустая строка.
- `empty.Quantity` — для `int64` нулевое значение равно `0`.
- Чтение полей у такой структуры безопасно: структура есть, память под неё выделена, просто все поля пустые.

Запусти:

```sh
go run ./labs/zero
```

```text
нулевое значение: {SKU: Quantity:0}
артикул пустой: true
количество: 0
```

Три строки говорят одно и то же: структура есть и она пуста. Запомни: `Quantity` равно `0`, хотя товара в карточке нет. По одному нулю не узнать, пустая карточка или товара действительно нет.

## Шаг 2. Пустой файл: чтение возвращает nil-срез

Добавь `labs/zero/import.go`:

```go
package main

import "strconv"

// importRecords превращает строки файла поставки в карточки склада.
func importRecords(records [][]string) []Stock {
	var accepted []Stock
	for _, record := range records {
		n, err := strconv.ParseInt(record[1], 10, 64)
		if err != nil {
			continue
		}
		accepted = append(accepted, Stock{SKU: record[0], Quantity: n})
	}
	return accepted
}
```

Разбор по строкам:

- `records [][]string` — строки файла поставки. Каждая строка — срез полей: артикул и количество.
- `var accepted []Stock` — срез для принятых карточек. Он объявлен и пока пуст. Нулевое значение среза — `nil`.
- `for _, record := range records` — по одной строке файла.
- `strconv.ParseInt(record[1], 10, 64)` — читает количество как `int64`, как в J15.
- `continue` — строку с ошибкой пропускаем. Сегодня речь о нулевых значениях, а не об отчёте об ошибках.
- `accepted = append(accepted, Stock{...})` — добавляет карточку. `append` работает и с `nil`-срезом: при первом добавлении он сам создаёт массив.
- `return accepted` — если строк в файле не было, вернётся тот же `nil`.

В конец `main.go`, перед закрывающей скобкой, добавь:

```go
	var records [][]string // пустой файл: строк нет
	accepted := importRecords(records)
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)
```

- `var records [][]string` — результат чтения пустого файла.
- `len(accepted)` — количество принятых карточек. Для `nil`-среза это `0`.
- `accepted == nil` — так проверяют, пуст ли срез потому, что в нём ничего не создавали.
- `%t` печатает значение типа `bool`, `%v` печатает срез. Для `nil`-среза получается `[]`.

Запусти. Последняя строка:

```text
принято: 0, accepted == nil: true, значение: []
```

Принято ноль товаров. Срез равен `nil`, а печатается как пустой список `[]`. Для человека, который читает отчёт, разницы нет.

## Шаг 3. Range по nil-срезу

В конец `main.go` добавь:

```go
	for _, item := range accepted {
		fmt.Println("принят:", item.SKU, item.Quantity)
	}
	fmt.Println("отчёт закончен")
```

- `for _, item := range accepted` — обычный цикл по срезу, как в J08.
- Для `nil`-среза цикл делает ноль шагов: длина равна нулю, элементов нет. Паники не будет.

Запусти. Последние две строки:

```text
принято: 0, accepted == nil: true, значение: []
отчёт закончен
```

Строк «принят: …» нет: цикл не сделал ни одного шага. А «отчёт закончен» напечаталась, программа дошла до конца. В J08 `range` по `nil`-срезу вёл себя так же: пропускал тело цикла.

## Шаг 4. Пустой срез и непустой файл

В конец `main.go` добавь:

```go
	accepted = []Stock{}
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)

	records = [][]string{{"A", "2"}, {"C", "3"}}
	accepted = importRecords(records)
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)
```

- `accepted = []Stock{}` — пустой срез, созданный явно. В нём тоже нет элементов, но он не `nil`.
- `records = [][]string{{"A", "2"}, {"C", "3"}}` — файл с двумя строками: товар A по 2 штуки и товар C по 3.
- Второй `Printf` показывает результат для непустого файла.

Запусти. Последние две строки:

```text
принято: 0, accepted == nil: false, значение: []
принято: 2, accepted == nil: false, значение: [{A 2} {C 3}]
```

- Пустой срез: принято 0, но `accepted == nil` даёт `false`. На экране всё те же `[]`.
- Непустой файл: принято 2. Внутри `importRecords` срез начинался как `nil`, и `append` добавил в него обе карточки.
- Вывод: для `len`, `range` и `append` `nil`-срез и пустой срез работают одинаково. Отличие видно в сравнении с `nil` и в JSON. Про JSON — в шаге 7.

## Шаг 5. Nil-словарь: читать можно, писать нельзя

К файлу поставки идёт файл цен. Сегодня он тоже пустой. В конец `main.go` добавь:

```go
	var prices map[string]int64 // файл цен пустой: словарь не создан
	fmt.Println("цен в словаре:", len(prices))
	fmt.Println("цена A:", prices["A"])
	price, ok := prices["A"]
	fmt.Println("цена A:", price, "известна:", ok)
```

- `var prices map[string]int64` — словарь объявлен без `make`, как в J09. Его нулевое значение — `nil`.
- `len(prices)` — даёт `0`. Записей нет.
- `prices["A"]` — чтение по ключу. Для `nil`-словаря оно безопасно и даёт нулевое значение: `0`.
- `price, ok := prices["A"]` — вторая форма чтения из J09. `ok` говорит, был ли такой ключ.

Запусти. Последние три строки:

```text
цен в словаре: 0
цена A: 0
цена A: 0 известна: false
```

Обрати внимание на ловушку. Оба чтения дали `0`. Но `0` здесь не цена, а её нулевое значение: ключа `A` в словаре нет. Отличить «цена ноль» от «цены нет» можно только вторым результатом: `ok` равно `false`.

## Шаг 6. Nil-указатель: проверь, потом читай поле

Создай `labs/zero/find.go`:

```go
package main

// find ищет карточку по артикулу. Если карточки нет, возвращает nil.
func find(items []Stock, sku string) *Stock {
	for i := range items {
		if items[i].SKU == sku {
			return &items[i]
		}
	}
	return nil
}
```

- `*Stock` в результате — указатель на карточку или `nil`, если карточки нет.
- `for i := range items` — идём по индексам, чтобы вернуть адрес элемента.
- `return &items[i]` — адрес найденной карточки. Через него можно менять оригинал в срезе.
- `return nil` — ничего не нашли. Тело цикла не сработало ни разу.

В конец `main.go` добавь:

```go
	item := find(accepted, "B")
	fmt.Println("указатель равен nil:", item == nil)
	if item == nil {
		fmt.Println("карточки B нет")
	} else {
		fmt.Println("нашли:", item.SKU, item.Quantity)
	}
```

- `item := find(accepted, "B")` — товара B в файле не было, поэтому `item` равен `nil`.
- `item == nil` — единственная безопасная проверка. Указатель можно сравнить с `nil`, но читать его поле нельзя.
- Дальше идёт обычное ветвление из J06.

Запусти. Последние две строки:

```text
указатель равен nil: true
карточки B нет
```

## Эксперимент: поле через nil-указатель

Убери проверку и оставь одну печать:

```go
	item := find(accepted, "B")
	fmt.Println("нашли:", item.SKU, item.Quantity)
```

Запусти. Первая строка сообщения:

```text
panic: runtime error: invalid memory address or nil pointer dereference
```

- `invalid memory address or nil pointer dereference` — «обращение к памяти по неверному адресу: через пустой указатель». У `item` нет адреса, поэтому полей `SKU` и `Quantity` просто нет.
- В J10 это правило уже встречалось. Здесь мы увидели его на рабочей задаче: поиск не нашёл карточку и вернул `nil`.

Верни проверку на место.

## Эксперимент: запись в nil-словарь

В шаге 5 после строки с `var prices ...` добавь:

```go
	prices["B"] = 5000
```

Запусти. Первая строка сообщения:

```text
panic: assignment to entry in nil map
```

- `assignment to entry in nil map` — «запись в словарь, равный `nil`». Читать из такого словаря можно, а записывать некуда: таблицы нет.
- Обе паники из этого и прошлого эксперимента — не ошибки ввода. Это пустые переменные, с которыми обратились как с заполненными. Исправляют их не перехватом, а проверкой или созданием значения.

Убери строку с записью. Если словарь понадобится для записи, сначала создай его: `prices = make(map[string]int64)`.

## Шаг 7. Отчёт поставщику: null или []

Программа импорта отвечает поставщику списком принятых товаров в JSON. Создай `labs/zero/reply.go`:

```go
package main

// reply — ответ поставщику после импорта.
type reply struct {
	Accepted []Stock
}
```

В конец `main.go` добавь:

```go
	err := json.NewEncoder(os.Stdout).Encode(reply{Accepted: nil})
	if err != nil {
		panic(err)
	}
	err = json.NewEncoder(os.Stdout).Encode(reply{Accepted: []Stock{}})
	if err != nil {
		panic(err)
	}
```

Нужны пакеты `encoding/json` и `os`. Запиши импорты так:

```go
import (
	"encoding/json"
	"fmt"
	"os"
)
```

- `json.NewEncoder(os.Stdout).Encode(...)` — кодировщик JSON из J14. Он записывает значение на экран.
- `reply{Accepted: nil}` — ответ, в котором список равен `nil`.
- `reply{Accepted: []Stock{}}` — ответ с пустым списком.
- `panic(err)` — записать JSON не удалось. Без ответа продолжать бессмысленно.

Запусти. Последние две строки:

```text
{"Accepted":null}
{"Accepted":[]}
```

Вот где различие стало видимым. Для `nil`-среза JSON печатает `null`: значения нет. Для пустого среза печатается `[]`: список есть, он пуст. Поставщик ждёт список, а слово `null` выглядит как поломка.

Исправим `importRecords`: пустой результат должен быть пустым списком. Замени в `import.go` строку `var accepted []Stock` на:

```go
	accepted := []Stock{}
```

Теперь ответ на пустой файл собери из результата функции. В `main.go` замени первый вызов `Encode`:

```go
	err := json.NewEncoder(os.Stdout).Encode(reply{Accepted: importRecords(nil)})
```

Запусти. Две строки изменились:

```text
принято: 0, accepted == nil: false, значение: []
{"Accepted":[]}
```

Первая — отчёт про пустой файл: срез больше не `nil`, хотя элементов в нём по-прежнему нет. Вторая — ответ поставщику: теперь это пустой список.

## Что получилось

В проекте появилась ещё одна программа. Файлы из J15 не изменились:

```text
marketplace/
├── go.mod
└── labs/
    ├── inventory/     ← журнал движений из J15, без изменений
    └── zero/          ← программа этого урока
        ├── find.go
        ├── import.go
        ├── main.go
        ├── reply.go
        └── stock.go
```

Итоговый `labs/zero/import.go`:

```go
package main

import "strconv"

// importRecords превращает строки файла поставки в карточки склада.
func importRecords(records [][]string) []Stock {
	accepted := []Stock{}
	for _, record := range records {
		n, err := strconv.ParseInt(record[1], 10, 64)
		if err != nil {
			continue
		}
		accepted = append(accepted, Stock{SKU: record[0], Quantity: n})
	}
	return accepted
}
```

Итоговый `labs/zero/main.go`:

```go
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	var empty Stock
	fmt.Printf("нулевое значение: %+v\n", empty)
	fmt.Println("артикул пустой:", empty.SKU == "")
	fmt.Println("количество:", empty.Quantity)

	var records [][]string // пустой файл: строк нет
	accepted := importRecords(records)
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)
	for _, item := range accepted {
		fmt.Println("принят:", item.SKU, item.Quantity)
	}
	fmt.Println("отчёт закончен")

	accepted = []Stock{}
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)

	records = [][]string{{"A", "2"}, {"C", "3"}}
	accepted = importRecords(records)
	fmt.Printf("принято: %d, accepted == nil: %t, значение: %v\n", len(accepted), accepted == nil, accepted)

	var prices map[string]int64 // файл цен пустой: словарь не создан
	fmt.Println("цен в словаре:", len(prices))
	fmt.Println("цена A:", prices["A"])
	price, ok := prices["A"]
	fmt.Println("цена A:", price, "известна:", ok)

	item := find(accepted, "B")
	fmt.Println("указатель равен nil:", item == nil)
	if item == nil {
		fmt.Println("карточки B нет")
	} else {
		fmt.Println("нашли:", item.SKU, item.Quantity)
	}

	err := json.NewEncoder(os.Stdout).Encode(reply{Accepted: importRecords(nil)})
	if err != nil {
		panic(err)
	}
	err = json.NewEncoder(os.Stdout).Encode(reply{Accepted: []Stock{}})
	if err != nil {
		panic(err)
	}
}
```

Сводка: что можно и чего нельзя с пустыми значениями.

| Значение | `len` | `range` | `append` | Паника |
|---|---|---|---|---|
| Нулевая структура | — | — | — | Не возникает: поля пустые, но читать их можно |
| `nil`-срез | `0` | ноль шагов | работает | чтение или запись по индексу |
| `nil`-словарь | `0` | ноль шагов | — | запись по ключу |
| `nil`-указатель | — | — | — | чтение поля |

Проверь себя:

- [ ] `go run ./labs/zero` печатает отчёт без паники и заканчивается двумя строками JSON.
- [ ] `go run ./labs/inventory` печатает отчёт из J15 без изменений.
- [ ] Ты объясняешь, почему `Quantity` равное `0` не говорит, что карточка пуста.
- [ ] Ты объясняешь, чем `nil`-срез отличается от `[]Stock{}` и где это видно.
- [ ] Ты объясняешь, зачем у чтения из словаря нужен второй результат `ok`.
- [ ] Ты видел две паники на пустых значениях: поле `nil`-указателя и запись в `nil`-словарь. Третью ты помнишь из J08: чтение по несуществующему индексу.

## Навигация

[← J15 · Учёт операций и денег](../J15-учёт-операций-и-денег/01-Теория%20(Учёт%20операций%20и%20денег).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Нулевые%20значения%20и%20nil).md)
