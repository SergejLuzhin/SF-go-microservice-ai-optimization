# Этап 06 — Метрики приложения и диагностические логи

## Цель

Добавить Prometheus-метрики для отслеживания успешных приёмов `POST /metrics`, количества обнаруженных аномалий и гистограммы времени обработки POST. Реализовать новый маршрут `GET /metrics` для сбора метрик Prometheus-сервером. Добавить стандартное логирование Go для старта сервера, ошибок и обнаружения аномалий.

## Границы этапа

### Внутри этапа
- Добавление зависимости `github.com/prometheus/client_golang/prometheus`.
- Создание нового пакета `internal/metrics` с интерфейсом метрик и Prometheus-реализацией.
- Интеграция метрик в `internal/http/server.go` (HandlePostMetrics, SetupRoutes).
- Обновление `cmd/server/main.go` для создания и передачи метрик.
- Расширение тестовых моков для интерфейса метрик.
- Написание тестов для пакета `internal/metrics`.
- Написание тестов для нового маршрута `GET /metrics` и интеграционных проверок счётчиков.
- Добавление `fmt`, `log` в соответствующие файлы.

### Вне этапа (не делать)
- Не менять логику `HandleAnalyze`, Engine, analysis.
- Не добавлять метрики в GET /analyze — аномалия считается ТОЛЬКО внутри POST-обработки.
- Не вводить дополнительные labels в счётчики (без timestamp, без event-меток).
- Не трогать Dockerfile, Kubernetes-конфиги, Grafana.

## Связанные файлы

| Файл | Действие | Описание |
|---|---|---|
| `go.mod` | Изменить | Добавить `github.com/prometheus/client_golang/prometheus` |
| `internal/metrics/metrics.go` | **Создать** | Новый пакет: интерфейс Metrics, Prometheus-реализация |
| `internal/metrics/metrics_test.go` | **Создать** | Юнит-тесты для Prometheus-счётчиков и гистограммы |
| `internal/http/server.go` | Изменить | Поле metrics, новые imports, интеграция в HandlePostMetrics, новый маршрут GET /metrics |
| `internal/http/server_test.go` | Изменить | Интерфейс metricsMock, helper newTestServerWithMetrics, тесты GET /metrics |
| `cmd/server/main.go` | Изменить | Создание Collector, передача в NewServer, добавление логирования |
| `internal/http/healthz_test.go` | Изменить | Обновить helper newHealthzServer — добавить 5-й параметр collector |
| `internal/engine/engine_test.go` | Не менять | Engine не зависит от Collector |
| `internal/redisclient/redisclient_test.go` | Не менять | Тесты redisclient не зависят от Collector |

## Зависимости

```
github.com/prometheus/client_golang/prometheus
github.com/prometheus/client_golang/prometheus/promhttp
```

Команда: `go get github.com/prometheus/client_golang/prometheus github.com/prometheus/client_golang/prometheus/promhttp`

## Структура нового пакета `internal/metrics`

### Интерфейс

```go
package metrics

type Collector interface {
    IncAccepted()
    IncAnomaly()
    ObservePostDuration(duration time.Duration)
}
```

### Prometheus-реализация

```go
package metrics

import (
    "time"

    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/promauto"
)

type PrometheusCollector struct {
    accepted        *prometheus.CounterVec
    anomalies       *prometheus.CounterVec
    postDuration    *prometheus.HistogramVec
}

func NewPrometheusCollector() *PrometheusCollector {
    return &PrometheusCollector{
        accepted: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Namespace: "go_service",
                Name:      "metrics_accepted_total",
                Help:      "Total number of accepted POST /metrics requests",
            },
            nil, // no labels
        ),
        anomalies: promauto.NewCounterVec(
            prometheus.CounterOpts{
                Namespace: "go_service",
                Name:      "anomalies_total",
                Help:      "Total number of detected anomalies",
            },
            nil, // no labels
        ),
        postDuration: promauto.NewHistogramVec(
            prometheus.HistogramOpts{
                Namespace: "go_service",
                Name:      "post_duration_seconds",
                Help:      "Histogram of POST /metrics processing duration",
                Buckets:   prometheus.DefBuckets,
            },
            nil, // no labels
        ),
    }
}

func (c *PrometheusCollector) IncAccepted() {
    c.accepted.With(nil).Inc()
}

func (c *PrometheusCollector) IncAnomaly() {
    c.anomalies.With(nil).Inc()
}

func (c *PrometheusCollector) ObservePostDuration(d time.Duration) {
    c.postDuration.With(nil).Observe(d.Seconds())
}
```

