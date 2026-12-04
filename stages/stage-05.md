# Этап 05 — Redis-кэш чтения `GET /analyze`

**Статус:** `pending`
**Связанный этап плана:** docs/plan.md, пункт 05
**Блокеры:** нет

---

## 1. Цель и границы

Добавить в `GET /analyze` кэширование результата анализа с одним Redis-ключом и TTL ~1 секунда. Добавить переменную окружения `CACHE_ENABLED` (по умолчанию `true`) для сравнительных прогонов без кэша.

**Не входит в этап:**
- Кэширование `POST /metrics`.
- Версионирование ключей.
- Инвалидация на запись (POST не должен трогать кэш).
- Изменение пакета `internal/analysis` или `internal/engine`.

---

## 2. Связанные файлы и зависимости

| Файл | Что меняется |
|---|---|
| `internal/redisclient/redisclient.go` | Расширение интерфейса `WindowStore`, реализация `GetCache` / `SetCache` в `RedisClient` |
| `internal/http/server.go` | Поле `cacheEnabled` в `Server`, чтение env, модификация `HandleAnalyze` |
| `internal/http/server_test.go` | Добавление `GetCache` / `SetCache` в `testWindowStore`; новые тесты кэша |
| `cmd/server/main.go` | Чтение `CACHE_ENABLED`, передача в конструктор сервера |
| `internal/redisclient/redisclient_test.go` | (опционально) mock с реализацией `GetCache`/`SetCache` для новых тестов |

**Зависимости:** `github.com/redis/go-redis/v9` уже подключён (этап 04).

---

## 3. Детальные действия

### 3.1. Расширить интерфейс `WindowStore` (файл `internal/redisclient/redisclient.go`)

Добавить два метода в интерфейс `WindowStore`:

```go
type WindowStore interface {
    UpdateAndRead(rps float64) (current float64, history []float64, err error)
    ReadWindow() ([]float64, error)
    GetCache(key string) (string, error)
    SetCache(key, value string, ttl time.Duration) error
    Close() error
    Ping() error
}
```

- `GetCache(key string) (string, error)` — читать значение по ключу (GET). Возвращать пустую строку при отсутствии ключа (не ошибку).
- `SetCache(key, value string, ttl time.Duration) error` — записывать значение с TTL (SET + EXPIRE).

### 3.2. Реализовать методы в `RedisClient` (файл `internal/redisclient/redisclient.go`)

Добавить поле `cacheClient` (или переиспользовать тот же `*redis.Client`) и реализовать:

- `GetCache(key string)` — `rc.client.Get(ctx, key).Result()` — вернуть `(value, nil)` при отсутствии ключа (error `redis.Nil` преобразовать в `("", nil)`), иначе вернуть ошибку.
- `SetCache(key, value string, ttl time.Duration)` — `rc.client.Set(ctx, key, value, ttl).Err()`.

Для `ctx` использовать `context.WithTimeout` с тем же таймаутом, что и остальные методы (`rc.timeout`, 2 секунды).

### 3.3. Обновить существующие mock-структуры

**`testWindowStore` в `internal/http/server_test.go`:**

Добавить пустые методы для удовлетворения нового интерфейса:

```go
func (tws *testWindowStore) GetCache(key string) (string, error) { return "", nil }
func (tws *testWindowStore) SetCache(key, value string, ttl time.Duration) error { return nil }
```

**`mockWindowStore` в `internal/redisclient/redisclient_test.go`:**

Аналогично — пустые реализации:

```go
func (m *mockWindowStore) GetCache(key string) (string, error) { return "", nil }
func (m *mockWindowStore) SetCache(key, value string, ttl time.Duration) error { return nil }
```

### 3.4. Добавить поле `cacheEnabled` в `Server` (файл `internal/http/server.go`)

```go
type Server struct {
    Addr        string
    engine      *engine.Engine
    windowStore redisclient.WindowStore
    mux         *http.ServeMux
    cacheEnabled bool
}
```

Изменить `NewServer` для приёма флага `cacheEnabled`:

```go
func NewServer(addr string, eng *engine.Engine, ws redisclient.WindowStore, cacheEnabled bool) *Server
```

### 3.5. Модифицировать `HandleAnalyze` (файл `internal/http/server.go`)

Логика:

1. Проверить метод (GET).
2. Если `s.cacheEnabled`:
   - Вызвать `s.windowStore.GetCache("analyze:result")`.
   - Если возвращена непустая строка — записать в `Content-Type: application/json`, статус `200`, записать кэшированное тело и вернуться.
3. Вызвать `s.windowStore.ReadWindow()`.
4. Если ошибка — вернуть `503 {"error":"Redis unavailable"}`.
5. Если окно пустое — вернуть `404 {"error":"no data"}`.
6. Вычислить результат: `analysis.Analyze(history, current)`.
7. Сформировать JSON-тело (текущая строковая конкатенация остаётся).
8. Если `s.cacheEnabled` и статус `200` — вызвать `s.windowStore.SetCache("analyze:result", jsonBody, 1*time.Second)`.
9. Вернуть `200` с телом.

**Важно:** Не кэшировать ответы с ошибкой (503) и 404. Кэш-запись только после успешного вычисления.

### 3.6. Обновить `cmd/server/main.go`

Добавить чтение переменной окружения `CACHE_ENABLED`:

```go
cacheEnabled := true
if os.Getenv("CACHE_ENABLED") == "false" {
    cacheEnabled = false
}
```

Передать в конструктор сервера:

```go
srv := apphttp.NewServer(":"+port, eng, ws, cacheEnabled)
```

