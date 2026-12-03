# Этап 01 — Каркас сервиса и HTTP-контракт

**Статус:** `pending`

---

## 1. Цель и границы этапа

Создать минимально рабочий HTTP-сервис на чистой стандартной библиотеке Go: запустить слушатель, реализовать эндпоинт `GET /healthz` для проверки живости и обработать входной JSON для `POST /metrics`. На неверный ввод сервис обязан возвращать `400 Bad Request` с понятным сообщением. На этом этапе **не нужно** сохранять метрики, запускать goroutines, подключать Redis, считать аналитику или добавлять какие-либо фреймворки.

### Не входит в этап

- Сохранение/кэширование данных (Redis, файловые хранилища).
- Обработка через goroutines и channels (этап 03).
- Аналитика: rolling average, z-score (этап 02).
- Prometheus-метрики приложения (этап 06).
- Контейнеризация, Kubernetes, Docker (Часть 2).

---

## 2. Связанные файлы, пакеты и зависимости

### Существующие файлы (читать, не изменять)

| Файл | Назначение |
|---|---|
| `docs/task.md` | Общее задание и критерии оценивания |
| `docs/plan.md` | Этап 01 (строки 25–29), общие решения |
| `go.mod` | Модуль `go-microservice-ai-optimization`, директива `go 1.27.4`. **Не перезаписывать.** |
| `AGENTS.md` | Правила написания кода и протокол выполнения |

### Создаваемые файлы

| Файл | Назначение |
|---|---|
| `cmd/server/main.go` | Точка входа: парсинг порта, запуск HTTP-сервера, регистрация маршрутов |
| `internal/http/server.go` | Структура `Server`, метод `ServeHTTP` / `SetupRoutes`, реализация `HandleHealthz` и `HandlePostMetrics` |
| `internal/http/metrics_request.go` | Структура `MetricsRequest` с полями `Timestamp`, `CPU`, `RPS` и функция `ParseMetricsRequest` для разбора и валидации JSON |
| `internal/http/metrics_request_test.go` | Юнит-тесты `ParseMetricsRequest` — валидный, нулевой, невалидный ввод |
| `internal/http/healthz_test.go` | Юнит-тесты `HandleHealthz` — метод GET возвращает 200, другие методы — 405 |
| `internal/http/server_test.go` | Интеграционный HTTP-тест: POST /metrics с валидным и невалидным JSON через `httptest` |

### Внешние зависимости

- Только стандартная библиотека: `net/http`, `encoding/json`, `fmt`, `log`, `os`, `time`, `io`, `testing`, `net/http/httptest`.
- Никаких внешних модулей не добавлять.

---

## 3. Формат входных данных

### GET /healthz

- **Ответ на GET:** `200 OK`, тело `{"status":"ok"}`, заголовок `Content-Type: application/json`.
- **Ответ на другие методы (POST, PUT, DELETE):** `405 Method Not Allowed`.

### POST /metrics

Принимаемый JSON-объект:

```json
{
  "timestamp": "2026-01-15T10:30:00Z",
  "cpu": 45.5,
  "rps": 120.0
}
```

| Поле | Тип | Ограничения | Обязательность |
|---|---|---|---|
| `timestamp` | `string` (RFC 3339) | Должен парситься `time.Parse(time.RFC3339)` | Да |
| `cpu` | `float64` | Диапазон `[0, 100]` включительно | Да |
| `rps` | `float64` | Неотрицательное: `rps >= 0` | Да |

**Валидация и ошибки:**

| Ошибка | HTTP-статус | Тело ответа |
|---|---|---|
| Тело запроса пустое или не валидный JSON | `400` | `{"error":"invalid JSON"}` |
| Неизвестные поля в JSON (например, `unknown_field`) | `400` | `{"error":"unknown field: ..."} ` |
| Пропущено поле `timestamp`, `cpu` или `rps` | `400` | `{"error":"missing field: ..."} ` |
| `timestamp` не парсится как RFC 3339 | `400` | `{"error":"invalid timestamp"}` |
| `cpu < 0` или `cpu > 100` | `400` | `{"error":"cpu out of range [0, 100]"}` |
| `rps < 0` | `400` | `{"error":"rps must be non-negative"}` |

**Успешный ответ (этап 01):** `202 Accepted`, тело `{"accepted":true}`, тело не сохраняется. Подключение на этап 03.

---

## 4. Детальные шаги реализации

### Шаг 1. Проверка версии Go

1. Убедиться, что локальная версия Go соответствует или превышает директиву `go 1.27.4` в `go.mod`.
2. Выполнить `go version` и записать результат. Если версия не подходит — зафиксировать в `docs/state.md` как блокировку.

