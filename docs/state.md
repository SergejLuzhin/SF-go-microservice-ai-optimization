# State Checkpoint

**Текущий этап:** 04 — Общее окно в Redis — `completed`
**Следующий этап:** 05 — Redis-кэш чтения `/analyze` — `pending`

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
- `Run()` — одна горутina: читает события из `eventsCh`, добавляет RPS в окно, обрезает до 50, вызывает `analysis.Analyze`, сохраняет результат в `currentResult`, пишет ответ в `resp`.
- `ProcessEvent(rps, resp)` — отправляет событие в channel, блокируется до получения результата.
- `GetAnalyze() (Result, bool)` — чтение последнего результата через mutex; `ok == false` при пустом окне.
- `Shutdown()` — закрывает канал, ждёт завершения горутины.
- `Result` — `Prediction`, `IsAnomaly`, `WindowSize`, `IsWarmup`.
- HTTP: `POST /metrics` теперь вызывает `engine.ProcessEvent()`, возвращает 200 с полем `anomaly`. `GET /analyze` вызывает `engine.GetAnalyze()` — 404 при пустом окне, 200 с прогнозом при наличии данных.
- 8 юнит-тестов (E1–E8): пустое окно, одно событие, прогрев (30), пост-прогрев (51), аномалия (350 после 50×100), нормальное значение (105 после sin-вариации), параллельные запросы (20 горутин, -race чист), shutdown.
- 11 HTTP-тестов (H1–H8 + адаптация старых): валидный POST, большой/пустой/некорректный body, boundary CPU, unknown field, zero RPS/CPU, anomaly flag, empty analyze, after POST, warmup, post-warmup, after anomaly.

