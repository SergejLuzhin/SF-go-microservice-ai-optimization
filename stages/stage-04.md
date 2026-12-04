# Этап 04: Общее окно в Redis

**Статус:** `pending`
**Предыдущий этап:** 03 — `completed`

---

## 1. Цель и границы этапа

Заменить скользящее окно RPS-значений в памяти на один Redis-список. Добавить адрес и пароль Redis из переменных окружения. Выполнимым пакетом `MULTI/EXEC` обеспечить атомарное добавление значения, обрезку окна и чтение снимка для аналитики. При недоступности Redis возвращать `503 Service Unavailable` вместо фиктивного успеха.

**Границы:**

- Новый пакет `internal/redisclient` — интерфейс `WindowStore` и реализация на `go-redis`.
- Изменение `internal/engine/engine.go` — убрать `[]float64` window, внедрить `WindowStore`.
- Изменение `internal/http/server.go` — внедрить `WindowStore`, вычислить анализ непосредственно из Redis-списка для `GET /analyze`, вернуть `503` при недоступности Redis.
- Изменение `cmd/server/main.go` — создать `RedisClient`, проверить пинг, передать `WindowStore` в engine и server.
- Изменение `go.mod` — добавить `github.com/redis/go-redis/v9`.
- Тесты: пакет `internal/redisclient/redisclient_test.go` — юнит-тесты с mock, интеграционные тесты с реальным Redis.

**Не входит в этап:**

- Кэширование `GET /analyze` (этап 05).
- Prometheus-метрики приложения (этап 06).
- Контейнеризация и Kubernetes (Часть 2).

---

## 2. Связанные исходные файлы, пакеты и зависимости

### Существующие файлы (читать, изменять только указанные)

| Файл | Роль |
|---|---|
| `internal/redisclient/redisclient.go` | **Создать** — пакет `redisclient`, интерфейс `WindowStore`, структура `RedisClient` |
| `internal/redisclient/redisclient_test.go` | **Создать** — юнит-тесты с mock, интеграционные тесты с Redis |
| `internal/engine/engine.go` | **Изменить** — убрать `window []float64`, добавить поле `windowStore WindowStore`, обновить `Run()` и `ProcessEvent()` |
| `internal/engine/engine_test.go` | **Изменить** — адаптировать тесты к новому Engine с `WindowStore` |
| `internal/http/server.go` | **Изменить** — добавить поле `windowStore`, обновить `HandlePostMetrics` и `HandleAnalyze`, добавить импорт `internal/analysis` |
| `internal/http/server_test.go` | **Изменить** — добавить mock `WindowStore` в `newTestServer`, обновить тесты |
| `cmd/server/main.go` | **Изменить** — создать `redisclient.RedisClient`, проверить пинг, передать `WindowStore` в engine и server |
| `go.mod` | **Изменить** — добавить `github.com/redis/go-redis/v9` через `go get` |
| `internal/analysis/analysis.go` | Не изменять — `Analyze` остаётся чистым пакетом |

### Создаваемые файлы

| Файл | Назначение |
|---|---|
| `internal/redisclient/redisclient.go` | `WindowStore` интерфейс + `RedisClient` реализация с `MULTI/EXEC` |
| `internal/redisclient/redisclient_test.go` | Mock-тесты и интеграционные тесты |

### Зависимости

- Стандартная библиотека: `strconv`, `context`, `time`, `os`, `fmt`, `errors`, `log`.
- Внешний модуль: `github.com/redis/go-redis/v9` (версия 9.x).
- Внутренние пакеты: `internal/analysis` (только для `GET /analyze` в HTTP-хендлере).

---

## 3. Публичные сигнатуры и контракты

### 3.1 Пакет `internal/redisclient`

**Интерфейс `WindowStore`:**

```go
package redisclient

type WindowStore interface {
    UpdateAndRead(rps float64) (current float64, history []float64, err error)
    ReadWindow() ([]float64, error)
    Close() error
}
```

**`UpdateAndRead(rps float64) (current, history []float64, err error)`:**

Выполняет атомарный пакет `MULTI/EXEC`:
1. `LPUSH <window-key> <rps>` — добавляет новое значение в начало списка.
2. `LTRIM <window-key> 0 50` — обрезает список до 51 элемента (последние 51 значение).
3. `LRANGE <window-key> 0 50` — читает весь список.

Возвращает:
- `current` — первый элемент (индекс 0), то есть последнее добавленное значение RPS.
- `history` — элементы с индекса 1 до конца (до 50 предыдущих значений).
- `err` — если Redis недоступен или пинг не прошёл.

**`ReadWindow() ([]float64, error)`:**

Выполняет `LRANGE <window-key> 0 50` и возвращает все значения из списка. Используется для `GET /analyze`. Возвращает `err` при недоступности Redis.

**`Close() error`:**

Закрывает соединение с Redis.

**Структура `RedisClient`:**

```go
type RedisClient struct {
    client  *redis.Client
    key     string
    timeout time.Duration
}
```

**`NewRedisClient(addr, password, windowName string) (*RedisClient, error)`:**

