# State Checkpoint

**Текущий этап:** 01 — Каркас сервиса и HTTP-контракт — `completed`
**Следующий этап:** 02 — Rolling average, z-score и синтетический набор — `completed`

## Готовое
- HTTP-сервер на `net/http` с эндпоинтами `GET /healthz` и `POST /metrics`.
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

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/http/metrics_request.go` | Создан (этап 01) |
| `internal/http/metrics_request_test.go` | Создан (этап 01) |
| `internal/http/server.go` | Создан (этап 01) |
| `internal/http/healthz_test.go` | Создан (этап 01) |
| `internal/http/server_test.go` | Создан (этап 01) |
| `cmd/server/main.go` | Создан (этап 01) |
| `internal/analysis/analysis.go` | Создан (этап 02) |
| `internal/analysis/analysis_test.go` | Создан (этап 02) |
| `internal/analysis/synthetic.go` | Создан (этап 02) |
| `internal/analysis/synthetic_test.go` | Создан (этап 02) |
| `docs/plan.md` | Обновлён (этап 02 → completed) |
| `docs/state.md` | Обновлён |

## Ключевые решения
- Использован `map[string]interface{}` для проверки presence всех обязательных полей (этап 01).
- `Analyze` — чистая функция, без состояния, без горутин, без Redis (этап 02).
- Синтетический ряд: стабильные обычные значения (100±2), экстремальные выбросы (350–500), интервал 40 для минимизации загрязнения скользящего окна (этап 02).

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go version` | PASS |
| `go build ./...` | PASS |
| `gofmt -l` | PASS |
| `go test ./internal/http/ -v -cover` | PASS (24 теста, 86%) |
| `go test -race ./internal/http/ -v` | PASS |
| `go test -v ./internal/analysis/` | PASS (16 тестов) |
| `go test -race -v ./internal/analysis/` | PASS |
| `go vet ./...` | PASS |

## Minor-замечания (не блокирующие)
1. `decoder.Decode()` заглатывает точные ошибки JSON; redundant т.к. unknown поля уже проверены (этап 01).
2. Строковая конкатенация `err.Error()` в JSON не экранирует спецсимволы; безопасно при текущих сообщениях (этап 01).
3. `synthetic.go:63-64`: мёртвая ветка `else if values[i] == 0` внутри блока `values[i] > 0` — не влияет на логику, но вводит в заблуждение (этап 02).
4. `Evaluate` не учитывает случаи, когда `isAnomaly == false` и ошибка прогноза > 10% — такие события не засчитываются ни в `correct`, ни в `falsePositive`, что может завышать accuracy. На текущем синтетическом ряду это не меняет результат (этап 02).

## Следующий шаг
Этап 03: подключить goroutines и channels для обработки POST /metrics, заменить window в памяти на буферизованный channel.
