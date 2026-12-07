---
уровень: "Junior"
урок: "J18"
тема: "HTTP и JSON"
тип: "Задачник"
aliases:
  - "J18 Задачник — HTTP и JSON"
tags:
  - "курс/junior"
  - "материал/задачник"
  - "тема/api"
---

# J18. HTTP и JSON · Задачник

[Junior](../README.md) · [Теория](01-Теория%20(HTTP%20и%20JSON).md) → [Практика](02-Практика%20(HTTP%20и%20JSON).md) → [Домашнее задание](03-Домашнее-задание%20(HTTP%20и%20JSON).md) → **Задачник**

## Задача

Три задания — части одной программы. Заведи для них отдельную папку с файлом `go.mod` и сложи решение в один файл `main.go`. Способ проверки — в разборе: программа отправляет каждый запрос из таблиц и печатает ответ.

### 1. Следующий номер

Табло электронной очереди читает `GET /next`. Сделай обработчик, который получает очередь номеров `[]int` и показывает первый номер в JSON. Запрос только читает очередь. Когда очередь пуста, ответ имеет статус `204` и пустое тело. Для любого метода кроме GET верни `405` и заголовок `Allow: GET`, даже если очередь пуста.

### 2. Прими заявку на проверку лампы

На `POST /lamps` приходит объект JSON с положительной целой мощностью `watts`.
Верни `202`, `Content-Type: application/json` и объект с этой мощностью.
Пропущенное поле, неположительное число, неправильный тип и лишний объект после первого дают `400`.
Любой другой метод получает `405` и `Allow: POST` до чтения тела.
В этом упражнении входные тела короткие, а данные нигде не сохраняются.

### 3. Прочитай отчёт о свободных ячейках

Напиши `readFree(resp *http.Response) (int, error)` для клиента.
На статусе `200` прочитай объект JSON и верни неотрицательное целое поле `free`.
Ноль означает, что места закончились. Пропущенное поле, `null` и отрицательное значение считаются ошибками.
Для любого другого статуса верни ошибку со статусом, даже если тело похоже на успешное.
Функция отвечает за закрытие `resp.Body` на всех путях.

## Примеры

### Следующий номер

| Метод | Очередь | Статус | Что проверить |
|---|---|---:|---|
| GET | `[17, 23]` | 200 | `Content-Type: application/json`, тело содержит `{"number":17}` |
| GET | `[]` | 204 | Тело пустое |
| POST | `[]` | 405 | `Allow: GET` |

Отправь GET дважды подряд с очередью `[17, 23]`: оба ответа должны показать 17, потому что запрос только читает очередь. Пустую очередь проверь отдельно.

### Заявка на проверку

| Метод | Тело | Статус | Что проверить |
|---|---|---:|---|
| POST | `{"watts":60}` | 202 | JSON содержит `{"watts":60}` |
| POST | `{"watts":0}` | 400 | Ошибка мощности |
| POST | `{"watts":"60"}` | 400 | Ошибка типа |
| POST | `{"watts":60}{}` | 400 | Два объекта отвергнуты |
| GET | `{"watts":60}` | 405 | `Allow: POST` |

### Отчёт о ячейках

| Статус | Тело | Результат |
|---:|---|---|
| 200 | `{"free":4}` | 4 и отсутствие ошибки |
| 200 | `{"free":0}` | 0 и отсутствие ошибки |
| 200 | `{}` | Ошибка поля |
| 200 | `{"free":null}` | Ошибка поля |
| 200 | `{"free":-1}` | Ошибка поля |
| 503 | `{"free":4}` | Ошибка HTTP 503 |

<details>
<summary>Разбор решения</summary>

Для всего файла нужны пакеты `encoding/json`, `fmt`, `io`, `log`, `net/http`, `net/http/httptest` и `strings`. Сначала — три функции по заданиям. Программа проверки — в конце разбора.

### 1. Следующий номер

Функция `nextTicket` возвращает обработчик, который видит переданный срез. Его можно зарегистрировать вызовом `http.HandleFunc("/next", nextTicket([]int{17, 23}))`.