Создаёт клиент Redis с параметрами: `Addr` из аргумента, `Password` из аргумента, `DB: 0`. Таймаут dial — 2 секунды. Проверяет соединение через `PING`. Возвращает `err` если пинг не прошёл.

**Ключ списка:** `window:{windowName}` — по умолчанию `window:metrics`.

### 3.2 Изменения в Engine

```go
package engine

type Engine struct {
    mu          sync.Mutex
    eventsCh    chan event
    windowStore WindowStore        // ← новое поле, вместо window []float64
    currentResult Result
    hasData     bool
    wg          sync.WaitGroup
}
```

**`NewEngine(windowStore WindowStore) *Engine`** — принимает `WindowStore` извне (для тестируемости).

**`Run()`** — цикл:
1. Читать событие из `eventsCh`.
2. Вызвать `ws, err := e.windowStore.UpdateAndRead(ev.rps)`.
3. Если `err != nil` — пропустить событие (goroutine не падает, не записывает результат).
4. Иначе: `current := ws[0]`, `history := ws[1:]`.
5. Вызвать `analysis.Analyze(history, current)`.
6. Сохранить результат в `currentResult`, записать в `ev.resp`.

### 3.3 Изменения в HTTP-сервере

```go
type Server struct {
    Addr        string
    engine      *engine.Engine
    windowStore redisclient.WindowStore
    mux         *http.ServeMux
}
```

**`HandlePostMetrics`:**

1. Валидация JSON (без изменений).
2. Вызов `ws, err := s.windowStore.UpdateAndRead(req.RPS)`.
3. Если `err != nil` — вернуть `503 Service Unavailable` с телом `{"error":"Redis unavailable"}`.
4. Если OK — вызвать `s.engine.ProcessEvent(req.RPS, resp)`, дождаться результата.
5. Вернуть `200 OK` с телом `{"accepted":true,"anomaly":<bool>}`.

**`HandleAnalyze`:**

1. Вызов `ws, err := s.windowStore.ReadWindow()`.
2. Если `err != nil` — вернуть `503 Service Unavailable`.
3. Если `len(ws) == 0` — вернуть `404 Not Found` (нет данных).
4. Иначе — вычислить `prediction, isAnomaly := analysis.Analyze(ws[1:], ws[0])`, `windowSize := len(ws) - 1`, `isWarmup := windowSize < 50`.
5. Вернуть `200 OK` с телом `{"prediction":..., "isAnomaly":..., "windowSize":..., "isWarmup":...}`.

**`HandleHealthz`** — без изменений.

### 3.4 Изменения в `cmd/server/main.go`

```go
func main() {
    port := os.Getenv("PORT")
    if port == "" {
        port = "8080"
    }

    // Подключение к Redis
    redisAddr := os.Getenv("REDIS_ADDR")
    if redisAddr == "" {
        redisAddr = "localhost:6379"
    }
    redisPassword := os.Getenv("REDIS_PASSWORD")

    ws, err := redisclient.NewRedisClient(redisAddr, redisPassword, "metrics")
    if err != nil {
        log.Fatalf("Redis connection failed: %v", err)
    }
    defer ws.Close()

    eng := engine.NewEngine(ws)
    eng.Run()
    defer eng.Shutdown()

    srv := apphttp.NewServer(":"+port, eng, ws)
    srv.SetupRoutes()

    // ... rest unchanged
}
```

---

## 4. Детальные шаги реализации

### Шаг 1. Добавить зависимость в go.mod

```bash
go get github.com/redis/go-redis/v9
```

Проверить `go.mod` и `go.sum` — должна появиться строка `github.com/redis/go-redis/v9`.

### Шаг 2. Создать пакет `internal/redisclient/redisclient.go`

Создать директорию и файл:

```
mkdir -p internal/redisclient
```

**Содержимое `internal/redisclient/redisclient.go`:**

