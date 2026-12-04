# Этап 18. Исправить обработку ошибок Redis

**Статус:** completed
**Источник:** refactor-plan.md, этап 18

---

## 1. Цель и границы этапа

**Цель.** Устранить дефект: `HandlePostMetrics` в `internal/http/server.go` всегда отвечает `200 OK` и увеличивает счётчики `IncAccepted()` / `IncAnomaly()`, даже когда `UpdateAndRead` возвращает ошибку (Redis недоступен, таймаут и т.п.).

**Границы.** Изменяются только:
- `internal/engine/engine.go` — поле `Err error` в `Result`; заполнение при ошибке в `Run()`.
- `internal/http/server.go` — проверка `result.Err != nil` в `HandlePostMetrics` и ответ `503`.
- `internal/http/server_test.go` — регрессионный тест на сценарий: Ping успешен, но `UpdateAndRead` возвращает ошибку.
- `internal/engine/engine_test.go` — тест обработки ошибки на уровне Engine.

**Не входит в этап.** Изменение интерфейса `redisclient.WindowStore`, `ProcessEvent`, маршрутизации, k8s-манифестов, зависимостей.

---

## 2. Связанные файлы, пакеты и зависимости

| Файл | Роль |
|---|---|
| `internal/engine/engine.go` | Тип `Result`, метод `Run()`, `ProcessEvent()`, `GetAnalyze()` |
| `internal/http/server.go` | `HandlePostMetrics()`, `Server` struct |
| `internal/http/server_test.go` | `testWindowStore`, `testMetricsCollector`, существующие тесты |
| `internal/engine/engine_test.go` | `testWindowStore`, тесты Engine |
| `internal/redisclient/redisclient.go` | `WindowStore` interface — **не менять** |
| `go.mod` | Зависимости — **не менять** |

**Поток данных (до исправления):**

```
POST /metrics
  → ParseMetricsRequest (400 при ошибке)
  → Ping() (503 при ошибке)
  → ProcessEvent(rps, resp)  // event → eventsCh
  → <-resp  // Result ← Run()
  → IncAccepted()  // BUG: без проверки ошибки
  → IncAnomaly()   // BUG
  → 200 OK         // BUG
```

**Поток данных (после исправления):**

```
POST /metrics
  → ParseMetricsRequest (400 при ошибке)
  → Ping() (503 при ошибке)
  → ProcessEvent(rps, resp)
  → result := <-resp
  → if result.Err != nil → 503, без IncAccepted / IncAnomaly
  → IncAccepted() / IncAnomaly()  // только при успехе
  → 200 OK
```

---

## 3. Пошаговые действия

### Действие 1. Добавить поле `Err error` в `engine.Result`

**Файл:** `internal/engine/engine.go`, строки 9–14.

**Текущий код:**
```go
type Result struct {
	Prediction float64
	IsAnomaly  bool
	WindowSize int
	IsWarmup   bool
}
```

**Станет:**
```go
type Result struct {
	Prediction float64
	IsAnomaly  bool
	WindowSize int
	IsWarmup   bool
	Err        error
}
```

Это минимальное изменение — одно поле в существующем struct. Не создаёт нового типа, не меняет сигнатуру `ProcessEvent`.

### Действие 2. Заполнять `Err` при ошибке в `engine.Run()`

**Файл:** `internal/engine/engine.go`, строки 44–57.

**Текущий код (обработка ошибки):**
```go
if err != nil {
	result := Result{
		Prediction: 0,
		IsAnomaly:  false,
		WindowSize: 0,
		IsWarmup:   true,
	}
	// ... сохранение, отправка ...
	ev.resp <- result
	continue
}
```

**Станет:**
```go
if err != nil {
	result := Result{
		Prediction: 0,
		IsAnomaly:  false,
		WindowSize: 0,
		IsWarmup:   true,
		Err:        err,
	}
	// ... остальное без изменений ...
	ev.resp <- result
	continue
}
```

Единственное изменение — добавление `Err: err` в структуру Result.

### Действие 3. Проверять `result.Err` в `HandlePostMetrics`

**Файл:** `internal/http/server.go`, строки 58–91.

**Текущий код (после `result := <-resp`):**
```go
result := <-resp

s.collector.IncAccepted()
if result.IsAnomaly {
	s.collector.IncAnomaly()
}

s.collector.ObservePostDuration(time.Since(start))

w.Header().Set("Content-Type", "application/json")
w.WriteHeader(http.StatusOK)
_, _ = w.Write([]byte(`{"accepted":true,"anomaly":` + ...))
```

**Станет:**
```go
result := <-resp

if result.Err != nil {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"error":"Redis unavailable"}`))
	return
}