```go
func nextTicket(queue []int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "ожидается GET", http.StatusMethodNotAllowed)
			return
		}
		if len(queue) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]int{"number": queue[0]}); err != nil {
			log.Print(err)
		}
	}
}
```

Проверка метода стоит первой. Поэтому POST к пустой очереди получает `405`.
При пустой очереди обработчик завершает работу сразу после `WriteHeader`. Иначе запись JSON попыталась бы прочитать первый элемент пустого среза, а его нет.
На успешном пути тип содержимого задаётся до записи: заголовок нельзя поменять после того, как ответ ушёл.
`Encode` отправляет объект с первым номером и добавляет перевод строки.

Ответы программы проверки на строки таблицы:

```text
GET /next : 200, тип=application/json, Allow=, тело="{\"number\":17}"
GET /next : 200, тип=application/json, Allow=, тело="{\"number\":17}"
GET /next : 204, тип=, Allow=, тело=""
POST /next : 405, тип=text/plain; charset=utf-8, Allow=GET, тело="ожидается GET"
```

- Первые две строки — два GET подряд. Обе возвращают 17: запрос читает очередь и ничего из неё не убирает.
- Третья строка — GET к пустой очереди. Статус `204`, тело пустое, тип содержимого не задан.
- Четвёртая строка — POST к пустой очереди. Статус `405` и `Allow: GET`, хотя очередь пуста: метод проверяется первым.

### 2. Заявка на проверку

```go
func registerLamp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}

	var input struct{ Watts int }
	body, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(body, &input) != nil || input.Watts <= 0 {
		http.Error(w, "укажи положительную мощность", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	if err := json.NewEncoder(w).Encode(map[string]int{"watts": input.Watts}); err != nil {
		log.Print(err)
	}
}
```

Сначала проверяется метод. Так ответ `405` не зависит от тела: тело ещё не читалось.
`Unmarshal` разбираёт всё тело сразу. Второй объект после первого он считает ошибкой.
Строка `"60"` не подходит полю типа `int`, поэтому разбор тоже заканчивается ошибкой.
`Content-Type` выставляется до `WriteHeader`: после фиксации статуса заголовки уже отправлены.

Ответы программы проверки на строки таблицы:

```text
POST /lamps {"watts":60}: 202, тип=application/json, Allow=, тело="{\"watts\":60}"
POST /lamps {"watts":0}: 400, тип=text/plain; charset=utf-8, Allow=, тело="укажи положительную мощность"
POST /lamps {"watts":"60"}: 400, тип=text/plain; charset=utf-8, Allow=, тело="укажи положительную мощность"
POST /lamps {"watts":60}{}: 400, тип=text/plain; charset=utf-8, Allow=, тело="укажи положительную мощность"
GET /lamps {"watts":60}: 405, тип=text/plain; charset=utf-8, Allow=POST, тело="ожидается POST"
```

- Первая строка — число 60 вошло. Статус `202`, тип содержимого JSON, тело повторяет мощность.
- Вторая строка — мощность 0. Разбор прошёл, а проверка `input.Watts <= 0` не прошла.
- Третья строка — мощность записана строкой. `Unmarshal` не смог записать строку в поле `int`.
- Четвёртая строка — два объекта подряд. `Unmarshal` ждёт один объект на всё тело и останавливается на втором.
- Пятая строка — GET с тем же телом. Метод не подходит: `405` и `Allow: POST`.
- У всех отказов тип `text/plain; charset=utf-8`. Его ставит `http.Error`.

### 3. Отчёт клиента

```go
func readFree(resp *http.Response) (int, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	var report map[string]*int
	if err := json.Unmarshal(body, &report); err != nil {
		return 0, err
	}

	free, ok := report["free"]
	if !ok || free == nil || *free < 0 {
		return 0, fmt.Errorf("нет корректного поля free")
	}
	return *free, nil
}
```

`defer` ставит закрытие тела первой строкой. Оно сработает на каждом пути выхода.
При `503` ошибка собирается из статуса, а тело не разбирается.
Словарь хранит указатели на целые числа. Для `{"free":0}` указатель есть и ведёт на ноль. Для `null` указатель пустой.
Вместе с признаком «ключ есть» это отделяет ноль от отсутствующего значения.