```go
package redisclient

import (
    "context"
    "fmt"
    "strconv"
    "time"

    "github.com/redis/go-redis/v9"
)

type WindowStore interface {
    UpdateAndRead(rps float64) (current float64, history []float64, err error)
    ReadWindow() ([]float64, error)
    Close() error
}

type RedisClient struct {
    client  *redis.Client
    key     string
    timeout time.Duration
}

func NewRedisClient(addr, password, windowName string) (*RedisClient, error) {
    client := redis.NewClient(&redis.Options{
        Addr:     addr,
        Password: password,
        DB:       0,
        DialTimeout: 2 * time.Second,
    })

    ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
    defer cancel()

    if err := client.Ping(ctx).Err(); err != nil {
        return nil, fmt.Errorf("redis ping failed: %w", err)
    }

    return &RedisClient{
        client:  client,
        key:     "window:" + windowName,
        timeout: 2 * time.Second,
    }, nil
}

func (rc *RedisClient) UpdateAndRead(rps float64) (current float64, history []float64, err error) {
    ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
    defer cancel()

    pipe := rc.client.TxPipeline()
    lpush := pipe.LPush(ctx, rc.key, fmt.Sprintf("%.6f", rps))
    pipe.LTrim(ctx, rc.key, 0, 50)
    lrange := pipe.LRange(ctx, rc.key, 0, 50)
    _, err = pipe.Exec(ctx)
    if err != nil {
        return 0, nil, err
    }

    _, _ = lpush.Result()

    vals, err := lrange.Result()
    if err != nil {
        return 0, nil, err
    }

    if len(vals) == 0 {
        return 0, nil, nil
    }

    current, err = strconv.ParseFloat(vals[0], 64)
    if err != nil {
        return 0, nil, err
    }

    history = make([]float64, 0, len(vals)-1)
    for i := 1; i < len(vals); i++ {
        v, err := strconv.ParseFloat(vals[i], 64)
        if err != nil {
            return 0, nil, err
        }
        history = append(history, v)
    }

    return current, history, nil
}

func (rc *RedisClient) ReadWindow() ([]float64, error) {
    ctx, cancel := context.WithTimeout(context.Background(), rc.timeout)
    defer cancel()

    pipe := rc.client.TxPipeline()
    lrange := pipe.LRange(ctx, rc.key, 0, 50)
    _, err := pipe.Exec(ctx)
    if err != nil {
        return nil, err
    }

    vals, err := lrange.Result()
    if err != nil {
        return nil, err
    }

    result := make([]float64, 0, len(vals))
    for _, v := range vals {
        f, err := strconv.ParseFloat(v, 64)
        if err != nil {
            return nil, err
        }
        result = append(result, f)
    }

    return result, nil
}

func (rc *RedisClient) Close() error {
    return rc.client.Close()
}
```

Форматирование: `gofmt -w internal/redisclient/redisclient.go`.

### Шаг 3. Обновить `internal/engine/engine.go`

**Изменения:**

1. Удалить поле `window []float64` из `Engine`.
2. Добавить импорт `"go-microservice-ai-optimization/internal/analysis"` и `"go-microservice-ai-optimization/internal/redisclient"`.
3. Добавить поле `windowStore redisclient.WindowStore` в `Engine`.
4. Обновить `NewEngine` — принимать `redisclient.WindowStore` параметром.
5. Обновить `Run()` — вместо `append(e.window, ev.rps)` вызвать `ws, err := e.windowStore.UpdateAndRead(ev.rps)`. Извлечь `current` и `history` из результата. Вызвать `analysis.Analyze(history, current)`.

**Полный обновлённый файл `internal/engine/engine.go`:**

```go
package engine

import (
    "go-microservice-ai-optimization/internal/analysis"
    "go-microservice-ai-optimization/internal/redisclient"
    "sync"
)

type Result struct {
    Prediction float64
    IsAnomaly  bool
    WindowSize int
    IsWarmup   bool
}

type Engine struct {
    mu            sync.Mutex
    eventsCh      chan event
    windowStore   redisclient.WindowStore
    currentResult Result
    hasData       bool
    wg            sync.WaitGroup
}

type event struct {
    rps  float64
    resp chan<- Result
}

func NewEngine(ws redisclient.WindowStore) *Engine {
    return &Engine{
        eventsCh:      make(chan event, 1),
        windowStore:   ws,
        currentResult: Result{},
        hasData:       false,
    }
}

func (e *Engine) Run() {
    e.wg.Add(1)
    go func() {
        defer e.wg.Done()
        for ev := range e.eventsCh {
            ws, err := e.windowStore.UpdateAndRead(ev.rps)
            if err != nil {
                continue
            }

            current := ws[0]
            history := ws[1:]

            pred, anom := analysis.Analyze(history, current)

            result := Result{
                Prediction: pred,
                IsAnomaly:  anom,
                WindowSize: len(history),
                IsWarmup:   len(history) < 50,
            }

            e.mu.Lock()
            e.currentResult = result
            e.hasData = true
            e.mu.Unlock()

            ev.resp <- result
        }
    }()
}

func (e *Engine) ProcessEvent(rps float64, resp chan<- Result) {
    e.eventsCh <- event{rps: rps, resp: resp}
}

func (e *Engine) GetAnalyze() (Result, bool) {
    e.mu.Lock()
    defer e.mu.Unlock()
    return e.currentResult, e.hasData
}

func (e *Engine) Shutdown() {
    close(e.eventsCh)
    e.wg.Wait()
}
```

Форматирование: `gofmt -w internal/engine/engine.go`.

### Шаг 4. Обновить `internal/http/server.go`

**Изменения:**

1. Добавить импорт `"go-microservice-ai-optimization/internal/analysis"` и `"go-microservice-ai-optimization/internal/redisclient"`.
2. Добавить поле `windowStore redisclient.WindowStore` в `Server`.
3. Обновить `NewServer` — принимать `redisclient.WindowStore` третьим параметром.
4. Обновить `HandlePostMetrics` — сначала `UpdateAndRead` на windowStore, при ошибке вернуть `503`, иначе `ProcessEvent`.
5. Обновить `HandleAnalyze` — `ReadWindow` на windowStore, вычислить анализ напрямую, при ошибке Redis вернуть `503`.

**Полный обновлённый файл `internal/http/server.go`:**