---

## 4. Тест-кейсы

### 4.1. Новые юнит-тесты для `internal/http/server_test.go`

Все тесты используют `testWindowStore` (пустые методы кэша) — без запущенного Redis.

| # | Название теста | Сценарий |
|---|---|---|
| 1 | `TestHandleAnalyze_CacheEnabled_CacheMiss` | `cacheEnabled=true`, первый GET — промах кэша, вычисление, `200` с корректным JSON. |
| 2 | `TestHandleAnalyze_CacheEnabled_CacheHit` | `cacheEnabled=true`, заполнить окно POST, затем GET (первый — miss, кэш заполнен), второй GET — hit, возвращает тот же JSON. |
| 3 | `TestHandleAnalyze_CacheDisabled` | `cacheEnabled=false`, два последовательных GET — каждый вычисляет заново, статус `200`, тело корректно. |
| 4 | `TestHandleAnalyze_CacheMiss_ErrorNotCached` | `cacheEnabled=true`, `ReadWindow` возвращает ошибку — `503`, кэш не записывается (можно проверить через mock, фиксируя что `SetCache` не вызван). |
| 5 | `TestHandleAnalyze_CacheMiss_404NotCached` | `cacheEnabled=true`, пустое окно — `404`, кэш не записывается (`SetCache` не вызван). |

### 4.2. Реализация mock с отслеживанием вызовов кэша

Для тестов 4 и 5 (некэширование ошибок/404) расширить `testWindowStore`:

```go
type testWindowStore struct {
    current   float64
    history   []float64
    readData  []float64
    returnErr error
    // Новые поля для отслеживания кэша
    cachedValue string
    setCacheCalled bool
    setCacheKey    string
    setCacheTTL    time.Duration
}

func (tws *testWindowStore) GetCache(key string) (string, error) {
    if tws.cachedValue != "" {
        return tws.cachedValue, nil
    }
    return "", nil
}

func (tws *testWindowStore) SetCache(key, value string, ttl time.Duration) error {
    tws.setCacheCalled = true
    tws.setCacheKey = key
    tws.cachedValue = value
    tws.setCacheTTL = ttl
    return nil
}
```

### 4.3. Проверка существующих тестов

Все 34 существующих теста должны оставаться зелёными. Поскольку `testWindowStore` в них использует пустой кэш (нет данных в `cachedValue`), они ведут себя как при кэш-промахе — вычисляют результат. Флаг `cacheEnabled` по умолчанию `true`, но поскольку `cachedValue` пустой, поведение идентично.

---

## 5. Критерии приёмки

1. [ ] `GET /analyze` читает кэш-ключ `analyze:result` при `CACHE_ENABLED=true`.
2. [ ] При кэш-промахе результат вычисляется и сохраняется с TTL.
3. [ ] При кэш-попадании возвращается кэшированное JSON-тело (статус `200`).
4. [ ] `CACHE_ENABLED=false` — кэш полностью пропускается, вычисление каждый раз.
5. [ ] Ошибки (`503`) и `404` не кэшируются.
6. [ ] POST `POST /metrics` не меняет кэш.
7. [ ] Все 34 существующих теста проходят.
8. [ ] Новые тесты (минимум 5) проходят.

---

## 6. Команды проверки

```bash
# Форматирование
gofmt -l internal/redisclient/redisclient.go internal/http/server.go internal/http/server_test.go cmd/server/main.go

# Сборка всех пакетов
go build ./...

# Лinting
go vet ./...

# Все тесты с race detector
go test -race ./... -v

# Только HTTP-тесты
go test -race ./internal/http/ -v -cover

# Только redisclient-тесты
go test -race ./internal/redisclient/ -v -cover
```

---

## 7. Ограничения, риски и блокеры

| Риск | Описание | Митигация |
|---|---|---|
| Изменение сигнатуры `NewServer` | Текущий `NewServer` принимает 3 аргумента, добавляется 4-й `cacheEnabled`. Единственный вызов — в `cmd/server/main.go`. | Обновить один вызов в `main.go`. |
| Интерфейс `WindowStore` расширен | Все mock-реализации должны получить `GetCache` / `SetCache`. | Добавить пустые методы в оба mock (тестовые файлы). |
| Redis `redis.Nil` при отсутствии ключа | `GET` по отсутствующему ключу возвращает ошибку `redis.Nil`. | Преобразовать `redis.Nil` в `( "", nil )` — это семантика «промах». |
| Конкуренция race condition | Кэш — глобальное состояние Redis; read-modify-write не нужен, это GET+SET. | Redis GET и SET — атомарные по отдельности; для учебного дашборда достаточно. TTL-инвалидация решает рассинхрон. |
| Строчная конкатенация JSON | Текущий код использует `fmt.Sprintf` для JSON — безопасно, не меняем. | — |

**Блокеры:** отсутствуют.

---

## 8. Итого изменений

| Файл | Тип | Описание |
|---|---|---|
| `internal/redisclient/redisclient.go` | Изменение | 2 метода в интерфейсе, 2 метода в `RedisClient` |
| `internal/http/server.go` | Изменение | Поле `cacheEnabled`, новый параметр `NewServer`, модификация `HandleAnalyze` |
| `internal/http/server_test.go` | Изменение | 2 пустых метода в `testWindowStore`, расширены поля для отслеживания, +5 новых тестов |
| `internal/redisclient/redisclient_test.go` | Изменение | 2 пустых метода в `mockWindowStore` |
| `cmd/server/main.go` | Изменение | Чтение `CACHE_ENABLED`, передача в `NewServer` |