### Шаг 2. Создать пакет `internal/http/metrics_request.go`

1. Определить структуру `MetricsRequest`:

```go
type MetricsRequest struct {
    Timestamp string  `json:"timestamp"`
    CPU       float64 `json:"cpu"`
    RPS       float64 `json:"rps"`
}
```

2. Реализовать функцию `ParseMetricsRequest(r *http.Request) (*MetricsRequest, error)`:
   - Прочитать тело запроса через `io.ReadAll(r.Body)` (лимит — 4 КБ, чтобы защитить от больших тел).
   - Распарсить JSON через `json.Unmarshal` с `DisallowUnknownFields()`.
   - Проверить наличие всех трёх полей (использовать `time.Parse` для `timestamp`).
   - Проверить `cpu >= 0 && cpu <= 100`.
   - Проверить `rps >= 0`.
   - Возвращать осмысленную ошибку для каждого случая.

3. Написать юнит-тесты в `internal/http/metrics_request_test.go`:
   - **Тест 1: `TestParseMetricsRequest_Valid`** — полный валидный JSON, ожидаем nil-ошибку.
   - **Тест 2: `TestParseMetricsRequest_ZeroRPS`** — `"rps": 0`, допустимо, ошибка nil.
   - **Тест 3: `TestParseMetricsRequest_ZeroCPU`** — `"cpu": 0`, допустимо, ошибка nil.
   - **Тест 4: `TestParseMetricsRequest_EmptyBody`** — пустое тело, ошибка содержит `invalid JSON`.
   - **Тест 5: `TestParseMetricsRequest_BadJSON`** — `"not json"`, ошибка содержит `invalid JSON`.
   - **Тест 6: `TestParseMetricsRequest_MissingField`** — `"timestamp": "2026-01-01T00:00:00Z"` без `cpu` и `rps`, ошибка содержит `missing field`.
   - **Тест 7: `TestParseMetricsRequest_CPUOutOfRange`** — `"cpu": 101`, ошибка содержит `cpu out of range`.
   - **Тест 8: `TestParseMetricsRequest_NegativeRPS`** — `"rps": -1`, ошибка содержит `rps must be non-negative`.
   - **Тест 9: `TestParseMetricsRequest_InvalidTimestamp`** — `"timestamp": "not-a-date"`, ошибка содержит `invalid timestamp`.
   - **Тест 10: `TestParseMetricsRequest_UnknownField`** — `"extra": 123`, ошибка содержит `unknown field`.

### Шаг 3. Создать пакет `internal/http/server.go`

1. Определить структуру `Server`:

```go
type Server struct {
    Addr string
    mux  *http.ServeMux
}
```

2. Реализовать методы:

```go
func NewServer(addr string) *Server
func (s *Server) SetupRoutes()
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request)
func (s *Server) HandleHealthz(w http.ResponseWriter, r *http.Request)
func (s *Server) HandlePostMetrics(w http.ResponseWriter, r *http.Request)
```

3. `HandleHealthz`:
   - Проверить `r.Method == http.MethodGet`; иначе `405`.
   - Записать `Content-Type: application/json`, статус `200`, тело `{"status":"ok"}`.

4. `HandlePostMetrics`:
   - Вызвать `ParseMetricsRequest(r)`.
   - При ошибке — записать `400` и JSON-тело с `{"error":"..."}`.
   - При успехе — записать `202 Accepted` и `{"accepted":true}`.

5. `SetupRoutes`:
   - Зарегистрировать `GET /healthz -> HandleHealthz`.
   - Зарегистрировать `POST /metrics -> HandlePostMetrics`.
   - Опционально: зарегистрировать fallback для несуществующих путей с `404`.

6. Написать тесты `internal/http/healthz_test.go` и `internal/http/server_test.go`:
   - **Тест A: `TestHandleHealthz_Get`** — `GET /healthz` через `httptest`, ожидаем 200 и `{"status":"ok"}`.
   - **Тест B: `TestHandleHealthz_Post`** — `POST /healthz`, ожидаем 405.
   - **Тест C: `TestHandlePostMetrics_Valid`** — `POST /metrics` с валидным JSON, ожидаем 202.
   - **Тест D: `TestHandlePostMetrics_InvalidJSON`** — `POST /metrics` с `"xyz"`, ожидаем 400.
   - **Тест E: `TestHandlePostMetrics_CPUOutOfRange`** — `POST /metrics` с `"cpu": -5`, ожидаем 400.
   - **Тест F: `TestHandlePostMetrics_NegativeRPS`** — `POST /metrics` с `"rps": -10`, ожидаем 400.
   - **Тест G: `TestHandlePostMetrics_MissingFields`** — `POST /metrics` с пустым `{}`, ожидаем 400.