```go
package http

import (
    "fmt"
    "net/http"

    "go-microservice-ai-optimization/internal/analysis"
    "go-microservice-ai-optimization/internal/engine"
    "go-microservice-ai-optimization/internal/redisclient"
)

type Server struct {
    Addr        string
    engine      *engine.Engine
    windowStore redisclient.WindowStore
    mux         *http.ServeMux
}

func NewServer(addr string, eng *engine.Engine, ws redisclient.WindowStore) *Server {
    return &Server{
        Addr:        addr,
        engine:      eng,
        windowStore: ws,
        mux:         http.NewServeMux(),
    }
}

func (s *Server) SetupRoutes() {
    s.mux.HandleFunc("GET /healthz", s.HandleHealthz)
    s.mux.HandleFunc("POST /metrics", s.HandlePostMetrics)
    s.mux.HandleFunc("GET /analyze", s.HandleAnalyze)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
    s.mux.ServeHTTP(w, r)
}

func (s *Server) HandleHealthz(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    _, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) HandlePostMetrics(w http.ResponseWriter, r *http.Request) {
    req, err := ParseMetricsRequest(r)
    if err != nil {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusBadRequest)
        _, _ = w.Write([]byte(`{"error":"` + err.Error() + `"}`))
        return
    }

    _, _, err = s.windowStore.UpdateAndRead(req.RPS)
    if err != nil {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusServiceUnavailable)
        _, _ = w.Write([]byte(`{"error":"Redis unavailable"}`))
        return
    }

    resp := make(chan engine.Result, 1)
    s.engine.ProcessEvent(req.RPS, resp)
    result := <-resp

    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    _, _ = w.Write([]byte(`{"accepted":true,"anomaly":` + fmt.Sprintf("%t", result.IsAnomaly) + `}`))
}

func (s *Server) HandleAnalyze(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        return
    }

    ws, err := s.windowStore.ReadWindow()
    if err != nil {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusServiceUnavailable)
        _, _ = w.Write([]byte(`{"error":"Redis unavailable"}`))
        return
    }

    if len(ws) == 0 {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusNotFound)
        _, _ = w.Write([]byte(`{"error":"no data"}`))
        return
    }

    current := ws[0]
    history := ws[1:]

    pred, anom := analysis.Analyze(history, current)
    windowSize := len(history)
    isWarmup := windowSize < 50

    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    _, _ = w.Write([]byte(fmt.Sprintf(
        `{"prediction":%f,"isAnomaly":%t,"windowSize":%d,"isWarmup":%t}`,
        pred, anom, windowSize, isWarmup,
    )))
}
```

Форматирование: `gofmt -w internal/http/server.go`.

### Шаг 5. Обновить `cmd/server/main.go`

**Полный обновлённый файл `cmd/server/main.go`:**

```go
package main

import (
    "context"
    "log"
    "net/http"
    "os"
    "os/signal"
    "syscall"
    "time"

    enginepkg "go-microservice-ai-optimization/internal/engine"
    apphttp "go-microservice-ai-optimization/internal/http"
    "go-microservice-ai-optimization/internal/redisclient"
)

func main() {
    port := os.Getenv("PORT")
    if port == "" {
        port = "8080"
    }

    redisAddr := os.Getenv("REDIS_ADDR")
    if redisAddr == "" {
        redisAddr = "localhost:6379"
    }
    redisPassword := os.Getenv("REDIS_PASSWORD")

    ws, err := redisclient.NewRedisClient(redisAddr, redisPassword, "metrics")
    if err != nil {
        log.Fatalf("Redis connection failed: %v", err)
    }
    defer ws.Close()

    eng := enginepkg.NewEngine(ws)
    eng.Run()
    defer eng.Shutdown()

    srv := apphttp.NewServer(":"+port, eng, ws)
    srv.SetupRoutes()

    server := &http.Server{
        Addr:         ":" + port,
        Handler:      srv,
        ReadTimeout:  5 * time.Second,
        WriteTimeout: 10 * time.Second,
        IdleTimeout:  120 * time.Second,
    }

    go func() {
        log.Printf("Starting HTTP server on %s", server.Addr)
        if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
            log.Fatalf("Server failed: %v", err)
        }
    }()

    quit := make(chan os.Signal, 1)
    signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
    <-quit

    log.Println("Shutting down server...")
    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    if err := server.Shutdown(ctx); err != nil {
        log.Fatalf("Server forced to shutdown: %v", err)
    }
    log.Println("Server exited")
}
```

Форматирование: `gofmt -w cmd/server/main.go`.

### Шаг 6. Написать тесты `internal/redisclient/redisclient_test.go`

Создать директорию и файл:

```
mkdir -p internal/redisclient
```

#### Юнит-тесты с mock

Создать `mockWindowStore` — реализация `WindowStore` для юнит-тестов без Redis:

```go
type mockWindowStore struct {
    updateRPS    float64
    updateResult []float64
    updateErr    error
    readResult   []float64
    readErr      error
    closeErr     error
}

func (m *mockWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
    return 100.0, []float64{99.0, 98.0}, m.updateErr
}

func (m *mockWindowStore) ReadWindow() ([]float64, error) {
    return m.readResult, m.readErr
}

func (m *mockWindowStore) Close() error {
    return m.closeErr
}
```

