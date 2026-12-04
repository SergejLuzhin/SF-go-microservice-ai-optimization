# Этап 03: Обработка через goroutines и channels

**Статус:** `pending`
**Предыдущий этап:** 02 — `completed`

---

## 1. Цель и границы этапа

Подключить асинхронную обработку метрик: одно событие из `POST /metrics` передаётся в **одну** гутину-обработчик через буферизованный канал, обработчик хранит скользящее окно RPS-значений в памяти, обновляет его на каждое событие и вычисляет прогноз и флаг аномалии через `analysis.Analyze`. `GET /analyze` возвращает текущий результат анализа; до первого события — `404 Not Found`. Успешный `POST` возвращает HTTP-ответ **после** обработки события.

**Границы:**

- Новый пакет `internal/engine` — одиночный обработчик с окном в памяти и каналом.
- Изменение `internal/http/server.go` — внедрение ссылки на engine, новый маршрут `GET /analyze`, обновление `HandlePostMetrics`.
- Изменение `cmd/server/main.go` — создание и запуск engine, передача в Server.
- Тесты: пакет `internal/engine/engine_test.go`.

**Не входит в этап:**

- Redis-окно (этап 04).
- Prometheus-метрики приложения (этап 06).
- Кэширование `GET /analyze` (этап 05).
- Контейнеризация и Kubernetes (Часть 2).

---

## 2. Связанные исходные файлы, пакеты и зависимости

### Существующие файлы (читать, не изменять, кроме указанных)

| Файл | Роль |
|---|---|
| `internal/http/server.go` | Изменить: добавить поле `engine`, новый маршрут, обновить `HandlePostMetrics` |
| `internal/http/server_test.go` | Обновить: адаптация существующих тестов к новой структуре Server |
| `internal/http/metrics_request.go` | Не изменять — валидация остаётся |
| `internal/http/metrics_request_test.go` | Не изменять |
| `internal/http/healthz_test.go` | Не изменять |
| `internal/analysis/analysis.go` | Не изменять — `Analyze` остаётся чистым |
| `internal/analysis/synthetic.go` | Не изменять |
| `internal/analysis/analysis_test.go` | Не изменять |
| `internal/analysis/synthetic_test.go` | Не изменять |
| `cmd/server/main.go` | Изменить: создать и запустить engine, передать в Server |
| `go.mod` | Не изменять — внешних зависимостей нет |

### Создаваемые файлы

| Файл | Назначение |
|---|---|
| `internal/engine/engine.go` | Пакет `engine`: структура `Engine`, goroutine-обработчик, channel-интерфейс, чтение состояния |
| `internal/engine/engine_test.go` | Юнит-тесты `Engine`: пустое окно, прогрев, аномалия, параллельные запросы (`-race`) |

### Зависимости

- Только стандартная библиотека + существующий пакет `internal/analysis`.
- Никаких новых внешних модулей.

---

## 3. Публичные сигнатуры и контракты

### 3.1 Engine

```go
package engine

type Engine struct {
    // ... внутреннее состояние
}

func NewEngine() *Engine
func (e *Engine) Run()
func (e *Engine) ProcessEvent(rps float64, resp chan<- Result)
func (e *Engine) GetAnalyze() (Result, bool)
func (e *Engine) Shutdown()
```

**`NewEngine()`** — создаёт буферизованный канал для входящих событий (размер 1), пустое окно, обнуляет текущий результат.

**`Run()`** — запускает одну горутину-обработчик, которая бесконечно читает события из канала `eventsCh`. На каждом событии:
1. Добавляет RPS-значение в окно.
2. Обрезает окно до последних 50 значений.
3. Вызывает `analysis.Analyze(window, rps)`.
4. Сохраняет результат в поле `currentResult` (атомарно через `sync.Mutex`).
5. Пишет результат в `resp` (канал ответа на одно событие).

**`ProcessEvent(rps float64, resp chan<- Result)`** — отправляет `{rps, resp}` в канал `eventsCh`. Вызывающий блокируется до получения результата в `resp`.

**`GetAnalyze() (Result, bool)`** — возвращает `currentResult` и флаг `ok`. Если `ok == false`, окно пусто (до первого события). Если `ok == true`, возвращает последнее сохранённое состояние.

**`Shutdown()`** — закрывает канал `eventsCh` и ждёт завершения горутины (через `sync.WaitGroup`).

**`Result`** — структура:

```go
type Result struct {
    Prediction  float64
    IsAnomaly   bool
    WindowSize  int
    IsWarmup    bool
}
```