### HTTP-экспозиция

В `SetupRoutes()` добавить маршрут:

```go
s.mux.Handle("GET /metrics", promhttp.Handler())
```

Этот маршрут идёт ПЕРЕД `POST /metrics`, поскольку Go 1.22+ `http.ServeMux` обрабатывает точные совпадения методов. Метод `Handle` (с методом в пути) регистрирует обработчик для конкретного метода — GET /metrics не конфликует с POST /metrics.

## Пошаговый план

### Шаг 1: Добавить зависимость prometheus

1. Выполнить `go get github.com/prometheus/client_golang/prometheus github.com/prometheus/client_golang/prometheus/promhttp`
2. Убедиться, что `go.mod` обновлён, `go.sum` синхронизирован.
3. Проверить: `go build ./...` проходит.

### Шаг 2: Создать пакет `internal/metrics/metrics.go`

1. Создать файл `internal/metrics/metrics.go`.
2. Определить `Collector` интерфейс (3 метода).
3. Определить `PrometheusCollector` с тремя `*prometheus.CounterVec` и одним `*prometheus.HistogramVec` — все без labels.
4. Реализовать `NewPrometheusCollector()` через `promauto`.
5. Реализовать три метода интерфейса.

### Шаг 3: Обновить `internal/http/server.go`

1. Добавить import `"time"` и `"go-microservice-ai-optimization/internal/metrics"`.
2. Добавить поле `metrics metrics.Collector` в структуру `Server`.
3. Обновить конструктор `NewServer` — добавить 5-й параметр `collector metrics.Collector`.
4. В `SetupRoutes()` добавить строку:
   ```go
   s.mux.Handle("GET /metrics", promhttp.Handler())
   ```
   Расположить ДО или ПОСЛЕ существующих маршрутов — не важно, `http.ServeMux` Go 1.22+ различает методы.
5. В `HandlePostMetrics()`:
   - Обернуть основную логику в `defer` или явное измерение: зафиксировать `start := time.Now()` после парсинга запроса, и вызвать `s.metrics.ObservePostDuration(time.Since(start))` перед отправкой ответа.
   - После получения `result` из channel: если `result.IsAnomaly` — вызвать `s.metrics.IncAnomaly()`.
   - Вызвать `s.metrics.IncAccepted()` при каждом успешном ответе 200 (до write).

### Шаг 4: Обновить `cmd/server/main.go`

1. Добавить import `"log"` (если ещё не добавлен) и `"go-microservice-ai-optimization/internal/metrics"`.
2. Перед созданием `Server` создать collector:
   ```go
   collector := metrics.NewPrometheusCollector()
   ```
3. Перед стартом HTTP-сервера добавить:
   ```go
   log.Printf("Starting server on %s with Prometheus metrics", server.Addr)
   ```
4. Перед вызовом `NewServer` передать collector:
   ```go
   srv := apphttp.NewServer(":"+port, eng, ws, cacheEnabled, collector)
   ```
5. В goroutine старта добавить лог об аномалиях — но это происходит внутри Engine, не в main. Основная логика:
   - Старт: `log.Printf("Starting HTTP server on %s", server.Addr)` (уже есть).
   - Добавить `log.Printf("Prometheus metrics exposed at /metrics")`.

### Шаг 5: Обновить тестовые вспомогательные функции

Поскольку `metrics.Collector` внедряется в `Server` (а не в WindowStore-моки), нужно обновить все вспомогательные функции, создающие `Server`:

**`internal/http/server_test.go`**

1. Определить тип `testMetricsCollector` — mock, реализующий `metrics.Collector`:
   ```go
   type testMetricsCollector struct {
       accepted int
       anomaly  int
       durObs   bool
   }
   func (m *testMetricsCollector) IncAccepted()          { m.accepted++ }
   func (m *testMetricsCollector) IncAnomaly()           { m.anomaly++ }
   func (m *testMetricsCollector) ObservePostDuration(time.Duration) { m.durObs = true }
   ```