**Тесты R1–R4:**

| № | Имя теста | Действие | Ожидаемый результат |
|---|---|---|---|
| R1 | `TestUpdateAndRead_Success` | Вызов `UpdateAndRead(100.0)` на mock | `current=100.0`, `history` содержит предыдущие значения, `err=nil` |
| R2 | `TestUpdateAndRead_Error` | Вызов `UpdateAndRead` на mock с `updateErr` | Возвращает `err`, `current=0`, `history=nil` |
| R3 | `TestReadWindow_Success` | Вызов `ReadWindow()` на mock с заполненным результатом | Возвращает срез float64, `err=nil` |
| R4 | `TestReadWindow_Empty` | Вызов `ReadWindow()` на mock с пустым результатом | Возвращает пустой срез, `err=nil` |

#### Интеграционные тесты с Redis

**Тесты I1–I5:**

| № | Имя теста | Действие | Ожидаемый результат |
|---|---|---|---|
| I1 | `TestRedisClient_ConnectionFailed` | Создать `NewRedisClient` на несуществующем адресе | Возвращает `err`, сообщение содержит "redis ping failed" |
| I2 | `TestRedisClient_PingSuccess` | Подключиться к реальному Redis (если доступен), проверить `PING` | `err=nil` |
| I3 | `TestRedisClient_UpdateAndRead` | 5× `UpdateAndRead(100.0)` | После 5-го вызова: `current=100.0`, `len(history)=4`, `err=nil` |
| I4 | `TestRedisClient_WindowSize` | 55× `UpdateAndRead(100.0)` | `ReadWindow()` возвращает длину 51 (51 элемент) |
| I5 | `TestRedisClient_ReadWindow` | Записать данные через `UpdateAndRead`, прочитать через `ReadWindow` | Значения совпадают |

Для интеграционных тестов использовать `t.Skip()` если `REDIS_ADDR` не настроен или Redis недоступен.

### Шаг 7. Обновить тесты `internal/engine/engine_test.go`

Адаптировать все тесты к новому `NewEngine(ws redisclient.WindowStore)`.

Создать вспомогательную функцию `newTestEngine(t *testing.T)` которая:
1. Создаёт `mockWindowStore`.
2. Вызывает `NewEngine(mock)`.
3. Запускает `Run()`.
4. Регистрирует `Shutdown()` в `t.Cleanup`.

**Обновлённые тесты E1–E8:**

| № | Имя теста | Изменение |
|---|---|---|
| E1 | `TestEngine_EmptyWindow` | Mock возвращает пустой window, проверить `ok == false` после создания |
| E2 | `TestEngine_SingleEvent` | Mock возвращает `current=100.0`, `history=[]` (пусто, одно событие), проверить `WindowSize=0`, `IsWarmup=true` |
| E3 | `TestEngine_Warmup` | Mock возвращает `history` из 30 элементов, проверить `WindowSize=30`, `IsWarmup=true` |
| E4 | `TestEngine_PostWarmup` | Mock возвращает `history` из 50 элементов, проверить `WindowSize=50`, `IsWarmup=false` |
| E5 | `TestEngine_AnomalyDetection` | Mock возвращает `history` из 50×100.0, `current=350.0`, проверить `IsAnomaly=true` |
| E6 | `TestEngine_NormalEvent` | Mock возвращает `history` из sin-вариации, `current=105.0`, проверить `IsAnomaly=false` |
| E7 | `TestEngine_ParallelRequests` | Mock возвращает разные `current` для разных RPS, проверить `WindowSize>=20`, `-race` чист |
| E8 | `TestEngine_Shutdown` | Без изменений по структуре, mock |

### Шаг 8. Обновить тесты `internal/http/server_test.go`

Создать `mockWindowStore` в пакете `http`:

```go
type mockWindowStore struct {
    updateCurrent float64
    updateHistory []float64
    updateErr     error
    readResult    []float64
    readErr       error
}

func (m *mockWindowStore) UpdateAndRead(rps float64) (float64, []float64, error) {
    return m.updateCurrent, m.updateHistory, m.updateErr
}

func (m *mockWindowStore) ReadWindow() ([]float64, error) {
    return m.readResult, m.readErr
}

func (m *mockWindowStore) Close() error { return nil }
```

Обновить `newTestServer(t *testing.T)`:
- Создавать `mockWindowStore` с `updateErr=nil`, `readResult=[]float64{100.0}`.
- Передавать mock в `NewServer` как третий параметр.

Добавить новые тесты:

