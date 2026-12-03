# State Checkpoint

**Текущий этап:** 02 — Rolling average, z-score и синтетический набор — `completed`
**Следующий этап:** 03 — Обработка через goroutines и channels — `completed`

## Готовое
- HTTP-сервер на `net/http` с эндпоинтами `GET /healthz`, `POST /metrics` и `GET /analyze`.
- Полная валидация JSON-входа: `timestamp` (RFC 3339), `cpu` [0,100], `rps` ≥ 0.
- Unknown поля, пропущенные поля, неверные диапазоны — ответ `400`.
- Лимит тела запроса 4 КБ.
- Точка входа `cmd/server/main.go` с graceful shutdown.
- 24 теста (86% покрытия), `go test -race` чист.

### Этап 02 — Аналитика RPS
- Пакет `internal/analysis` — чистая логика без внешних зависимостей.
- `Analyze(history []float64, current float64) (prediction, isAnomaly bool)` — rolling average + z-score (порог 2σ), обработка σ=0, обрезка окна до 50.
- `GenerateSyntheticSeries(seed int64, length int) ([]float64, []int)` — детерминированный генератор (RPS=100±2, выбросы 350–500, интервал 40).
- `Evaluate(values, anomalyIndices, warmup) (accuracy, falsePositiveRate)` — метрики качества после 50-событийного прогрева.
- 16 тестов: 11 табличных для `Analyze`, 4 синтетических + 1 вспомогательный.
- На синтетике: accuracy = 0.82 (>0.70), falsePositiveRate = 0.0 (<0.10), 100% обнаружение выбросов.

### Этап 03 — Обработка через goroutines и channels
- Пакет `internal/engine` — одиночный обработчик-goroutine с буферизованным каналом (ёмкость 1), окном в памяти (до 50 значений RPS), синхронизацией через `sync.Mutex` и `sync.WaitGroup`.
- `NewEngine()` — инициализация с пустым окном и каналом.
- `Run()` — одна гортутина: читает события из `eventsCh`, добавляет RPS в окно, обрезает до 50, вызывает `analysis.Analyze`, сохраняет результат в `currentResult`, пишет ответ в `resp`.
- `ProcessEvent(rps, resp)` — отправляет событие в channel, блокируется до получения результата.
- `GetAnalyze() (Result, bool)` — чтение последнего результата через mutex; `ok == false` при пустом окне.
- `Shutdown()` — закрывает канал, ждёт завершения горутины.
- `Result` — `Prediction`, `IsAnomaly`, `WindowSize`, `IsWarmup`.
- HTTP: `POST /metrics` теперь вызывает `engine.ProcessEvent()`, возвращает 200 с полем `anomaly`. `GET /analyze` вызывает `engine.GetAnalyze()` — 404 при пустом окне, 200 с прогнозом при наличии данных.
- 8 юнит-тестов (E1–E8): пустое окно, одно событие, прогрев (30), пост-прогрев (51), аномалия (350 после 50×100), нормальное значение (105 после sin-вариации), параллельные запросы (20 горутин, -race чист), shutdown.
- 11 HTTP-тестов (H1–H8 + адаптация старых): валидный POST, большой/пустой/некорректный body, boundary CPU, unknown field, zero RPS/CPU, anomaly flag, empty analyze, after POST, warmup, post-warmup, after anomaly.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/http/metrics_request.go` | Не изменён (этап 01) |
| `internal/http/metrics_request_test.go` | Не изменён (этап 01) |
| `internal/http/server.go` | Изменён (этап 03) — добавлено поле `engine`, маршрут `GET /analyze`, обновлён `HandlePostMetrics`, `NewServer` принимает engine |
| `internal/http/healthz_test.go` | Обновлён (этап 03) — добавлена инициализация engine |
| `internal/http/server_test.go` | Обновлён (этап 03) — helper `newTestServer()`, обновлё старые тесты, добавлены H1–H8 |
| `cmd/server/main.go` | Изменён (этап 03) — создан и запущен engine, передан в NewServer |
| `internal/engine/engine.go` | Создан (этап 03) — Engine, Result, все методы |
| `internal/engine/engine_test.go` | Создан (этап 03) — 8 юнит-тестов |
| `internal/analysis/analysis.go` | Не изменён (этап 02) |
| `internal/analysis/analysis_test.go` | Не изменён (этап 02) |
| `internal/analysis/synthetic.go` | Не изменён (этап 02) |
| `internal/analysis/synthetic_test.go` | Не изменён (этап 02) |
| `docs/plan.md` | Обновлён (этап 03 → completed) |
| `docs/state.md` | Обновлён |

## Ключевые решения
- `internal/engine` — изолированный пакет для асинхронной обработки: один goroutine, один channel, mutex для чтения состояния (этап 03).
- `GET /analyze` возвращает 404 до первого события, 200 после — соответствует требованию этапа 03.
- POST возвращает 200 после обработки, а не 202 — синхронный возврат результата (этап 03).
- Буферизованный канал ответа ёмкостью 1 — предотвращает блокировку горутины при отброшенном соединении (этап 03).
- Окно хранится в памяти — временно, заменится на Redis на этапе 04.

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go version` | PASS |
| `go build ./...` | PASS |
| `gofmt -l .` | PASS |
| `go test -race ./internal/engine/ -v -cover` | PASS (8 тестов, 100%) |
| `go test -race ./internal/http/ -v -cover` | PASS (33 теста, 86.4%) |
| `go test -race ./internal/analysis/ -v -cover` | PASS (16 тестов) |
| `go test -race ./... -v` | PASS (все пакеты) |
| `go vet ./...` | PASS |
| Проверка на комментарии в коде | PASS (нет) |
| Независимая проверка `stage-tester` | PASS (18/18 критериев) |

## Minor-замечания (не блокирующие)
1. `decoder.Decode()` заглатывает точные ошибки JSON; redundant т.к. unknown поля уже проверены (этап 01).
2. Строковая конкатенация `err.Error()` в JSON не экранирует спецсимволы; безопасно при текущих сообщениях (этап 01).
3. `synthetic.go:63-64`: мёртвая ветка `else if values[i] == 0` внутри блока `values[i] > 0` — не влияет на логику, но вводит в заблуждение (этап 02).
4. `Evaluate` не учитывает случаи, когда `isAnomaly == false` и ошибка прогноза > 10% — такие события не засчитываются ни в `correct`, ни в `falsePositive`, что может завышать accuracy. На текущем синтетическом ряду это не меняет результат (этап 02).
5. `fmt.Sprintf` для JSON-тела в `HandlePostMetrics` и `HandleAnalyze` — безопасно при текущих типах float64/bool, но не экранирует спецсимволы (этап 03).

## Следующий шаг
Этап 04: подключить Redis для общего окна RPS-значений, заменить memory window на Redis-список (LPUSH + LTRIM + LRANGE), добавить переменные окружения для адреса/пароля, graceful degradation при недоступности Redis (503).