`IsWarmup` — `true`, если `WindowSize < 50` (прогрев). `IsAnomaly` — результат z-score.

### 3.2 HTTP-контракт

#### POST /metrics

1. Валидация JSON — как на этапе 01 (через `ParseMetricsRequest`).
2. При ошибке валидации — `400 Bad Request` (без изменений).
3. При валидном вводе: извлечь `rps`, создать буферизованный `resp` канал ёмкостью 1, вызвать `engine.ProcessEvent(rps, resp)`, дождаться результата, вернуть `200 OK` с телом `{"accepted":true,"anomaly":false}` (или `true` если аномалия).

**Важно:** HTTP-обработчик **не читает и не изменяет** окно напрямую — только через engine.

#### GET /analyze

1. Вызвать `engine.GetAnalyze()`.
2. Если `ok == false` — окно пусто, вернуть `404 Not Found` с телом `{"error":"no data"}`.
3. Если `ok == true` — вернуть `200 OK` с телом:

```json
{
  "prediction": 100.5,
  "isAnomaly": false,
  "windowSize": 5,
  "isWarmup": true
}
```

#### GET /healthz

Без изменений — `200 OK`, `{"status":"ok"}`.

---

## 4. Детальные шаги реализации

### Шаг 1. Создать пакет `internal/engine/engine.go`

1. Определить типы:

```go
package engine

import (
    "go-microservice-ai-optimization/internal/analysis"
    "sync"
)

type Result struct {
    Prediction float64
    IsAnomaly  bool
    WindowSize int
    IsWarmup   bool
}

type Engine struct {
    mu             sync.Mutex
    eventsCh       chan event
    window         []float64
    currentResult  Result
    hasData        bool
    wg             sync.WaitGroup
}

type event struct {
    rps  float64
    resp chan<- Result
}
```

2. Реализовать `NewEngine()`:
   - `eventsCh = make(chan event, 1)` — буфер 1.
   - `window = make([]float64, 0, 50)` — срез с резервом 50.
   - `currentResult = Result{}`.
   - `hasData = false`.

3. Реализовать `Run()`:
   - `e.wg.Add(1)`.
   - `go func() { defer e.wg.Done(); for ev := range e.eventsCh { ... } }()`.
   - Внутри цикла:
     - `e.window = append(e.window, ev.rps)`.
     - Если `len(e.window) > 50`, обрезать: `e.window = e.window[len(e.window)-50:]`.
     - Вызвать `pred, anom := analysis.Analyze(e.window, ev.rps)`.
     - `result := Result{Prediction: pred, IsAnomaly: anom, WindowSize: len(e.window), IsWarmup: len(e.window) < 50}`.
     - `e.mu.Lock(); e.currentResult = result; e.hasData = true; e.mu.Unlock()`.
     - `ev.resp <- result` — запись в ответ.

4. Реализовать `ProcessEvent(rps float64, resp chan<- Result)`:
   - `e.eventsCh <- event{rps: rps, resp: resp}` — блокируется до принятия горбутиной.

5. Реализовать `GetAnalyze() (Result, bool)`:
   - `e.mu.Lock(); defer e.mu.Unlock()`.
   - Возврат `e.currentResult, e.hasData`.

6. Реализовать `Shutdown()`:
   - `close(e.eventsCh)`.
   - `e.wg.Wait()`.

7. Форматирование: `gofmt -w internal/engine/engine.go`.

### Шаг 2. Обновить `internal/http/server.go`

1. Добавить импорт `"go-microservice-ai-optimization/internal/engine"`.

2. Обновить структуру `Server`:

```go
type Server struct {
    Addr   string
    engine *engine.Engine
    mux    *http.ServeMux
}
```

3. Обновить `NewServer(addr string)` — принять опциональный engine:

```go
func NewServer(addr string, eng *engine.Engine) *Server {
    return &Server{
        Addr:   addr,
        engine: eng,
        mux:    http.NewServeMux(),
    }
}
```

4. Обновить `SetupRoutes()`:

```go
func (s *Server) SetupRoutes() {
    s.mux.HandleFunc("GET /healthz", s.HandleHealthz)
    s.mux.HandleFunc("POST /metrics", s.HandlePostMetrics)
    s.mux.HandleFunc("GET /analyze", s.HandleAnalyze)
}
```

5. Обновить `HandlePostMetrics`:

```go
func (s *Server) HandlePostMetrics(w http.ResponseWriter, r *http.Request) {
    req, err := ParseMetricsRequest(r)
    if err != nil {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusBadRequest)
        _, _ = w.Write([]byte(`{"error":"` + err.Error() + `"}`))
        return
    }

    resp := make(chan engine.Result, 1)
    s.engine.ProcessEvent(req.RPS, resp)
    result := <-resp

    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    _, _ = w.Write([]byte(`{"accepted":true,"anomaly":` + fmt.Sprintf("%t", result.IsAnomaly) + `}`))
}
```

6. Добавить `HandleAnalyze`:

```go
func (s *Server) HandleAnalyze(w http.ResponseWriter, r *http.Request) {
    if r.Method != http.MethodGet {
        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        return
    }

    result, ok := s.engine.GetAnalyze()
    if !ok {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusNotFound)
        _, _ = w.Write([]byte(`{"error":"no data"}`))
        return
    }

    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(http.StatusOK)
    _, _ = w.Write([]byte(fmt.Sprintf(
        `{"prediction":%f,"isAnomaly":%t,"windowSize":%d,"isWarmup":%t}`,
        result.Prediction, result.IsAnomaly, result.WindowSize, result.IsWarmup,
    )))
}
```

7. Форматирование: `gofmt -w internal/http/server.go`.

### Шаг 3. Обновить `cmd/server/main.go`

1. Добавить импорт `"go-microservice-ai-optimization/internal/engine"`.

2. В `main()`:

```go
eng := engine.NewEngine()
eng.Run()
defer eng.Shutdown()

srv := apphttp.NewServer(":" + port, eng)
srv.SetupRoutes()
```

3. Форматирование: `gofmt -w cmd/server/main.go`.

### Шаг 4. Обновить тесты HTTP-пакета

1. В `server_test.go`:
   - Создать вспомогательную функцию `newTestServer()`, которая создаёт `engine.Engine`, запускает `Run()`, и передаёт в `NewServer`.
   - Обновить все существующие тесты для использования `newTestServer()`.
   - Добавить тест `TestHandleAnalyze_Empty` — после создания сервера, но до POST, `GET /analyze` должен вернуть 404.
   - Добавить тест `TestHandlePostMetrics_ReturnsAnomalyFlag` — POST с выбросом, проверить `"anomaly":true` в ответе.

### Шаг 5. Написать тесты `internal/engine/engine_test.go`

1. **Тест E1: `TestEngine_EmptyWindow`** — создать engine, не вызывать `ProcessEvent`, вызвать `GetAnalyze`, убедиться что `ok == false`.

2. **Тест E2: `TestEngine_SingleEvent`** — вызвать `ProcessEvent(100.0, resp)`, прочитать результат. `WindowSize == 1`, `IsWarmup == true`, `Prediction == 100.0`, `IsAnomaly == false`.

3. **Тест E3: `TestEngine_Warmup`** — послать 30 событий, прочитать `GetAnalyze()`. `WindowSize == 30`, `IsWarmup == true`.

4. **Тест E4: `TestEngine_PostWarmup`** — послать 50 событий, потом 51-е. `GetAnalyze()` возвращает `IsWarmup == false`, `WindowSize == 50` (окно обрезано).

5. **Тест E5: `TestEngine_AnomalyDetection`** — послать 50 событий со значением 100.0, затем событие 350.0. `GetAnalyze()` возвращает `IsAnomaly == true`.

6. **Тест E6: `TestEngine_NormalEvent`** — послать 50 событий со значением 100.0, затем событие 105.0. `GetAnalyze()` возвращает `IsAnomaly == false`.

7. **Тест E7: `TestEngine_ParallelRequests`** — запустить 20 горутин, каждая вызывает `ProcessEvent`. Все должны завершиться без race. Проверить что `GetAnalyze` после всех вернёт `WindowSize >= 20` и `ok == true`.

8. **Тест E8: `TestEngine_Shutdown`** — запустить engine, послать несколько событий, вызвать `Shutdown()`, убедиться что функция не паникует и возвращает управление.

### Шаг 6. Проверки

Выполнить последовательно из корня репозитория:

```bash
# 1. Форматирование
gofmt -l ./...

# 2. Сборка
go build ./...

# 3. Тесты с race detector (критично — есть goroutines)
go test -race ./internal/engine/ -v

# 4. Тесты HTTP-пакета с race
go test -race ./internal/http/ -v

# 5. Все тесты пакета analysis (не должны упасть)
go test -race ./internal/analysis/ -v

# 6. Полный прогон
go test -race ./... -v
```

---