| № | Имя теста | Действие | Ожидаемый статус и тело |
|---|---|---|---|
| H9 | `TestHandlePostMetrics_RedisUnavailable` | Mock с `updateErr`, затем `POST /metrics` | `503`, `{"error":"Redis unavailable"}` |
| H10 | `TestHandleAnalyze_RedisUnavailable` | Mock с `readErr`, затем `GET /analyze` | `503`, `{"error":"Redis unavailable"}` |
| H11 | `TestHandleAnalyze_EmptyWindow` | Mock с `readResult=nil`, затем `GET /analyze` | `404`, `{"error":"no data"}` |
| H12 | `TestHandleAnalyze_WithRedisData` | Mock с `readResult=[]float64{100,99,98}`, затем `GET /analyze` | `200`, `windowSize=2`, `prediction` совпадает с `analysis.Analyze` |

### Шаг 9. Команды проверки

```bash
# 1. Добавить зависимость
cd /Users/sergeyluzhin/Documents/Golang/go-microservice-ai-optimization
go get github.com/redis/go-redis/v9

# 2. Форматирование
gofmt -l ./...

# 3. Сборка всего
go build ./...

# 4. Тесты redisclient с race (юнит-тесты на mock)
go test -race ./internal/redisclient/ -v -short

# 5. Тесты engine с race
go test -race ./internal/engine/ -v -cover

# 6. Тесты http с race
go test -race ./internal/http/ -v -cover

# 7. Все тесты analysis (не должны сломаться)
go test -race ./internal/analysis/ -v -cover

# 8. Полный прогон всех тестов с race
go test -race ./... -v

# 9. Интеграционные тесты с Redis (требует запущенный Redis)
# docker run -d --name test-redis -p 6379:6379 redis:7-alpine
# go test ./internal/redisclient/ -v -run Integration -timeout 30s
# docker rm -f test-redis
```

### Шаг 10. Smoke-тест вручную

```bash
# 1. Запустить Redis
docker run -d --name test-redis -p 6379:6379 redis:7-alpine

# 2. Запустить сервис
REDIS_ADDR=localhost:6379 go run cmd/server/main.go &

# 3. Проверить health
curl -s http://localhost:8080/healthz

# 4. Послать несколько событий
for i in $(seq 1 5); do
  curl -s -X POST http://localhost:8080/metrics \
    -H "Content-Type: application/json" \
    -d "{\"timestamp\":\"2026-01-15T10:30:0${i}Z\",\"cpu\":50,\"rps\":100}"
done

# 5. Проверить аналитику
curl -s http://localhost:8080/analyze

# 6. Проверить аномалию
curl -s -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-01-15T10:30:06Z","cpu":50,"rps":350}'

# 7. Посмотреть аналитику после аномалии
curl -s http://localhost:8080/analyze

# 8. Проверить 503 (остановить Redis)
docker stop test-redis
curl -s -o /dev/null -w "%{http_code}" http://localhost:8080/metrics -X POST \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-01-15T10:30:07Z","cpu":50,"rps":100}'
# Ожидаемый код: 503

# 9. Очистка
docker rm -f test-redis
kill %1 2>/dev/null || true
```

---

## 5. Критерии приёмки

| # | Критерий | Способ проверки |
|---|---|---|
| 1 | Window хранится в Redis-списке, не в памяти | Факт: `Engine.window` удалён, вместо него `windowStore WindowStore` |
| 2 | Длина списка ≤ 51 | Интеграционный тест I4: после 55 событий `ReadWindow()` возвращает длину 51 |
| 3 | MULTI/EXEC транзакция: LPUSH → LTRIM 0 50 → LRANGE 0 50 | Факт: код в `UpdateAndRead` использует `TxPipeline()` с тремя командами |
| 4 | Переменные окружения: `REDIS_ADDR` (default "localhost:6379"), `REDIS_PASSWORD` (optional) | Факт: код в `cmd/server/main.go` |
| 5 | При недоступности Redis: `POST /metrics` возвращает `503` | HTTP-тест H9 + smoke-тест шаг 9 |
| 6 | `GET /analyze` при недоступности Redis возвращает `503` | HTTP-тест H10 |
| 7 | Результаты аналитики совпадают с этапом 03 для тех же входных данных | Интеграционный тест: послать 50×100 + 350, проверить `IsAnomaly=true` в POST-ответе и `GET /analyze` |
| 8 | Юнит-тесты Redis-слоя (без запущенного Redis — mock) | Тесты R1–R4 проходят без Redis |
| 9 | Интеграционные тесты с запущенным Redis | Тесты I1–I5 проходят с реальным Redis |
| 10 | `go build ./...` проходит | Команда из §9 |
| 11 | `go test ./...` проходит | Команда из §9 |
| 12 | `go test -race ./...` не обнаруживает гонок | Команда из §9 |
| 13 | После 52 событий длина списка — 51 | Интеграционный тест I4 |
| 14 | Первое значение в списке — текущее, остальные — история | Интеграционный тест I3: `current` = последний добавленный RPS |

---

## 6. Тест-кейсы (детализация)

### Юнит-тесты Redis-клиента (mock)

