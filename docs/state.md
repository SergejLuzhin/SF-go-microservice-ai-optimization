# State Checkpoint

**Текущий этап:** 21 — Сделать развёртывание воспроизводимым — `pending`
**Следующий этап:** 21 — Сделать развёртывание воспроизводимым

## Готовое
- Этапы 01–19 задачи: все completed.
- **Этап 20 completed:** проверен реальный Redis — добавлены интеграционные тесты.
  - Создан `internal/redisclient/integration_test.go` (build-тег `redis`) — 9 тестов: WindowUpdate, WindowLimit, WindowMultiClient, WriteError, CacheMiss, CacheHit, CacheTTLExpiry, CacheDisabled, Ping.
  - Создан `internal/http/integration_test.go` (build-тег `redis`) — 2 HTTP-теста: AnalyzeWithCache, AnalyzeCacheDisabled.
  - Обновлён `README.md` — добавлена секция "Интеграционные тесты Redis".
  - Все тесты прошли на реальном Redis (Docker redis:7-alpine), включая race-детектор.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `internal/redisclient/integration_test.go` | **Создан** — интеграционные тесты Redis-клиента (~170 строк) |
| `internal/http/integration_test.go` | **Создан** — HTTP-интеграционные тесты с реальным Redis (~130 строк) |
| `README.md` | **Изменён** — добавлена секция "Интеграционные тесты Redis" |
| `refactor-plan.md` | **Изменён** — этап 20 → `completed` |
| `stages/stage-20.md` | **Изменён** — статус → `completed` |

## Результаты проверок (этап 20)
| Проверка | Статус |
|---|---|
| `gofmt -l` — без изменений | PASS |
| `go build ./...` без ошибок | PASS |
| `go test ./...` без ошибок (без Redis) | PASS (5 пакетов) |
| `go test -race ./...` без race | PASS |
| `go test -tags redis ./internal/redisclient/` | PASS (9 интеграционных + 4 mock) |
| `go test -tags redis ./internal/http/` | PASS (2 интеграционных + 24 unit) |
| `go test -tags redis -race ./...` | PASS |
| AC-1: файлы с тегом `redis` существуют | PASS |
| AC-2: `go test ./...` без Redis | PASS |
| AC-3: тесты на реальном Redis | PASS |
| AC-4: WindowUpdate — атомарность LPUSH+LTRIM+LRANGE | PASS |
| AC-5: WindowLimit — 51 элемент после 55 записей | PASS |
| AC-6: WindowMultiClient — 10 concurrent клиентов | PASS |
| AC-7: WriteError — ошибка при недоступном Redis | PASS |
| AC-8: CacheMiss — пустая строка при отсутствии ключа | PASS |
| AC-9: CacheHit — SetCache + GetCache | PASS |
| AC-10: CacheTTLExpiry — истечение по TTL | PASS |
| AC-11: HTTP_AnalyzeWithCache — полный цикл с кэшем | PASS |
| AC-12: HTTP_AnalyzeCacheDisabled — полный цикл без кэша | PASS |
| AC-13: документация в README | PASS |
| AC-14: gofmt — без изменений | PASS |
| AC-15: go build — без ошибок | PASS |
| AC-16: race-детектор | PASS |
| `git diff --check` — без проблем | PASS |

## Следующий шаг
Этап 21 — Сделать развёртывание воспроизводимым: сверить манифесты с Helm-настройками, дополнить README последовательностью установки, проверить на чистом локальном стенде.