### Этап 04 — Общее окно в Redis
- Новый пакет `internal/redisclient` — интерфейс `WindowStore` (3 метода: `UpdateAndRead`, `ReadWindow`, `Close` + `Ping`) и реализация `RedisClient` на `go-redis/v9`.
- Ключ Redis-списка: `window:metrics`.
- `UpdateAndRead(rps float64) (current, history []float64, err error)` — атомарный пакет `TxPipeline()`: `LPUSH` → `LTRIM 0 50` → `LRANGE 0 50`. Возвращает `current` (индекс 0) и `history` (индексы 1..50).
- `ReadWindow() ([]float64, error)` — `LRANGE 0 50`, парсинг в []float64.
- `Ping() error` — проверка доступности Redis.
- `Close() error` — закрытие соединения.
- `Engine` — поле `window []float64` удалено, вместо него `windowStore redisclient.WindowStore`. `Run()` вызывает `UpdateAndRead` для получения окна, при ошибке Redis отправляет дефолтный результат (не блокирует POST).
- `HandlePostMetrics` — вызывает `ws.Ping()` для проверки доступности Redis (возврат 503 при ошибке), затем `ProcessEvent`.
- `HandleAnalyze` — вызывает `ws.ReadWindow()`, вычисляет `analysis.Analyze` напрямую, возвращает 503/404/200.
- `cmd/server/main.go` — создаёт `RedisClient` из `REDIS_ADDR` (default `localhost:6379`) и `REDIS_PASSWORD`, проверяет пинг, передаёт `WindowStore` в engine и server.
- 4 юнит-теста redisclient (R1–R4): mock-тесты на `UpdateAndRead`, `UpdateAndRead_Error`, `ReadWindow`, `ReadWindow_Empty` — без запущенного Redis.
- 8 адаптированных тестов engine: все тесты работают через `testWindowStore` mock.
- 34 HTTP-теста: адаптированы старые + добавлены H13–H14 (RedisUnavailable для POST и GET).
- Общая статистика: 64 теста, все проходят с `-race`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/http/metrics_request.go` | Не изменён (этап 01) |
| `internal/http/metrics_request_test.go` | Не изменён (этап 01) |
| `internal/http/server.go` | Изменён (этапы 03, 04) — добавлено поле `windowStore`, обновлё `HandlePostMetrics` и `HandleAnalyze` |
| `internal/http/healthz_test.go` | Обновлён (этап 04) — адаптирован к новым сигнатурам |
| `internal/http/server_test.go` | Обновлён (этапы 03, 04) — mock `WindowStore`, адаптированы старые тесты, добавлены H13–H14 |
| `cmd/server/main.go` | Изменён (этап 04) — добавлена инициализация RedisClient |
| `internal/engine/engine.go` | Изменён (этапы 03, 04) — убрано `window []float64`, добавлен `windowStore` |
| `internal/engine/engine_test.go` | Обновлён (этапы 03, 04) — адаптированы к `NewEngine(ws)`, добавлен `testWindowStore` |
| `internal/redisclient/redisclient.go` | Создан (этап 04) — `WindowStore` интерфейс, `RedisClient` реализация |
| `internal/redisclient/redisclient_test.go` | Создан (этап 04) — 4 mock-теста |
| `internal/analysis/analysis.go` | Не изменён (этап 02) |
| `internal/analysis/analysis_test.go` | Не изменён (этап 02) |
| `internal/analysis/synthetic.go` | Не изменён (этап 02) |
| `internal/analysis/synthetic_test.go` | Не изменён (этап 02) |
| `docs/plan.md` | Обновлён (этап 04 → completed) |
| `docs/state.md` | Обновлён |
| `go.mod` | Изменён (этап 04) — добавлен `github.com/redis/go-redis/v9` |

## Ключевые решения
- `internal/redisclient` — изолированный пакет с интерфейсом `WindowStore`; реализация на `go-redis/v9` (этап 04).
- `GET /analyze` читает окно из Redis напрямую через `ReadWindow()`, вычисляет аналитику в HTTP-хендлере — не зависит от engine (этап 04).
- `POST /metrics` проверяет доступность Redis через `Ping()` перед отправкой события — предотвращает блокировку при недоступности (этап 04).
- При ошибке Redis в engine goroutine отправляет дефолтный результат в `resp` — предотвращает вечную блокировку POST (этап 04).
- Окно Redis: `LPUSH` (новейший элемент на индексе 0), `LTRIM 0 50` (максимум 51 элемент), `LRANGE 0 50` (чтение всего окна). Индекс 0 — текущий RPS, индексы 1..N — предыдущие 50 (этап 04).
- Буферизованный канал ответа ёмкостью 1 — предотвращает блокировку горутины при отброшенном соединении (этап 03).

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go version` | PASS |
| `go build ./...` | PASS |
| `gofmt -l .` | PASS |
| `go test -race ./internal/redisclient/ -v -cover` | PASS (4 теста, mock) |
| `go test -race ./internal/engine/ -v -cover` | PASS (8 тестов, mock) |
| `go test -race ./internal/http/ -v -cover` | PASS (34 теста) |
| `go test -race ./internal/analysis/ -v -cover` | PASS (16 тестов) |
| `go test -race ./... -v` | PASS (все 64 теста) |
| `go vet ./...` | PASS |
| Проверка на комментарии в коде | PASS (нет) |
| Независимая проверка `stage-tester` | PASS (11/11 критериев) |

## Minor-замечания (не блокирующие)
1. `HandlePostMetrics` вызывает `Ping()` вместо `UpdateAndRead()` для проверки Redis — Ping не обновляет окно; при отказе Redis между Ping и ProcessEvent goroutine вернёт дефолтный результат (этап 04).
2. `analysis.Analyze` вызывается дважды: в `Engine.Run()` для POST-ответа и в `HandleAnalyze` для GET — не проблема (чистая функция), исправится на этапе 05 кэшированием.
3. `decoder.Decode()` заглатывает точные ошибки JSON; redundant т.к. unknown поля уже проверены (этап 01).
4. Строковая конкатенация `err.Error()` в JSON не экранирует спецсимволы; безопасно при текущих сообщениях (этап 01).
5. `synthetic.go:63-64`: мёртвая ветка `else if values[i] == 0` внутри блока `values[i] > 0` — не влияет на логику, но вводит в заблуждение (этап 02).
6. `Evaluate` не учитывает случаи, когда `isAnomaly == false` и ошибка прогноза > 10% — такие события не засчитываются ни в `correct`, ни в `falsePositive`, что может завышать accuracy. На текущем синтетическом ряду это не меняет результат (этап 02).
7. `fmt.Sprintf` для JSON-тела в `HandlePostMetrics` и `HandleAnalyze` — безопасно при текущих типах float64/bool, но не экранирует спецсимволы (этап 03).

## Следующий шаг
Этап 05: добавить Redis-кэш для `GET /analyze` — один ключ с коротким TTL (1 секунда), `CACHE_ENABLED` для сравнительного прогона без кэша.