| № | Имя теста | Подготовка | Действие | Ожидаемый результат |
|---|---|---|---|---|
| R1 | `TestRedisClient_UpdateAndRead` | Mock с `updateErr=nil` | `UpdateAndRead(100.0)` | `current=100.0`, `history` содержит 2 элемента, `err=nil` |
| R2 | `TestRedisClient_UpdateAndRead_Error` | Mock с `updateErr=errors.New("fail")` | `UpdateAndRead(100.0)` | `current=0`, `history=nil`, `err=="fail"` |
| R3 | `TestRedisClient_ReadWindow` | Mock с `readResult=[]float64{100,99,98}` | `ReadWindow()` | `[]float64{100,99,98}`, `err=nil` |
| R4 | `TestRedisClient_ReadWindow_Empty` | Mock с `readResult=nil` | `ReadWindow()` | `[]float64{}`, `err=nil` |

### Юнит-тесты Engine (mock WindowStore)

| № | Имя теста | Mock возвращает | Ожидаемый результат |
|---|---|---|---|
| E1 | `TestEngine_EmptyWindow` | `history=[]` | `GetAnalyze()` → `ok=false` |
| E2 | `TestEngine_SingleEvent` | `current=100.0`, `history=[]` | `WindowSize=0`, `IsWarmup=true`, `Prediction=100.0` |
| E3 | `TestEngine_Warmup` | `history` из 30 значений | `WindowSize=30`, `IsWarmup=true` |
| E4 | `TestEngine_PostWarmup` | `history` из 50 значений | `WindowSize=50`, `IsWarmup=false` |
| E5 | `TestEngine_AnomalyDetection` | `history=50×100.0`, `current=350.0` | `IsAnomaly=true` |
| E6 | `TestEngine_NormalEvent` | `history` sin-вариация, `current=105.0` | `IsAnomaly=false` |
| E7 | `TestEngine_ParallelRequests` | 20 разных `current` | `WindowSize≥20`, `-race` чист |
| E8 | `TestEngine_Shutdown` | Любой | `Shutdown()` возвращается без паники |

### HTTP-тесты

| № | Имя теста | Mock `UpdateAndRead` | Mock `ReadWindow` | Действие | Ожидаемый статус |
|---|---|---|---|---|---|
| H1 | `TestHandlePostMetrics_Valid` | `100.0, [99,98], nil` | — | `POST /metrics` | `200` |
| H2 | `TestHandlePostMetrics_RedisUnavailable` | `0, nil, errors.New("fail")` | — | `POST /metrics` | `503` |
| H3 | `TestHandleAnalyze_RedisUnavailable` | — | `nil, errors.New("fail")` | `GET /analyze` | `503` |
| H4 | `TestHandleAnalyze_EmptyWindow` | — | `nil, nil` | `GET /analyze` | `404` |
| H5 | `TestHandleAnalyze_WithRedisData` | `100.0, [99,98], nil` | `[]float64{100,99,98}` | `GET /analyze` | `200`, `windowSize=2` |
| H6 | `TestHandleAnalyze_AfterAnomaly` | `350.0, 50×100.0, nil` | — | `POST` (350) + `GET /analyze` | `200`, `isAnomaly=true` |

### Интеграционные тесты (Redis)

| № | Имя теста | Подготовка | Действие | Ожидаемый результат |
|---|---|---|---|---|
| I1 | `TestRedisClient_ConnectionFailed` | Адрес `nonexistent:19999` | `NewRedisClient()` | `err` содержит "redis ping failed" |
| I2 | `TestRedisClient_PingSuccess` | Запущенный Redis на `localhost:6379` | `NewRedisClient("localhost:6379", "", "test")` | `err=nil` |
| I3 | `TestRedisClient_UpdateAndRead` | Redis запущен | 5× `UpdateAndRead(100.0)` | `current=100.0`, `len(history)=4` |
| I4 | `TestRedisClient_WindowSize` | Redis запущен, ключ очищен | 55× `UpdateAndRead(100.0)` + `ReadWindow()` | `len(result)=51` |
| I5 | `TestRedisClient_ValueConsistency` | Redis запущен, ключ очищен | `UpdateAndRead(42.5)`, затем `ReadWindow()` | `result[0]=42.5` |

---

## 7. Ограничения, риски и блокеры

### Ограничения

- **Один экземпляр Redis.** План предполагает один Redis-сервер, один клиент. Множество реплик приложения не поддерживается на этом этапе.
- **Таймаут 2 секунды.** Все операции с Redis имеют жёсткий таймаут 2 секунды. Это может быть недостаточно при высокой задержке сети.
- **Точность float64.** Значения RPS сериализуются как строки с 6 знаками после запятой (`fmt.Sprintf("%.6f", rps)`). Потеря точности на значениях с большей дробной частью возможна, но для метрик RPS достаточно.
- **`analysis.Analyze` вызывается дважды.** Один раз в `Engine.Run()` для POST-ответа, второй раз в `HandleAnalyze` для GET. Это не проблема — функция чистая и быстрые, но означает дублирование вычислений. Исправится на этапе 05 кэшированием.

### Риски