Ответы программы проверки на строки таблицы:

```text
200 {"free":4}: free=4, err=<nil>
200 {"free":0}: free=0, err=<nil>
200 {}: free=0, err=нет корректного поля free
200 {"free":null}: free=0, err=нет корректного поля free
200 {"free":-1}: free=0, err=нет корректного поля free
503 {"free":4}: free=0, err=HTTP 503
```

- Первые две строки — статус `200`, поле на месте. Оба числа вернулись с пустой ошибкой: ноль здесь законное значение.
- Третья строка — поля `free` нет. Ключа в словаре нет, и `ok` равен `false`.
- Четвёртая строка — `null`. Ключ есть, но указатель пустой.
- Пятая строка — отрицательное число. Указатель есть, а значение меньше нуля.
- Шестая строка — статус `503`. Вернулась ошибка со статусом.

### Как проверить

Добавь в тот же файл `main` и помощника `ask`. Они запускают сервер для каждого задания и отправляют все запросы из таблиц.

```go
// ask отправляет запрос на стенд и печатает ответ.
func ask(server *httptest.Server, method, path, body string) {
	req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s %s %s: %d, тип=%s, Allow=%s, тело=%q\n", method, path, body, resp.StatusCode,
		resp.Header.Get("Content-Type"), resp.Header.Get("Allow"), strings.TrimSpace(string(raw)))
}

func main() {
	queue := httptest.NewServer(nextTicket([]int{17, 23}))
	ask(queue, http.MethodGet, "/next", "")
	ask(queue, http.MethodGet, "/next", "")
	queue.Close()

	empty := httptest.NewServer(nextTicket([]int{}))
	ask(empty, http.MethodGet, "/next", "")
	ask(empty, http.MethodPost, "/next", "")
	empty.Close()

	lamps := httptest.NewServer(http.HandlerFunc(registerLamp))
	for _, body := range []string{`{"watts":60}`, `{"watts":0}`, `{"watts":"60"}`, `{"watts":60}{}`} {
		ask(lamps, http.MethodPost, "/lamps", body)
	}
	ask(lamps, http.MethodGet, "/lamps", `{"watts":60}`)
	lamps.Close()

	for _, tc := range []struct {
		status int
		body   string
	}{
		{200, `{"free":4}`},
		{200, `{"free":0}`},
		{200, `{}`},
		{200, `{"free":null}`},
		{200, `{"free":-1}`},
		{503, `{"free":4}`},
	} {
		cells := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		resp, err := http.Get(cells.URL)
		if err != nil {
			log.Fatal(err)
		}
		free, err := readFree(resp)
		fmt.Printf("%d %s: free=%d, err=%v\n", tc.status, tc.body, free, err)
		cells.Close()
	}
}
```

В проверке четыре новых вызова. Все они из стандартной библиотеки.

- `httptest.NewServer(обработчик)` запускает настоящий сервер на свободном локальном порту. Адрес лежит в `server.URL`, а `server.Close()` останавливает сервер.
- `http.NewRequest(method, адрес, тело)` собирает запрос с нужным методом. Тело передаётся через `strings.NewReader`: так строка получает тип `io.Reader`, как в J14.
- `http.DefaultClient.Do(запрос)` отправляет запрос и возвращает ответ. `http.Get(адрес)` делает то же для GET без тела.
- `resp.Header.Get("Allow")` читает один заголовок ответа.

Для третьего задания сервер каждый раз отвечает заданным статусом и телом. Так `readFree` получает все шесть строк таблицы.

Запусти из папки с файлами:

```sh
go run .
```

Программа печатает строки трёх блоков выше, по порядку заданий.

</details>

## Навигация

[← Домашнее задание](03-Домашнее-задание%20(HTTP%20и%20JSON).md) · [Далее · J18a · Первые запросы в SQLite](../J18a-первые-запросы-в-sqlite/01-Теория%20(Первые%20запросы%20в%20SQLite).md)