s.collector.IncAccepted()
if result.IsAnomaly {
	s.collector.IncAnomaly()
}

s.collector.ObservePostDuration(time.Since(start))

w.Header().Set("Content-Type", "application/json")
w.WriteHeader(http.StatusOK)
_, _ = w.Write([]byte(`{"accepted":true,"anomaly":` + ...))
```

Ключевое изменение: проверка `result.Err != nil` **до** инкремента счётчиков. При ошибке — ответ `503` и `return`, счётчики не трогаются.

### Действие 4. Добавить регрессионный тест в `server_test.go`

**Файл:** `internal/http/server_test.go`.

Добавить тест `TestHandlePostMetrics_RedisWriteError`. Сценарий:

1. Создать сервер через `newTestServerWithRedisErr` — `testWindowStore` с `returnErr` не-nil. Это означает `Ping()` вернёт ошибку (строка 56: `return tws.returnErr`).
   
   **Внимание:** текущий `newTestServerWithRedisErr` устанавливает `returnErr`, который влияет и на `Ping()`, и на `UpdateAndRead`. Для регрессионного теста нужен сценарий, где `Ping()` успешен, но `UpdateAndRead` возвращает ошибку.
   
   **Решение:** создать новую функцию-помощник `newTestServerWithWriteErr` и новый mock:

```go
type testWindowStoreWriteErr struct {
	testWindowStore // наследуем базовые методы
}

func (t *testWindowStoreWriteErr) UpdateAndRead(rps float64) (float64, []float64, error) {
	return 0, nil, errors.New("redis write error")
}

func (t *testWindowStoreWriteErr) Ping() error {
	return nil
}
```

2. Создать сервер с этим моком и `testMetricsCollector`.
3. Отправить валидный POST `/metrics`.
4. Проверить:
   - Код ответа = `http.StatusServiceUnavailable` (503)
   - Тело содержит `"error"`
   - `collector.accepted == 0`
   - `collector.anomaly == 0`
   - `collector.durObs == false` (гистограмма тоже не должна фиксироваться при ошибке — или оставить `NOT_RUN` для этого поля, но `accepted` и `anomaly` — обязательная проверка)

**Фактическая реализация helper-функции:**

В `server_test.go` добавить:

```go
type testWindowStoreWriteErr struct {
	testWindowStore
}

func (t *testWindowStoreWriteErr) Ping() error {
	return nil
}

func (t *testWindowStoreWriteErr) UpdateAndRead(rps float64) (float64, []float64, error) {
	return 0, nil, errors.New("redis write error")
}