| Риск | Вероятность | Митигация |
|---|---|---|
| `go-redis` конфликтует с существующими зависимостями | Низкая | В `go.mod` пока нет внешних зависимостей. `go get` добавит `go-redis` и его транзитивные зависимости (например, `github.com/cespare/xxhash/v2`, `github.com/redis/go-redis/extra/rediscmd/v9`). |
| Горутина engine блокируется при недоступном Redis | Низкая | `UpdateAndRead` имеет таймаут 2 секунды. Если Redis недоступен, ошибка возвращается быстро (DialTimeout). Пропущенное событие — goroutine переходит к следующему. |
| HTTP-запрос POST блокируется при ожидании engine | Средняя | Канал `eventsCh` буферизован ёмкостью 1. HTTP-обработчик отправляет событие и ждёт ответа. Если Redis недоступен, goroutine пропускает событие — ответ никогда не придёт, и HTTP-запрос зависнет. **Решение:** обработать это в коде — если `UpdateAndRead` в engine возвращает ошибку, всё равно отправить результат в `resp` с `IsAnomaly=false` и `IsWarmup=true`. |
| Парсинг float64 из Redis-строк падает | Низкая | `strconv.ParseFloat` с `64` битами. Если Redis вернёт нечисловую строку — ошибка. Но мы всегда пишем через `fmt.Sprintf("%.6f", rps)`, так что строки всегда валидны. |

### Критический риск: блокировка POST при ошибке Redis в engine

Если Redis недоступен, `UpdateAndRead` в `Engine.Run()` возвращает `err != nil`, и goroutine делает `continue` — не пишет в `ev.resp`. HTTP-обработчик блокируется в `<-resp` навсегда.

**Решение:** при ошибке Redis в `Engine.Run()` всё равно отправить в `ev.resp` дефолтный результат:

```go
if err != nil {
    result := Result{
        Prediction: 0,
        IsAnomaly:  false,
        WindowSize: 0,
        IsWarmup:   true,
    }
    e.mu.Lock()
    e.currentResult = result
    e.hasData = false
    e.mu.Unlock()
    ev.resp <- result
    continue
}
```

Это гарантирует, что HTTP-запрос не зависнет. Факт недоступности Redis будет виден через `503` из HTTP-хендлера на этапе `UpdateAndRead` до `ProcessEvent`.

### Блокеры

- **Redis должен быть запущен для интеграционных тестов.** Юнит-тесты на mock работают без Redis.
- **`go get github.com/redis/go-redis/v9`** — требует интернет-соединения для загрузки модуля (если нет в `go.sum`).

---

## 8. Вопросы для согласования

Нет несогласованных существенных решений. Архитектурные решения приняты:

1. **`LPUSH` — newest-first.** Первое значение в списке (индекс 0) — самое свежее. История — индексы 1..N. Это согласовано с требованием «первый возвращённый элемент — текущее значение, остальные — история».
2. **`LTRIM 0 50` — 51 элемент.** Список содержит текущее значение + 50 предыдущих. `analysis.Analyze` получает `len(ws)-1` элементов истории.
3. **`MULTI/EXEC` через `TxPipeline()`.** Три команды в одной транзакции: `LPUSH`, `LTRIM`, `LRANGE`. Атомарность гарантирована Redis.
4. **`503` при недоступности Redis.** Оба эндпоинта возвращают `503` если Redis недоступен — не кэшируют старые результаты.
5. **`GET /analyze` вычисляет анализ напрямую.** Не использует `engine.GetAnalyze()` — читает окно из Redis и вызывает `analysis.Analyze` в HTTP-хендлере. Это обеспечивает актуальный результат и согласованность с Redis.
6. **Дублирование `UpdateAndRead`.** Вызывается в HTTP-хендлере (проверка доступности Redis) и в engine (обновление + чтение). Два одинаковых вызова в секунду — нормально для Redis.

---

## 9. Итоговый список файлов

| Файл | Действие |
|---|---|
| `internal/redisclient/redisclient.go` | **Создать** — `WindowStore` интерфейс, `RedisClient` с `NewRedisClient`, `UpdateAndRead`, `ReadWindow`, `Close` |
| `internal/redisclient/redisclient_test.go` | **Создать** — 4 юнит-теста (R1–R4) на mock, 5 интеграционных тестов (I1–I5) с Redis |
| `internal/engine/engine.go` | **Изменить** — убрать `window []float64`, добавить `windowStore redisclient.WindowStore`, обновить `NewEngine`, `Run()` |
| `internal/engine/engine_test.go` | **Изменить** — адаптировать все 8 тестов к `NewEngine(ws redisclient.WindowStore)`, добавить mock |
| `internal/http/server.go` | **Изменить** — добавить `windowStore`, обновить `HandlePostMetrics` (проверка Redis), обновить `HandleAnalyze` (чтение из Redis) |
| `internal/http/server_test.go` | **Изменить** — добавить mock `WindowStore` в `newTestServer`, добавить тесты H9–H12 (503 Redis, empty window) |
| `cmd/server/main.go` | **Изменить** — создать `RedisClient` из env vars, передать `WindowStore` в engine и server |
| `go.mod` | **Изменить** — добавить `github.com/redis/go-redis/v9` через `go get` |
| `docs/plan.md` | Обновить статус этапа 04 → `completed` (после выполнения) |
| `docs/state.md` | Обновить checkpoint (после выполнения) |
