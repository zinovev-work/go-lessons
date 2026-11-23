---
уровень: "Senior"
урок: "S03a"
тема: "Каталог в Kubernetes"
тип: "Практика"
проект: маркетплейс
aliases:
  - "S03a Практика — Каталог в Kubernetes"
tags:
  - "курс/senior"
  - "материал/практика"
---

# S03a. Каталог в Kubernetes · Практика

[Senior](../README.md) · [Теория](01-Теория%20(Каталог%20в%20Kubernetes).md) → **Практика** → [Домашнее задание](03-Домашнее-задание%20(Каталог%20в%20Kubernetes).md)

## Что проверяем

Гипотеза: при двух готовых репликах и общем состоянии удаление одного Pod оставит путь через
Service доступным. Предскажи изменение UID экземпляра и HTTP-результата, затем проверь запросы
во время замены. Только после этого испытывай общий отказ БД, при котором обе реплики теряют
готовность.

## С чего начинаем

Возьми тег каталога и файл init.sql из SHOP_NET, подготовленные в S02–S03. Образ инвестора тоже уже
собран по домашней работе. Схемы заказа и ключа повтора были добавлены в Middle. Все ресурсы
этой главы создаются в новом кластере и новых пространствах имён. Нужны Docker, kind и kubectl.
Образы postgres:17 и nginx:1.28-alpine будут загружены узлом при первом запуске.

```sh
# Из терминала S03. Нужны kind 0.27 и kubectl 1.32.
export KUBECONFIG="$NET/kubeconfig"
export CLUSTER="$RUN"
kind create cluster --name "$CLUSTER" --image kindest/node:v1.32.2 \
  --kubeconfig "$KUBECONFIG" --wait 2m
# Выбираем платформу Docker-узла. Одна платформа в архиве нужна containerd.
arch=$(docker version --format '{{.Server.Arch}}')
for project in shop invest; do
  docker image save --platform "linux/$arch" -o "$NET/$project.tar" "$RUN-$project:lab"
  kind load image-archive "$NET/$project.tar" --name "$CLUSTER"
done
python3 "$TOOLS/cluster.py" "$SHOP_NET" "$RUN-shop" marketplace
kubectl config set-context --current --namespace="$RUN-shop"
```

## Шаг 1. Проследи путь данных

[Подготовка кластера](../сеть/cluster.py) создаёт одноразовый Pod базы, отдельный Service db и
загружает init.sql из выбранного проекта. До применения схемы скрипт ждёт готовности PostgreSQL.
Данные живут в этом Pod. При удалении реплики приложения они сохраняются, при удалении Pod базы
лаборатория теряет их.

```sh
kubectl get deploy,pods,service
kubectl get endpointslice -l kubernetes.io/service-name=catalog -o wide
kubectl exec db -- psql -XAt -U postgres -c "SELECT sku,price_kopecks,stock FROM products WHERE sku='A'"
kubectl exec observer -- curl -si http://catalog:8080/products/A
```

```text
A|125|10
```

Чтение из другого Pod обращается к Service. Port-forward на Deployment выбирает один Pod и может оборваться при его удалении. Уточняй, какой из двух путей измеряет клиент. Здесь для наблюдения используется контейнер observer.

## Шаг 2. Посмотри пробы и время выхода

Прочитай применённый Deployment. HTTP-readiness обращается к /products/A, поэтому строка
действительно должна существовать. Для производства выбери условие, при котором корректный
пустой каталог останется готовым. Liveness проверяет только TCP-сокет. У процесса есть пять
секунд preStop, чтобы сведения об исключении адреса дошли до клиентов. После сигнала приложение
дожидается активных запросов до своего предела.

```sh
kubectl get deployment catalog -o yaml
kubectl get pods -l app=catalog -o custom-columns=NAME:.metadata.name,UID:.metadata.uid
kubectl get service catalog -o yaml
```

В PodTemplate requests=100m и 32Mi, limits=500m и 128Mi. Это границы каждой копии приложения. Имена узлов, IP и UID станут другими в следующем кластере. Для отчёта сохрани пары UID до и после.

### Сопоставь манифест с наблюдением

Внутри Deployment ответственность за разные отказы разделена между двумя пробами. Вот
фрагмент PodTemplate, который создал скрипт для магазина. Его можно найти в выводе
`kubectl get deployment catalog -o yaml`.

```yaml
readinessProbe:
  httpGet: {path: /products/A, port: 8080}
  periodSeconds: 1
  failureThreshold: 2
livenessProbe:
  tcpSocket: {port: 8080}
  periodSeconds: 10
lifecycle:
  preStop:
    sleep: {seconds: 5}
```

Если два чтения не прошли подряд, реплика теряет готовность. Пока сокет слушает,
проверка жизни успешна. Задержка preStop начинается, когда kubelet завершает Pod;
это отдельное событие, которое в опыте вызывает удаление экземпляра. Во время простой
потери готовности работающий процесс не проходит через preStop. Для чисел в таблице
важно, какая из этих ветвей действительно была пройдена.

У Service selector — `app: catalog`, port и targetPort — 8080. Для инвестора selector
отличается. Проверить привязку к текущим экземплярам удобно через EndpointSlice.

```sh
kubectl get svc catalog -o jsonpath='{.spec.selector}{"\n"}{.spec.ports}{"\n"}'
kubectl get pods -l app=catalog --show-labels
```

## Шаг 3. Удали один экземпляр под наблюдением