## 5. Критерии приёмки

| # | Критерий | Способ проверки |
|---|---|---|
| 1 | `go build ./...` проходит без ошибок | Команда из §6 |
| 2 | `gofmt -l` не выводит файлов | Команда из §6 |
| 3 | Один обработчик-goroutine (не одна на событие) | Факт: `Run()` создаёт ровно одну горутину через `go func()` |
| 4 | Буферизованный канал ответа ёмкостью 1 | Проверка кода: `make(chan engine.Result, 1)` |
| 5 | `POST /metrics` с валидным JSON возвращает `200 OK` с полем `anomaly` | HTTP-тест |
| 6 | `POST /metrics` с невалидным JSON возвращает `400` | HTTP-тест (существующий, проверен на этапе 01) |
| 7 | `GET /analyze` до первого POST возвращает `404` | HTTP-тест |
| 8 | `GET /analyze` после событий возвращает `200` с прогнозом и флагом аномалии | HTTP-тест |
| 9 | `GET /analyze` с `isWarmup: true` при windowSize < 50 | HTTP-тест |
| 10 | `GET /analyze` с `isWarmup: false` при windowSize >= 50 | HTTP-тест |
| 11 | Выброс (>2σ) детектируется: `IsAnomaly == true` | Тест E5 |
| 12 | Обычное значение в окне: `IsAnomaly == false` | Тест E6 |
| 13 | `go test -race ./internal/engine/ -v` — гонок нет | Команда из §6 |
| 14 | `go test -race ./internal/http/ -v` — гонок нет | Команда из §6 |
| 15 | `go test -race ./... -v` — все тесты проходят | Команда из §6 |
| 16 | Нет внешних зависимостей в `go.mod` | Проверка `go.mod` |
| 17 | Окно не изменяется HTTP-обработчиком напрямую | Факт: только `engine.ProcessEvent` |
| 18 | `cmd/server/main.go` запускает engine и передаёт в Server | Факт |

---

## 6. Тест-кейсы (детализация)

### Юнит-тесты `Engine`

| № | Имя теста | Действие | Ожидаемый результат |
|---|---|---|---|
| E1 | `TestEngine_EmptyWindow` | `NewEngine` + `GetAnalyze` | `ok == false` |
| E2 | `TestEngine_SingleEvent` | `ProcessEvent(100.0, resp)` + чтение | `WindowSize=1`, `IsWarmup=true`, `Prediction=100.0`, `IsAnomaly=false` |
| E3 | `TestEngine_Warmup` | 30 `ProcessEvent(100.0)` + `GetAnalyze` | `WindowSize=30`, `IsWarmup=true` |
| E4 | `TestEngine_PostWarmup` | 51 `ProcessEvent(100.0)` + `GetAnalyze` | `WindowSize=50` (обрезка), `IsWarmup=false` |
| E5 | `TestEngine_AnomalyDetection` | 50×`100.0`, затем `350.0` + `GetAnalyze` | `IsAnomaly=true` |
| E6 | `TestEngine_NormalEvent` | 50×`100.0`, затем `105.0` + `GetAnalyze` | `IsAnomaly=false` |
| E7 | `TestEngine_ParallelRequests` | 20 параллельных `ProcessEvent` + `GetAnalyze` | `WindowSize>=20`, `ok=true`, `-race` чист |
| E8 | `TestEngine_Shutdown` | `Run()`, несколько событий, `Shutdown()` | Возвращается, без паники |

### HTTP-тесты (`httptest`)

| № | Имя теста | Метод + подготовка | Ожидаемый статус и тело |
|---|---|---|---|
| H1 | `TestHandlePostMetrics_Valid` | `POST /metrics`, валидный JSON | `200`, `{"accepted":true,"anomaly":false}` |
| H2 | `TestHandlePostMetrics_InvalidJSON` | `POST /metrics`, `"bad"` | `400`, `{"error":"..."}` |
| H3 | `TestHandleAnalyze_Empty` | `GET /analyze` до POST | `404`, `{"error":"no data"}` |
| H4 | `TestHandleAnalyze_AfterPost` | 1×`POST /metrics`, затем `GET /analyze` | `200`, содержит `prediction`, `isAnomaly` |
| H5 | `TestHandleAnalyze_Warmup` | 10×`POST /metrics`, затем `GET /analyze` | `200`, `isWarmup: true` |
| H6 | `TestHandleAnalyze_PostWarmup` | 51×`POST /metrics`, затем `GET /analyze` | `200`, `isWarmup: false` |
| H7 | `TestHandleAnalyze_AfterAnomaly` | 50×`POST` (RPS=100) + 1×`POST` (RPS=350) + `GET /analyze` | `200`, `isAnomaly: true` |
| H8 | `TestHandlePostMetrics_AcceptedZeroRPS` | `POST /metrics`, `"rps":0` | `200`, `"anomaly":false` |