### Шаг 4. Создать точку входа `cmd/server/main.go`

1. Создать пакет `main`.
2. Прочитать порт из переменной окружения `PORT` (по умолчанию `8080`).
3. Создать `http.Server{Addr: addr, Handler: server}`.
4. Запустить `server.ListenAndServe()` в горутине.
5. Обработать сигнал `os.Interrupt` (SIGINT) для graceful shutdown через `server.Shutdown(ctx)`.

### Шаг 5. Проверки

Выполнить последовательно:

```bash
# 1. Форматирование
gofmt -l -d cmd/server/ internal/

# 2. Компиляция
go build ./...

# 3. Юнит-тесты (без race, так как нет асинхронности)
go test ./internal/http/ -v -cover

# 4. Гонки (на всякий случай — всё ещё чисто синхронно)
go test -race ./internal/http/ -v
```

Все команды должны завершиться без ошибок.

---

## 5. Критерии приёмки

| # | Критерий | Статус |
|---|---|---|
| 1 | `go version` >= `go 1.27.4` | ☐ |
| 2 | `go build ./...` завершается без ошибок | ☐ |
| 3 | `gofmt -l` не выводит файлов (все файлы отформатированы) | ☐ |
| 4 | `GET /healthz` возвращает `200 OK`, `{"status":"ok"}`, `Content-Type: application/json` | ☐ |
| 5 | `POST /healthz` возвращает `405 Method Not Allowed` | ☐ |
| 6 | Валидный `POST /metrics` с полными полями возвращает `202 Accepted` | ☐ |
| 7 | `POST /metrics` с `rps: 0` (нулевой RPS) возвращает `202 Accepted` | ☐ |
| 8 | `POST /metrics` с `cpu: 0` и `cpu: 100` (граничные значения) возвращают `202 Accepted` | ☐ |
| 9 | `POST /metrics` с невалидным JSON возвращает `400` | ☐ |
| 10 | `POST /metrics` с `cpu < 0` или `cpu > 100` возвращает `400` | ☐ |
| 11 | `POST /metrics` с `rps < 0` возвращает `400` | ☐ |
| 12 | `POST /metrics` с пропущенным полем (`timestamp`, `cpu` или `rps`) возвращает `400` | ☐ |
| 13 | `POST /metrics` с невалидным timestamp возвращает `400` | ☐ |
| 14 | `POST /metrics` с неизвестными полями возвращает `400` | ☐ |
| 15 | Все юнит-тесты в `go test ./internal/http/ -v` проходят | ☐ |
| 16 | `go test -race ./internal/http/ -v` не выявляет гонок | ☐ |
| 17 | Нет внешних зависимостей в `go.mod` | ☐ |
| 18 | Сервис не содержит аналитики, Redis, goroutines-обработчиков | ☐ |

---

## 6. Тест-кейсы (детализация)

### Юнит-тесты `ParseMetricsRequest`

| № | Имя теста | Входные данные | Ожидаемый результат |
|---|---|---|---|
| U1 | `TestParseMetricsRequest_Valid` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":100.0}` | `err == nil`, поля заполнены |
| U2 | `TestParseMetricsRequest_ZeroRPS` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":50.0,"rps":0}` | `err == nil` |
| U3 | `TestParseMetricsRequest_ZeroCPU` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":0,"rps":100}` | `err == nil` |
| U4 | `TestParseMetricsRequest_CPUMax` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":100,"rps":100}` | `err == nil` |
| U5 | `TestParseMetricsRequest_EmptyBody` | `` (пустая строка) | `err != nil`, содержит `invalid JSON` |
| U6 | `TestParseMetricsRequest_BadJSON` | `{"not valid json` | `err != nil`, содержит `invalid JSON` |
| U7 | `TestParseMetricsRequest_MissingCPU` | `{"timestamp":"2026-01-15T10:30:00Z","rps":100}` | `err != nil`, содержит `missing field` |
| U8 | `TestParseMetricsRequest_CPUOutOfRange` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":101,"rps":100}` | `err != nil`, содержит `cpu out of range` |
| U9 | `TestParseMetricsRequest_CPUNegative` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":-1,"rps":100}` | `err != nil`, содержит `cpu out of range` |
| U10 | `TestParseMetricsRequest_NegativeRPS` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":-1}` | `err != nil`, содержит `rps must be non-negative` |
| U11 | `TestParseMetricsRequest_InvalidTimestamp` | `{"timestamp":"yesterday","cpu":50,"rps":100}` | `err != nil`, содержит `invalid timestamp` |
| U12 | `TestParseMetricsRequest_UnknownField` | `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100,"extra":1}` | `err != nil`, содержит `unknown field` |
| U13 | `TestParseMetricsRequest_RFC3339Nano` | `{"timestamp":"2026-01-15T10:30:00.123456789Z","cpu":50,"rps":100}` | `err == nil` (RFC 3339 поддерживает наносекунды) |

