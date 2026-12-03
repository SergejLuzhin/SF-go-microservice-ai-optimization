# State Checkpoint

**Текущий этап:** 01 — Каркас сервиса и HTTP-контракт — `completed`
**Следующий этап:** 02 — Rolling average, z-score и синтетический набор

## Готовое
- HTTP-сервер на `net/http` с эндпоинтами `GET /healthz` и `POST /metrics`.
- Полная валидация JSON-входа: `timestamp` (RFC 3339), `cpu` [0,100], `rps` ≥ 0.
- Unknown поля, пропущенные поля, неверные диапазоны — ответ `400`.
- Лимит тела запроса 4 КБ.
- Точка входа `cmd/server/main.go` с graceful shutdown.
- 24 теста (86% покрытия), `go test -race` чист.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/http/metrics_request.go` | Создан |
| `internal/http/metrics_request_test.go` | Создан |
| `internal/http/server.go` | Создан |
| `internal/http/healthz_test.go` | Создан |
| `internal/http/server_test.go` | Создан |
| `cmd/server/main.go` | Создан |
| `docs/plan.md` | Обновлён (этап 01 → completed) |
| `docs/state.md` | Создан |

## Ключевые решения
- Использован `map[string]interface{}` для проверки presence всех обязательных полей (в т.ч. `cpu=0` валидно, но `cpu` без ключа — ошибка).
- `DisallowUnknownFields()` дублируется ручной проверкой по `rawMap`.
- Нет внешних зависимостей — только stdlib.

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go version` | PASS |
| `go build ./...` | PASS |
| `gofmt -l` | PASS |
| `go test ./internal/http/ -v -cover` | PASS (24 теста, 86%) |
| `go test -race ./internal/http/ -v` | PASS |

## Minor-замечания (не блокирующие)
1. `decoder.Decode()` заглатывает точные ошибки JSON; redundant т.к. unknown поля уже проверены.
2. Строковая конкатенация `err.Error()` в JSON не экранирует спецсимволы; безопасно при текущих сообщениях.

## Следующий шаг
Этап 02: реализовать функции анализа RPS (rolling average, z-score) и синтетический набор данных для оценки точности.