---

## 7. Команды проверки

```bash
# Корень репозитория

# 1. Форматирование — не должно выводить файлов
gofmt -l ./...

# 2. Сборка всего
go build ./...

# 3. Тесты engine с race detector
go test -race ./internal/engine/ -v -cover

# 4. Тесты http с race detector
go test -race ./internal/http/ -v -cover

# 5. Тесты analysis (не должны сломаться)
go test -race ./internal/analysis/ -v -cover

# 6. Полный прогон всех тестов с race
go test -race ./... -v

# 7. Быстрый smoke-тест вручную (после сборки):
# go run cmd/server/main.go &
# curl -s http://localhost:8080/healthz
# curl -s -X POST http://localhost:8080/metrics -d '{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}'
# curl -s http://localhost:8080/analyze
# curl -s -X POST http://localhost:8080/metrics -d '{"timestamp":"2026-01-15T10:30:01Z","cpu":50,"rps":350}'
# curl -s http://localhost:8080/analyze
# kill %1
```

---

## 8. Ограничения, риски и блокеры

### Ограничения

- Окно хранится в памяти обработчика — данные теряются при перезапуске (заменится на Redis на этапе 04).
- Один обработчик — не горизонтальное масштабирование (это корректно для этапа; Redis-окно на этапе 04 подготовит переход к общему состоянию).
- `fmt.Sprintf` для JSON-тела — безопасно при текущих типах `float64` и `bool`, без пользовательского ввода.

### Риски

| Риск | Вероятность | Митигация |
|---|---|---|
| Гонка при параллельных `ProcessEvent` | Низкая | Канал `eventsCh` синхронизируетgoroutine; mutex защищает `currentResult`. Тест E7 + `-race` подтверждает. |
| Блокировка горутины при закрытом ответном канале | Низкая | Канал `resp` создаётся как `make(chan engine.Result, 1)` — буфер 1. Даже если HTTP-клиент отбросил соединение, goroutine запишет в буфер и выйдет. |
| Обновление `SetupRoutes` при тестировании | Средняя | Существующие тесты используют `NewServer` без engine. Обновить `NewServer` для приёма engine (возможно nil для старых тестов, или создать тестовый engine). |
| `fmt.Sprintf` для JSON не экранирует спецсимволы | Низкая | В JSON попадают только числа и булевы значения Go — не требуют экранирования. |

### Блокеры

- **Нет блокеров.** Этап опирается только на `go.mod`, `internal/analysis` и стандартную библиотеку.

---

## 9. Вопросы для согласования

Нет несогласованных существенных решений. Архитектурные решения приняты:

1. **Один обработчик-goroutine** — соответствует требованию «не запускать новую goroutine для каждого события».
2. **Буферизованный канал ответа ёмкостью 1** — соответствует требованию «чтобы отменённый запрос не оставил обработчик заблокированным».
3. **`GetAnalyze` читает через mutex** — безопасное чтение без блокировки горутины на HTTP-I/O.
4. **POST возвращает 200 после обработки** — не 202 Accepted. Соответствует требованию «успешный POST возвращать после обработки».

---

## 10. Итоговый список файлов

| Файл | Действие |
|---|---|
| `internal/engine/engine.go` | **Создать** — `Engine`, `Result`, `NewEngine`, `Run`, `ProcessEvent`, `GetAnalyze`, `Shutdown` |
| `internal/engine/engine_test.go` | **Создать** — 8 тестов: E1–E8 (пустое окно, событие, прогрев, пост-прогрев, аномалия, нормальное, параллельные, shutdown) |
| `internal/http/server.go` | **Изменить** — добавить поле `engine`, маршрут `GET /analyze`, обновить `HandlePostMetrics`, обновить `NewServer` |
| `internal/http/server_test.go` | **Изменить** — добавить `newTestServer()`, обновить тесты, добавить H1–H8 |
| `cmd/server/main.go` | **Изменить** — создать `engine.Engine`, запустить `Run()`, передать в `NewServer` |
| `docs/plan.md` | Обновить статус этапа 03 → `completed` (после выполнения) |
| `docs/state.md` | Обновить checkpoint (после выполнения) |
