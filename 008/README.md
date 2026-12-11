# HTTP-сервер и сервис заказов

Go 1.22+. Данные хранятся в памяти и сбрасываются при перезапуске. Runtime использует стандартную библиотеку; в тестах используется `testify/require`.

## Заказы

| Метод | Путь | Успешный ответ |
| --- | --- | --- |
| GET | `/health` | `200`, `{"status":"ok"}` |
| POST | `/api/v1/orders` | `201`, созданный заказ и заголовок `Location` |
| GET | `/api/v1/orders` | `200`, массив заказов или `[]` |
| GET | `/api/v1/orders/{id}` | `200`, заказ |
| PATCH | `/api/v1/orders/{id}/status` | `200`, обновлённый заказ |
| GET | `/api/v1/orders/{id}/history` | `200`, массив истории |

Swagger UI: **http://localhost:8080/swagger/**. Спецификация: `/openapi.yaml`, исходник — `internal/httpapi/openapi.yaml`, встроен в бинарник через `go:embed`. JS и CSS Swagger UI фиксированной версии загружаются с unpkg.com; браузеру нужен интернет.

Архитектура: `httpapi → service → OrderRepository → repository.Memory`. Зависимости передаются конструкторами. HTTP-слой разбирает JSON, сервис проверяет данные, рассчитывает стоимость и формирует историю. Репозиторий защищён `sync.RWMutex`, возвращает копии данных. Обновление статуса выполняется атомарно с проверкой перехода; ошибка не меняет заказ.

Основные файлы:
- `internal/domain/order.go` — модели и типизированная ошибка валидации;
- `internal/service/orders.go` — бизнес-правила и интерфейс репозитория на стороне потребителя;
- `internal/repository/memory.go` — хранение снимков заказов и атомарные обновления;
- `internal/httpapi/router.go` — сборка маршрутов и middleware;
- `internal/httpapi/orders.go`, `users.go` — обработчики ресурсов;
- `internal/httpapi/json.go`, `errors.go` — общий разбор JSON и преобразование ошибок в HTTP.

JSON разбирается за один проход с ограничением размера и запретом неизвестных полей. Ошибки проверяются через `errors.Is` / `errors.As`: клиент получает безопасное описание поля из `domain.ValidationError`, внутренние обёртки остаются на сервере. Сортировка списка выполняется после снятия блокировки хранилища.

Позиция содержит `name`, `quantity`, `price`. Название обрезается по краям и не может быть пустым. Список позиций непустой, количество и цена — положительные `int64`. Цена и `total_price` хранятся в копейках. Итог — сумма `price × quantity`; переполнение отклоняется. ID генерируется в формате UUIDv7, время — UTC/RFC3339.

Новый заказ получает статус `new` и первую запись истории. Разрешены только `new → processing`, `new → cancelled`, `processing → completed`, `processing → cancelled`. Повтор того же статуса и переход из конечного статуса возвращают `409`. История упорядочена от старых записей к новым. Список заказов сортируется по времени создания, при равенстве — по ID.

Ошибки: `{"error":"описание","code":"КОД"}`. `400 INVALID_JSON` — некорректный JSON, неизвестные поля, неверные типы или тело больше 1 МиБ; `400 VALIDATION_ERROR` — невалидные данные или неизвестный статус; `404 ORDER_NOT_FOUND`; `409 INVALID_STATUS_TRANSITION`; `500 INTERNAL_ERROR` — без внутренних подробностей.

```sh
curl -i localhost:8080/health
curl -i -X POST localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":1,"price":500000},{"name":"Mouse","quantity":2,"price":150000}]}'
curl -i localhost:8080/api/v1/orders
# Подставьте id созданного заказа:
curl -i localhost:8080/api/v1/orders/ORDER_ID
curl -i -X PATCH localhost:8080/api/v1/orders/ORDER_ID/status \
  -H 'Content-Type: application/json' -d '{"status":"processing"}'
curl -i localhost:8080/api/v1/orders/ORDER_ID/history
```

## Запуск

Из каталога `008`:

```sh
go run ./cmd/server
PORT=9000 go run ./cmd/server
go run ./cmd/server -port 9000
```

По умолчанию порт — `8080`. Флаг `-port` имеет приоритет над `PORT`. `SIGINT` и `SIGTERM` запускают graceful shutdown.

## API пользователей

| Метод | Путь | Успешный ответ |
| --- | --- | --- |
| GET | `/healthz` | `200`, текст `ok` |
| POST | `/users` | `200`, `{"id":"<UUIDv7>"}` |
| GET | `/users` | `200`, массив объектов `id`, `name`, `age`; `[]`, если пользователей нет |
| GET | `/users/{user_id}` | `200`, объект пользователя |
| PUT | `/users/{user_id}` | `200`, обновлённый объект пользователя |
| DELETE | `/users/{user_id}` | `204`, без тела |

`POST` и `PUT` принимают `{"name":"Alice","age":30}`. Оба поля обязательны: имя — непустая строка (пробелы по краям удаляются), возраст — целое число от нуля. Неизвестные поля, неверные типы, `null`, несколько JSON-объектов и тело более 1 МиБ отклоняются с `400`. Ошибки имеют вид `{"error":"описание","code":"КОД"}`. Для отсутствующего пользователя `GET`, `PUT` и `DELETE` возвращают `404`.

```sh
curl -i localhost:8080/healthz
curl -i -X POST localhost:8080/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Alice","age":30}'
curl -i localhost:8080/users
# Подставьте id из ответа POST:
curl -i localhost:8080/users/USER_ID
curl -i -X PUT localhost:8080/users/USER_ID \
  -H 'Content-Type: application/json' \
  -d '{"name":"Alice","age":31}'
curl -i -X DELETE localhost:8080/users/USER_ID
```

Каждый запрос получает сгенерированный `X-Request-ID`. Он добавляется в JSON-логи `slog` как `request_id`; лог запроса содержит `method`, `path`, `status`, `duration` и `duration_ms`. Логгер запроса доступен через `httpapi.Logger(ctx)`. Middleware перехватывает панику, записывает stack trace в лог и возвращает `500` без внутренних деталей. Если ответ уже отправлен частично, соединение прерывается через стандартный `http.ErrAbortHandler`. Ошибки неизвестных маршрутов (`404`) и неподдерживаемых методов (`405`) также имеют единый JSON-формат; для `405` сохраняется заголовок `Allow`.

## Проверки

```sh
go test -race ./...
go test ./...
go test ./internal/service/... -cover
go vet ./...
go build ./...
```