func newTestServerWithWriteErr(t *testing.T) *Server {
	t.Helper()
	tws := &testWindowStoreWriteErr{
		testWindowStore: testWindowStore{readData: nil},
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	collector := &testMetricsCollector{}
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()
	// Для доступа к collector в тесте — сохранить через поле или вернуть
	// Проще всего: вернуть и сервер, и collector
	_ = collector
	_ = tws
	// ...
}
```

**Альтернатива (проще):** Использовать `newTestServer` (где `Ping()` успешен), но после создания сервера установить `returnErr` на моке:

```go
func TestHandlePostMetrics_RedisWriteError(t *testing.T) {
	srv := newTestServer(t)
	// Установить ошибку только на UpdateAndRead, но Ping() уже прошёл — ошибка будет на этапе Write
	tws := srv.windowStore.(*testWindowStore)
	tws.returnErr = errors.New("redis write error")

	body := `{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}`
	req := httptest.NewRequest(http.MethodPost, "/metrics", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"error"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}
```

**Но:** этот подход не проверяет счётчики. Нужно получить доступ к collector. Поскольку `collector` скрыт в `Server`, придётся либо добавить тестовое поле, либо использовать новый helper.

**Рекомендуемый подход — создать helper, возвращающий и сервер, и collector:**

```go
func newTestServerWithWriteErr(t *testing.T) (*Server, *testMetricsCollector) {
	t.Helper()
	tws := &testWindowStoreWriteErr{
		testWindowStore: testWindowStore{readData: nil},
	}
	eng := engine.NewEngine(tws)
	eng.Run()
	t.Cleanup(func() { eng.Shutdown() })
	collector := &testMetricsCollector{}
	srv := NewServer(":8080", eng, tws, true, collector)
	srv.SetupRoutes()
	return srv, collector
}
```

Это чистое решение. `testWindowStoreWriteErr` переопределяет `Ping()` (возвращает nil) и `UpdateAndRead()` (возвращает ошибку).

### Действие 5. Добавить тест на обработку ошибки в Engine

**Файл:** `internal/engine/engine_test.go`.

Добавить тест `TestEngine_ErrorPropagation`. Сценарий:

1. Создать `testWindowStore` с `returnErr = errors.New("redis fail")`.
2. Создать Engine, запустить `Run()`.
3. Отправить событие через `ProcessEvent(100.0, resp)`.
4. Получить результат из `resp`.
5. Проверить:
   - `result.Err != nil`
   - `result.Prediction == 0`
   - `result.IsAnomaly == false`
   - `result.IsWarmup == true`

```go
func TestEngine_ErrorPropagation(t *testing.T) {
	mws := &testWindowStore{
		returnErr: errors.New("redis fail"),
	}
	e := NewEngine(mws)
	e.Run()
	defer e.Shutdown()

	resp := make(chan Result, 1)
	e.ProcessEvent(100.0, resp)
	result := <-resp

	if result.Err == nil {
		t.Fatal("expected Err to be set on error result")
	}
	if result.Prediction != 0 {
		t.Fatalf("expected Prediction=0, got %f", result.Prediction)
	}
	if result.IsAnomaly {
		t.Fatal("expected IsAnomaly=false on error")
	}
	if !result.IsWarmup {
		t.Fatal("expected IsWarmup=true on error")
	}
}
```

**Важно:** добавить `import "errors"` в `engine_test.go`, если его нет (проверяем: текущий import — `"math"`, `"sync"`, `"testing"`, `"time"` — `"errors"` отсутствует, нужно добавить).

### Действие 6. Обновить import в `engine_test.go`

Добавить `"errors"` в список импортов файла `internal/engine/engine_test.go`.

**Текущий import:**
```go
import (
	"math"
	"sync"
	"testing"
	"time"
)
```

**Станет:**
```go
import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)
```

---

## 4. Критерии приёмки и тест-кейсы

### Критерий приёмки 1: Ошибка записи передаётся из Engine в HTTP-обработчик

| Шаг | Действие | Ожидаемый результат |
|---|---|---|
| 1 | `UpdateAndRead` возвращает ошибку | `result.Err` не nil |
| 2 | `HandlePostMetrics` получает `result` с `Err != nil` | Код ответа 503 |

### Критерий приёмки 2: При ошибке — 503, без инкремента счётчиков

| Шаг | Действие | Ожидаемый результат |
|---|---|---|
| 1 | Ping успешен, `UpdateAndRead` возвращает ошибку | Код 503 |
| 2 | Проверить `collector.accepted` | 0 |
| 3 | Проверить `collector.anomaly` | 0 |
| 4 | Проверить тело ответа | содержит `"error"` |

### Критерий приёмки 3: Сохранён каналный контракт

| Проверка | Детали |
|---|---|
| `ProcessEvent` сигнатура | Не изменена: `(rps float64, resp chan<- Result)` |
| `Result` — расширение | Только добавлено поле `Err`, все существующие поля сохранены |
| `GET /analyze` | Не затронут |

### Критерий приёмки 4: Регрессионный тест — Ping OK, запись с ошибкой

| Шаг | Действие | Ожидаемый результат |
|---|---|---|
| 1 | Сервер с `Ping()→nil`, `UpdateAndRead→err` | — |
| 2 | POST `/metrics` с валидным JSON | — |
| 3 | Проверить код ответа | `503` |
| 4 | Проверить `accepted == 0` | Да |
| 5 | Проверить `anomaly == 0` | Да |

### Критерий приёмки 5: Успешная запись и существующий сценарий недоступного Redis

| Сценарий | Проверка |
|---|---|
| Успешная запись (Ping OK, UpdateAndRead OK) | Код 200, `accepted` инкрементируется |
| Redis полностью недоступен (Ping fail) | Существующий тест `TestHandlePostMetrics_RedisUnavailable` — 503 (должен пройти без изменений) |

---

## 5. Тест-кейсы

### Тест 1: `TestEngine_ErrorPropagation` (engine_test.go)
- **Суть:** Engine получает ошибку от `UpdateAndRead`, проверяет поле `Err` в Result.
- **Ожидаемый результат:** `result.Err != nil`, нулевые значения остальных полей.

### Тест 2: `TestHandlePostMetrics_RedisWriteError` (server_test.go)
- **Суть:** Ping успешен, но `UpdateAndRead` возвращает ошибку.
- **Ожидаемый результат:** HTTP 503, `accepted=0`, `anomaly=0`.

### Тест 3: `TestHandlePostMetrics_Valid` (существующий, должен пройти)
- **Суть:** Валидный POST, успешная обработка.
- **Ожидаемый результат:** HTTP 200, `accepted=true`.

### Тест 4: `TestHandlePostMetrics_RedisUnavailable` (существующий, должен пройти)
- **Суть:** `Ping()` возвращает ошибку.
- **Ожидаемый результат:** HTTP 503 (без изменений, это защита на уровне Ping).

### Тест 5: `TestMetricsAcceptedCounter` (существующий, должен пройти)
- **Суть:** Несколько успешных POST, проверка счётчика.
- **Ожидаемый результат:** `accepted == 5`.

### Тест 6: `TestMetricsAnomalyCounter` (существующий, должен пройти)
- **Суть:** 50 нормальных + 1 аномальный POST.
- **Ожидаемый результат:** `accepted == 51`, `anomaly == 1`.

---

## 6. Команды проверки

### Предварительные (после написания кода):
```bash
# Форматирование
gofmt -l internal/engine/engine.go internal/http/server.go internal/engine/engine_test.go internal/http/server_test.go

# Сборка всего проекта
go build ./...
```

### Основные тесты:
```bash
# Все unit-тесты
go test ./...

# Конкретные пакеты
go test ./internal/engine/...
go test ./internal/http/...
```

### Проверка на гонки (обязательна после добавления channel-кода):
```bash
go test -race ./...
go test -race ./internal/engine/...
go test -race ./internal/http/...
```

### Изолированный прогон новых тестов:
```bash
go test -v -run TestEngine_ErrorPropagation ./internal/engine/...
go test -v -run TestHandlePostMetrics_RedisWriteError ./internal/http/...
```

---

## 7. Риски и блокеры

| Риск | Вероятность | Митигация |
|---|---|---|
| `gofmt` изменит порядок полей или отступы | Низкая | Запустить `gofmt -w` после каждого изменения |
| Существующие тесты сломаются из-за нового поля `Err` (нулевое значение `nil`) | Очень низкая | `nil` в поле `error` — допустимое нулевое значение, все сравнения `result.IsAnomaly`, `result.Prediction` unaffected |
| `errors` не импортирован в `engine_test.go` | Низкая | Явно добавить в import-блок |
| `testWindowStoreWriteErr` конфликтует с `testWindowStore` | Низкая | Использовать композицию (встроенный `testWindowStore`) или отдельный тип |
| race detector обнаружит гонку в существующем коде | Низкая | Существующий код уже тестировался через `go test -race` (этап 17 подтвердил PASS) |

**Блокеры:** отсутствуют. Все изменения минимальные и локализованные.

---

## 8. Структура изменений (итого)

| Файл | Изменение |
|---|---|
| `internal/engine/engine.go` | +1 поле `Err error` в `Result`; +1 строка `Err: err` в блоке обработки ошибки |
| `internal/http/server.go` | +6 строк: проверка `result.Err != nil`, 503-ответ, return |
| `internal/engine/engine_test.go` | +1 import `"errors"`, +1 тест `TestEngine_ErrorPropagation` (~18 строк) |
| `internal/http/server_test.go` | +1 helper-тип `testWindowStoreWriteErr`, +1 helper-функция `newTestServerWithWriteErr`, +1 тест `TestHandlePostMetrics_RedisWriteError` (~30 строк) |

**Ориентировочный объём изменений:** ~60 строк добавлено, 0 удалено.

---

## 9. Примечания

- `ObservePostDuration` в текущем коде вызывается после `IncAccepted()`. После исправления она будет вызываться только при успешной обработке. Это корректно — метрика задержки должна отражать реальные завершённые запросы.
- `testWindowStoreWriteErr` переопределяет `Ping()` и `UpdateAndRead()`. Остальные методы (`ReadWindow`, `Close`, `GetCache`, `SetCache`) наследуются от встроенного `testWindowStore`.
- Приёмка полей `IsWarmup`, `WindowSize` при ошибке не является критичной для этого этапа — главное, что `Err` передаётся и HTTP-обработчик реагирует 503.

---

**STATUS: READY** — файл `stages/stage-18.md` готов к передаче субагенту-реализатору.