2. Обновить существующие helpers (`newTestServer`, `newTestServerWithRedisErr`, `newTestServerWithPingErr`, `newTestServerWithEmptyRead`, `newTestServerCacheDisabled`) — добавить 5-й аргумент `collector metrics.Collector` (передавать `&testMetricsCollector{}`).
3. Добавить helper `newTestServerWithRealCollector(t *testing.T, collector metrics.Collector) *Server` для тестов, которым нужен реальный collector.

**`internal/http/healthz_test.go` — `newHealthzServer`**

Добавить 5-й параметр `collector metrics.Collector` в вызов `NewServer`, передать `&testMetricsCollector{}` (или определить свой локальный mock).

**`internal/engine/engine_test.go`**

Не менять — Engine не зависит от `metrics.Collector`. Конструктор `engine.NewEngine` принимает только `WindowStore`. Тесты engine запускают Engine напрямую без Server.

**`internal/redisclient/redisclient_test.go`**

Не менять — тесты redisclient тестируют `RedisClient` напрямую, без Server.

### Шаг 6: Написать тесты для `internal/metrics`

**`internal/metrics/metrics_test.go`**:

1. `TestPrometheusCollector_IncAccepted` — создать collector, вызвать IncAccepted, проверить через Gatherer.
2. `TestPrometheusCollector_IncAnomaly` — аналогично для IncAnomaly.
3. `TestPrometheusCollector_ObservePostDuration` — проверить что гистограмма принимает значение.
4. `TestPrometheusCollector_MultipleCalls` — несколько вызовов IncAccepted суммируются.

Использовать `prometheus.NewRegistry()` и `registry.Gather()` для проверки значений метрик в тестах.

### Шаг 7: Написать HTTP-тесты для метрик

**В `internal/http/server_test.go`** (или вынести в `internal/http/metrics_endpoint_test.go`):

1. `TestHandleMetricsEndpoint` — GET /metrics возвращает 200 и содержит prometheus-текст (проверить `Content-Type: text/plain`).
2. `TestMetricsCountersAfterPost` — серия POST, затем GET /metrics, проверить что `go_service_metrics_accepted_total` увеличился.
3. `TestMetricsAnomalyCounter` — серия POST с аномалией, затем GET /metrics, проверить `go_service_anomalies_total`.
4. `TestMetricsHistogram` — POST запрос, затем GET /metrics, проверить что `go_service_post_duration_seconds` имеет значения.
5. `TestMetricsNotAffectedByGETAnalyze` — GET /analyze НЕ увеличивает счётчик аномалий (негативная проверка).

**В `internal/http/healthz_test.go`:**

6. `TestMetricsEndpointOnHealthzServer` — убедиться что GET /metrics работает даже при minimal-сервере.

### Шаг 8: Интеграционные проверки

1. Запустить сервер вручную (с Redis) и выполнить серию POST/GET.
2. Проверить `GET /metrics` в браузере/curl.

## Критерии приёмки

| # | Критерий | Статус |
|---|---|---|
| 1 | `go build ./...` проходит без ошибок | |
| 2 | `go vet ./...` не выдаёт предупреждений | |
| 3 | `gofmt -l .` пуст (все файлы отформатированы) | |
| 4 | `go test -race ./internal/metrics/ -v -cover` — все тесты PASS | |
| 5 | `go test -race ./internal/http/ -v -cover` — все тесты PASS (включая новые) | |
| 6 | `go test -race ./... -v` — все 67+ тестов PASS, race-detector чист | |
| 7 | `GET /metrics` возвращает `Content-Type: text/plain; version=0.0.4; charset=utf-8` | |
| 8 | После N успешных POST счётчик `go_service_metrics_accepted_total` равен N | |
| 9 | Один обработанный выброс увеличивает `go_service_anomalies_total` ровно на 1 | |
| 10 | Гистограмма `go_service_post_duration_seconds` содержит значения после POST | |
| 11 | GET /analyze НЕ увеличивает `go_service_anomalies_total` | |
| 12 | Нет комментариев в исходном коде и тестах (проверка grep) | |