### HTTP-тесты (через `httptest`)

| № | Имя теста | Метод + тело | Ожидаемый статус |
|---|---|---|---|
| H1 | `TestHandleHealthz_Get` | `GET /healthz` | `200` |
| H2 | `TestHandleHealthz_Post` | `POST /healthz` | `405` |
| H3 | `TestHandlePostMetrics_Valid` | `POST /metrics`, валидный JSON | `202` |
| H4 | `TestHandlePostMetrics_BodyTooLarge` | `POST /metrics`, тело 10 МБ | `400` (лимит чтения) |
| H5 | `TestHandlePostMetrics_EmptyBody` | `POST /metrics`, `` | `400` |
| H6 | `TestHandlePostMetrics_CPUBoundaryLow` | `POST /metrics`, `"cpu": 0` | `202` |
| H7 | `TestHandlePostMetrics_CPUBoundaryHigh` | `POST /metrics`, `"cpu": 100` | `202` |
| H8 | `TestHandlePostMetrics_UnknownField` | `POST /metrics`, `"extra": 1` | `400` |

---

## 7. Команды проверки

```bash
# Форматирование (не должно выводить файлов)
gofmt -l ./...

# Исправление форматирования (на случай если есть)
gofmt -w ./...

# Компиляция всего
go build ./...

# Запуск юнит-тестов с покрытием
go test ./internal/http/ -v -cover

# Проверка на гонки (чисто синхронно, но на всякий случай)
go test -race ./internal/http/ -v

# Быстрый smoke-тест сервиса вручную:
# go run cmd/server/main.go &
# curl -s http://localhost:8080/healthz
# curl -s -X POST http://localhost:8080/metrics -d '{"timestamp":"2026-01-01T00:00:00Z","cpu":50,"rps":100}'
# curl -s -X POST http://localhost:8080/metrics -d 'bad'
# curl -s -X POST http://localhost:8080/metrics -d '{"timestamp":"bad","cpu":50,"rps":100}'
# kill %1
```

---

## 8. Ограничения, риски и блокеры

### Ограничения

- Используется **только** стандартная библиотека. Никаких внешних зависимостей.
- `DisallowUnknownFields()` требует Go 1.18+ (подтверждено для директивы `go 1.27.4`).
- Лимит чтения тела — 4 КБ (`io.LimitedReader`): защищает от DoS, но для этого этапа достаточен.

### Риски

| Риск | Вероятность | Митигация |
|---|---|---|
| Локальная версия Go < `1.27.4` | Средняя | Если версия ниже — записать в `docs/state.md`, запросить обновление Go; использовать `GOFLAGS=-tags=skip_version_check` для локальной сборки, но отметить блокировку. |
| `json.Unmarshal` с `DisallowUnknownFields()` не обнаруживает поля с нулевыми значениями | Низкая | `DisallowUnknownFields()` проверяет ключи JSON, а не нулевые значения Go-полей — это корректное поведение. |
| RFC 3339 парсер принимает «мягкие» форматы (например, `2026-01-15T10:30:00`) | Низкая | `time.Parse(time.RFC3339)` требует суффикс зоны — `Z` или `+HH:MM`. Для строгости можно использовать `time.RFC3339Nano` и затем дополнительно валидировать. |

### Блокеры

- **Версия Go:** Если `go version` показывает версию ниже `1.27.4`, этап блокируется до обновления. Зафиксировать в `docs/state.md`.

---

## 9. Итоговый чеклист

- [ ] `go version` подтверждает `go 1.27.4` или выше
- [ ] Созданы: `cmd/server/main.go`, `internal/http/server.go`, `internal/http/metrics_request.go`, `internal/http/metrics_request_test.go`, `internal/http/healthz_test.go`, `internal/http/server_test.go`
- [ ] `gofmt -l ./...` не выводит файлов
- [ ] `go build ./...` проходит без ошибок
- [ ] `go test ./internal/http/ -v -cover` — все 15+ тестов проходят
- [ ] `go test -race ./internal/http/ -v` — гонок нет
- [ ] `docs/plan.md` обновлён: статус этапа 01 → `completed`
- [ ] `docs/state.md` создан/обновлён с кратким отчётом