[Наблюдатель](../сеть/rollout.py) читает тело до удаления, затем запрашивает тело при каждой
проверке готовности Deployment. Он ожидает новый UID, удаление старого и восстановление числа
готовых реплик. Нарушение равенства тела или ошибка запроса делают проверку красной.

```sh
python3 "$TOOLS/rollout.py" "$RUN-shop" marketplace
```

```text
before {'sku': 'A', 'price_kopecks': 125, 'stock': 10} ready 2
during samples 61 errors 0 after {'sku': 'A', 'price_kopecks': 125, 'stock': 10} ready 2
```

Здесь использовалась свежая база из init.sql с десятью единицами A. Количество выборок зависит от распространения состояния. Между запросами этой проверки проходят вызовы kubectl; миллисекундный разрыв мог попасть в промежуток.

## Эксперимент с преждевременным выходом

В отдельной серии после нагрузки (остаток 9773) без задержки preStop встретился тайм-аут curl. Отказ длился достаточно,
чтобы попасть в выборку, при этом все данные после замены совпали. Измерение доступности до и
после пропустило бы этот интервал.

```text
before {'sku': 'A', 'price_kopecks': 125, 'stock': 9773} ready 2
during samples 5 errors 1 after {'sku': 'A', 'price_kopecks': 125, 'stock': 9773} ready 2
```

```sh
kubectl patch deployment catalog --type=json \
  -p='[{"op":"remove","path":"/spec/template/spec/containers/0/lifecycle"}]'
kubectl rollout status deployment/catalog
python3 "$TOOLS/rollout.py" "$RUN-shop" marketplace
```

Воспроизведение отказа зависит от окна между обновлением маршрутов и завершением процесса. Приложи количество попыток и их длительность. Повтори с постоянной нагрузкой при необходимости. Для следующей части верни прежний PodTemplate.

```sh
kubectl rollout undo deployment/catalog
kubectl rollout status deployment/catalog
```

## Шаг 4. Откажи всей зависимости

[readiness.py](../сеть/readiness.py) запрещает новые подключения к одноразовой базе postgres и
закрывает её существующие соединения. Сам скрипт входит через отдельную служебную БД template1.
При возврате доступа он сверяет те же UID, счётчики рестартов и тело ответа. Во время потери
готовности ожидается ошибка через Service.

```sh
python3 "$TOOLS/readiness.py" "$RUN-shop" catalog
```

```text
ready 2 -> 0 -> 2; UIDs and restarts unchanged; restored {"sku":"A","price_kopecks":125,"stock":10}
```

## Если реплики не готовы

Пройди путь данных снизу вверх. До проверки Service убедись, что PostgreSQL
действительно читает схему и товар A.

```sh
kubectl exec db -- psql -U postgres -d postgres -Atc "SELECT sku, price_kopecks, stock FROM products WHERE sku='A'"
kubectl get pod -l app=catalog -o wide
kubectl describe deployment catalog
kubectl get events --sort-by=.lastTimestamp
```

- Отсутствие строки A объясняет 404 в readiness без поломки самого сервера. Проверь
  содержимое исходного schema.sql.
- При ошибке соединения проверь имя Service db, область имён и ключ DATABASE_URL,
  подключённый к контейнеру. Не выводи значения Secret в протокол.
- При ImagePullBackOff сравни загруженный в kind тег и image в Deployment. Образ на
  машине разработчика и образ на узле — разные хранилища.
- При Ready=2 и пустом списке готовых конечных адресов сравни labels у Pod с selector
  Service. Проверь адреса через EndpointSlice, затем повтори запрос из кластера.

## Проверь, что именно измеряла готовность

```sh
kubectl get endpointslice -l kubernetes.io/service-name=catalog \
  -o jsonpath='{range .items[*].endpoints[*]}{.targetRef.name}{" ready="}{.conditions.ready}{"\n"}{end}'
kubectl get pods -l app=catalog -o wide
```

Сопоставь targetRef c именем и IP Pod. Если при потере БД процесс всё ещё Running, но адрес с
ready=false исключён из новых маршрутов, это соответствует контракту readiness. Пользовательское
чтение в это время должно завершиться ошибкой. После восстановления проверь возвращённую строку
и время первого правильного ответа.

```text
exclusion_s=1.827 recovery_s=1.218
ready 2 -> 0 -> 2; UIDs and restarts unchanged; restored {"sku":"A","price_kopecks":125,"stock":10}
```

Отсчёт exclusion начинается перед блокировкой новых соединений. Отсчёт recovery начинается перед
возвратом доступа. В оба интервала входят опрос Kubernetes API и расписание проверок Pod.
Сохрани их рядом с периодом и порогом readiness.

## Что получилось

| Событие | До | Во время | После |
|---|---|---|---|
| Смена Pod | Две готовых реплики | Измерены тела и ошибки | Новый UID, прежний остаток |
| Потеря доступа к БД | Две готовых реплики | Ноль доступных адресов | Те же процессы, прежняя строка |

Передай S04 KUBECONFIG, RUN, NET, адрес catalog:8080 и ограничения каждого контейнера. Оставь кластер и базу работающими до конца S04. Команда kind delete cluster --name "$CLUSTER" освобождает только учебный кластер этого запуска.

## Навигация

[← S03 · Горизонтальное масштабирование](../S03-горизонтальное-масштабирование/01-Теория%20(Горизонтальное%20масштабирование).md) · [Далее · Домашнее задание](03-Домашнее-задание%20(Каталог%20в%20Kubernetes).md)
