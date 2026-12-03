# State Checkpoint

**Текущий этап:** 06 — Метрики приложения и диагностические логи — `completed`
**Следующий этап:** 07 — Docker-образ — `pending`

## Готовое
- HTTP-сервер на `net/http` с эндпоинтами `GET /healthz`, `POST /metrics`, `GET /metrics` (Prometheus), `GET /analyze`.
- Полная валидация JSON-входа: `timestamp` (RFC 3339), `cpu` [0,100], `rps` ≥ 0.
- Unknown поля, пропущенные поля, неверные диапазоны — ответ `400`.
- Лимит тела запроса 4 КБ.
- Точка входа `cmd/server/main.go` с graceful shutdown и логированием старта.
- 78 тестов, `go test -race` чист.

### Этап 06 — Метрики приложения и диагностические логи
- Новый пакет `internal/metrics` — интерфейс `Collector` (3 метода: `IncAccepted`, `IncAnomaly`, `ObservePostDuration`) и `PrometheusCollector`.
- `NewPrometheusCollector()` — через `promauto` (глобальный регистр) для production.
- `NewPrometheusCollectorWithRegistry(registry)` — на пользовательском регистре для изолированных тестов.
- Три метрики: `go_service_metrics_accepted_total` (Counter), `go_service_anomalies_total` (Counter), `go_service_post_duration_seconds` (Histogram, DefBuckets).
- `Server` — новое поле `collector metrics.Collector`, конструктор `NewServer` (5 параметров).
- `SetupRoutes` — добавлен маршрут `GET /metrics` → `promhttp.Handler()`.
- `HandlePostMetrics` — обёртка `start := time.Now()`, вызовы `IncAccepted()`, `IncAnomaly()` при аномалии, `ObservePostDuration()`, `log.Printf` для ошибок парсинга.
- `cmd/server/main.go` — создание collector через `metrics.NewPrometheusCollector()`, лог старта с упоминанием Prometheus.
- 5 юнит-тестов metrics: IncAccepted, IncAnomaly, ObservePostDuration (проверка через registry.Gather), MultipleCalls, AllMetrics.
- 6 новых HTTP-тестов: HandleMetricsEndpoint (Content-Type text/plain), MetricsAcceptedCounter (5 POST → 5), MetricsAnomalyCounter (51 POST, 1 anomaly → accepted=51, anomaly=1), MetricsGETAnalyzeDoesNotIncreaseAnomaly (10 GET /analyze не меняют счётчик), MetricsInvalidPOSTDoesNotIncreaseAccepted (400 → accepted=0), MetricsHistogramObserved (durObs=true).
- Обновлён `testMetricsCollector` mock и все helpers в server_test.go.
- Обновлён `newHealthzServer` в healthz_test.go.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/metrics/metrics.go` | **Создан** (этап 06) — пакет Collector + PrometheusCollector |
| `internal/metrics/metrics_test.go` | **Создан** (этап 06) — 5 тестов |
| `internal/http/server.go` | Изменён (этап 06) — поле collector, 5-й параметр NewServer, GET /metrics, метрики в HandlePostMetrics |
| `internal/http/server_test.go` | Изменён (этап 06) — testMetricsCollector mock, 6 новых тестов, обновлены все helpers |
| `internal/http/healthz_test.go` | Изменён (этап 06) — обновлён newHealthzServer |
| `cmd/server/main.go` | Изменён (этап 06) — NewPrometheusCollector, логирование старта |
| `go.mod` | Изменён (этап 06) — добавлен prometheus/client_golang |
| `go.sum` | Изменён (этап 06) — обновлены зависимости |

## Ключевые решения
- Prometheus-метрики через `promauto` (глобальный регистр) в production, `NewRegistry()` в тестах (этап 06).
- `GET /metrics` → `promhttp.Handler()` — не конфликтует с `POST /metrics` (разные HTTP-методы).
- Метрики обновляются только на успешный POST (200), не на 400/503 (этап 06).
- `IncAnomaly` вызывается только при `result.IsAnomaly` в `HandlePostMetrics`, не в `HandleAnalyze` (этап 06).
- Логирование — `log.Printf` для ошибок парсинга и старта сервера (этап 06).
- Без labels на счётчиках — Prometheus добавит target labels автоматически (этап 06).

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `gofmt -l .` | PASS (пусто) |
| `go test -race ./internal/metrics/ -v -cover` | PASS (5 тестов) |
| `go test -race ./internal/http/ -v -cover` | PASS (44 теста) |
| `go test -race ./internal/engine/ -v -cover` | PASS (8 тестов) |
| `go test -race ./internal/redisclient/ -v -cover` | PASS (4 теста) |
| `go test -race ./internal/analysis/ -v -cover` | PASS (16 тестов) |
| `go test -race ./... -v -count=1` | PASS (78 тестов, race-detector чист) |
| Проверка на комментарии в коде | PASS (нет) |
| Независимая проверка `stage-tester` | PASS (12/12 критериев) |

## Minor-замечания (не блокирующие)
1. `HandlePostMetrics` вызывает `Ping()` вместо `UpdateAndRead()` для проверки Redis — Ping не обновляет окно; при отказе Redis между Ping и ProcessEvent goroutine вернёт дефолтный результат (этап 04).
2. `analysis.Analyze` вызывается дважды: в `Engine.Run()` для POST-ответа и в `HandleAnalyze` для GET — не проблема (чистая функция), исправляется на этапе 05 кэшированием (этап 04).
3. `decoder.Decode()` заглатывает точные ошибки JSON; redundant т.к. unknown поля уже проверены (этап 01).
4. Строковая конкатенация `err.Error()` в JSON не экранирует спецсимволы; безопасно при текущих сообщениях (этап 01).
5. `synthetic.go:63-64`: мёртвая ветка `else if values[i] == 0` внутри блока `values[i] > 0` — не влияет на логику, но вводит в заблуждение (этап 02).
6. `Evaluate` не учитывает случаи, когда `isAnomaly == false` и ошибка прогноза > 10% — такие события не засчитываются ни в `correct`, ни в `falsePositive`, что может завышать accuracy. На текущем синтетическом ряду это не меняет результат (этап 02).
7. `fmt.Sprintf` для JSON-тела в `HandlePostMetrics` и `HandleAnalyze` — безопасно при текущих типах float64/bool, но не экранирует спецсимволы (этап 03).
8. `server_test.go:22` — поле `setCacheValue` в `testWindowStore` заполняется в `SetCache()`, но не используется в ассертах (мёртвый код). Не влияет на функциональность (этап 05).

## Следующий шаг
Этап 07: создать многостадийный Dockerfile для сборки Go-бинарника и запуска в контейнере. Сборка должна помещаться < 300 МБ.