## Тест-кейсы

### Позитивные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T1 | POST валидный, ответ 200 | `IncAccepted()` вызван, `go_service_metrics_accepted_total` +1 |
| T2 | POST с аномалией (350 после 50×100) | `IncAccepted()` +1, `IncAnomaly()` +1 |
| T3 | GET /metrics | Возврат 200 с текстом Prometheus-формата |
| T4 | Серия из 5 POST | `go_service_metrics_accepted_total = 5` |
| T5 | Серия с аномалиями (5 POST, 2 аномалии) | `go_service_anomalies_total = 2` |
| T6 | Гистограмма после POST | `go_service_post_duration_seconds_count >= 1` |

### Негативные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T7 | GET /analyze после POST с аномалией | `go_service_anomalies_total` не изменился |
| T8 | POST с невалидным JSON (400) | `IncAccepted()` НЕ вызван, счётчик не увеличивается |
| T9 | GET /metrics до любого POST | Метрики существуют, но счётчики равны 0 |
| T10 | POST с Redis unavailable (503) | `IncAccepted()` НЕ вызван, счётчик не увеличивается |

## Команды проверки

```bash
# Сборка
go build ./...

# Проверка кода
go vet ./...

# Форматирование
gofmt -l .

# Все тесты с race-detector
go test -race ./...

# Тесты по пакетам (по отдельности для отладки)
go test -race ./internal/metrics/ -v -cover
go test -race ./internal/http/ -v -cover
go test -race ./internal/engine/ -v -cover
go test -race ./internal/redisclient/ -v -cover
go test -race ./internal/analysis/ -v -cover

# Проверка на комментарии (не должна ничего вернуть)
grep -rn '^\s*//' --include='*.go' .
grep -rn '^\s*/\*' --include='*.go' .
```

## Ограничения и риски

1. **Конфликт маршрутов**: `POST /metrics` и `GET /metrics` — разные методы, `http.ServeMux` Go 1.22+ корректно обрабатывает оба. Риск минимален.

2. **promauto глобальный регистр**: `promauto` регистрирует метрики глобально. Это упрощает код, но для тестов нужен `prometheus.NewRegistry()` и замена `promhttp.Handler()` на `promhttp.HandlerFor(registry, promhttp.HandlerOpts{})`. План это учитывает в тестах.

3. **Отсутствие labels**: Без labels счётчики агрегируются на весь процесс. Для текущей задачи (одиночный pod) — достаточно. При нескольких репликах Prometheus добавит labels сам через target.

4. **Race-condition**: `prometheus.CounterVec` потокобезопасен. Измерение duration через `time.Since` — только в одной горутине HTTP-обработчика. Риск race — отсутствует.

5. **Зависимость go.mod**: `prometheus/client_golang` добавляет ~5 транзитивных зависимостей. Убедиться что `go mod tidy` выполняется после `go get`.

6. **Существующие тесты**: Все 67 существующих тестов не должны измениться по поведению — новые поля в конструкторе `NewServer` потребуют обновления вызовов, но логика не меняется.

## Блокеры

Нет блокирующих решений. Все детали определены.

## Итоговый список изменений

| Файл | Тип | Описание |
|---|---|---|
| `go.mod` | Изменить | Добавить prometheus/client_golang |
| `go.sum` | Автоматически | Обновить через `go mod tidy` |
| `internal/metrics/metrics.go` | **Создать** | Пакет Collector + PrometheusCollector |
| `internal/metrics/metrics_test.go` | **Создать** | Юнит-тесты Collector |
| `internal/http/server.go` | Изменить | Поле metrics, обновление конструктора, HandlePostMetrics, SetupRoutes |
| `internal/http/server_test.go` | Изменить | testMetricsCollector mock, новые тесты, обновление helpers |
| `internal/http/healthz_test.go` | Изменить | Обновить helper newHealthzServer — добавить 5-й параметр collector |
| `internal/engine/engine_test.go` | Не менять | Engine не зависит от Collector |
| `internal/redisclient/redisclient_test.go` | Не менять | Тесты redisclient не зависят от Collector |
| `cmd/server/main.go` | Изменить | Создание Collector, передача в NewServer, логирование |
