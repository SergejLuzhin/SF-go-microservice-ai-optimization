# Этап 20. Проверить реальный Redis — интеграционные тесты

**Статус:** completed
**Предыдущий этап:** 19 — completed (исправлена маршрутизация Ingress)
**Связанный план:** [refactor-plan.md, этап 20](../refactor-plan.md)

---

## 1. Цель и границы этапа

Добавить отдельно запускаемые интеграционные тесты, которые проверяют реальное взаимодействие Go-сервиса с Redis (через `redisclient.RedisClient` и HTTP-обработчики). Интеграционные тесты не должны требовать Redis для обычного `go test ./...` — они запускаются только с build-тегом `redis`.

Границы:
- **Включено:** новые тесты в пакете `internal/redisclient`, проверка Redis через HTTP (`internal/http`) в режиме с кэшем и без, документация команды запуска.
- **Не включено:** изменение unit-тестов, добавление новых зависимостей, изменение production-кода, изменение `go.mod` (зависимости уже есть: `github.com/redis/go-redis/v9`).

---

## 2. Связанные файлы и зависимости

### Существующие файлы, которые НЕ меняются (только чтение для понимания интерфейсов)

| Файл | Роль |
|---|---|
| `internal/redisclient/redisclient.go` | `WindowStore` интерфейс + `RedisClient` — `NewRedisClient`, `UpdateAndRead`, `ReadWindow`, `GetCache`, `SetCache`, `Ping`, `Close` |
| `internal/redisclient/redisclient_test.go` | Mock-тесты (не требуют Redis) — НЕ ТРОГАТЬ |
| `internal/engine/engine.go` | `Engine` — потребляет `redisclient.WindowStore`, не требует изменений |
| `internal/engine/engine_test.go` | Unit-тесты с `testWindowStore` — НЕ ТРОГАТЬ |
| `internal/http/server.go` | `HandlePostMetrics`, `HandleAnalyze` — используют `WindowStore` |
| `internal/http/server_test.go` | Unit-тесты с `testWindowStore` — НЕ ТРОГАТЬ |
| `cmd/server/main.go` | Инициализация `RedisClient` из env `REDIS_ADDR`, `REDIS_PASSWORD`, `CACHE_ENABLED` |
| `go.mod` | Уже содержит `github.com/redis/go-redis/v9` — не менять |

### Создаваемый файл

| Файл | Содержание |
|---|---|
| `internal/redisclient/integration_test.go` | Интеграционные тесты с build-тегом `redis` |

### Новая зависимость

Не требуется — пакет `github.com/redis/go-redis/v9` уже есть в `go.mod`.

---

## 3. Порядок действий

### Действие 1. Создать `internal/redisclient/integration_test.go`

Содержимое файла:

```
//go:build redis

package redisclient

import (
    "context"
    "fmt"
    "os"
    "strings"
    "sync"
    "testing"
    "time"
)
```

Файл содержит build-тег `redis`, пакет `redisclient`, тестовые функции и вспомогательные функции.

### Действие 2. Реализовать вспомогательную функцию `getTestRedisClient`

Функция возвращает `*RedisClient`, подключённый к `localhost:6379` (переменная окружения `REDIS_ADDR` по умолчанию), и вызывает `Ping()`. Если Redis недоступен — вызывает `t.Skip()` с пояснением. Использует уникальный ключ-префикс, содержащий имя теста и PID, чтобы избежать коллизий между параллельными запусками.

Параметры:
- `t *testing.T` — для `Skip` и `Fatalf`
- `testName string` — имя теста для уникальности ключей

Возвращает `*RedisClient` и функцию cleanup для `t.Cleanup`.

### Действие 3. Реализовать тесты

#### 3.1. `TestIntegration_WindowUpdate`

Цель: проверить, что `UpdateAndRead` выполняет атомарное LPUSH + LTRIM + LRANGE в транзакции.

Шаги:
1. Создать RedisClient.
2. Вызвать `UpdateAndRead(100.0)` — вернуть `current=100.0`, `history=[]`.
3. Вызвать `UpdateAndRead(200.0)` — вернуть `current=200.0`, `history=[100.0]`.
4. Проверить, что `len(history) == 1` и `history[0] == 100.0`.
5. Очистить ключ.

#### 3.2. `TestIntegration_WindowLimit`

Цель: проверить, что окно ограничено 51 значением (LTRIM 0 50).

Шаги:
1. Создать RedisClient.
2. Выполнить цикл из 55 вызовов `UpdateAndRead(float64(i+1))`.
3. После цикла вызвать `ReadWindow()`.
4. Проверить, что `len(result) == 51`.
5. Проверить, что первые два значения соответствуют последним двум записям (54 и 55).
6. Очистить ключ.

#### 3.3. `TestIntegration_WindowMultiClient`

Цель: проверить корректную работу при одновременной записи от нескольких клиентов.

Шаги:
1. Создать RedisClient.
2. Запустить 10 горутины, каждая из которых вызывает `UpdateAndRead` 5 раз с уникальным RPS (например, `base + goroutineID * 10 + iteration`).
3. После завершения всех гор вызвать `ReadWindow()`.
4. Проверить, что `len(result) == 51` (окно обрезано).
5. Проверить, что все элементы — числа (не nil, не error).
6. Очистить ключ.

#### 3.4. `TestIntegration_WriteError`

Цель: проверить обработку ошибки при недоступном Redis.

Шаги:
1. Создать RedisClient с заведомо неверным адресом (`localhost:19999`).
2. Проверить, что `NewRedisClient` возвращает ошибку.
3. (Альтернатива) Если `NewRedisClient` не позволяет указать неверный адрес, создать клиент через `redis.NewClient`, а затем вызвать `TxPipeline` с `LPUSH`/`LTrim`/`LRange` и проверить ошибку.
4. Если оба подхода невозможны — проверить, что `Ping()` на недоступном адресе возвращает ошибку.
5. Записать результат.

#### 3.5. `TestIntegration_CacheMiss`

Цель: проверить, что при отсутствии кэшированного значения `GetCache` возвращает пустую строку.

Шаги:
1. Создать RedisClient.
2. Вызвать `GetCache("test:noexist")` — должен вернуть пустую строку и `nil` ошибку.
3. Проверить результат.
4. Очистить ключ (если существует).

#### 3.6. `TestIntegration_CacheHit`

Цель: проверить, что после `SetCache` значение возвращается через `GetCache`.

Шаги:
1. Создать RedisClient.
2. Вызвать `SetCache("test:hit", "cached-value", 10*time.Second)`.
3. Вызвать `GetCache("test:hit")`.
4. Проверить, что возвращено `"cached-value"`.
5. Очистить ключ.

#### 3.7. `TestIntegration_CacheTTLExpiry`

Цель: проверить, что кэш истекает по TTL.

Шаги:
1. Создать RedisClient.
2. Вызвать `SetCache("test:ttl", "expire-me", 1*time.Second)`.
3. Вызвать `GetCache("test:ttl")` — должно вернуть `"expire-me"`.
4. Подождать 2 секунды.
5. Вызвать `GetCache("test:ttl")` — должно вернуть пустую строку.
6. Очистить ключ (если ещё существует).

#### 3.8. `TestIntegration_CacheDisabled`

Цель: проверить, что при `CACHE_ENABLED=false` кэш не используется.

Подход: создать `RedisClient`, напрямую вызвать `SetCache` и `GetCache` без HTTP-слоя. Кэш на уровне `RedisClient` работает всегда — это проверка базового API. Реальная проверка режима без кэша выполняется через HTTP-обработчик: нужно запустить HTTP-сервер с `cacheEnabled=false`, выполнить POST, затем два GET `analyze` — убедиться, что второй GET не использует кэш (но значения совпадают, т.к. окно одно и то же).

Упрощённый вариант: проверить API `GetCache`/`SetCache` напрямую. HTTP-тесты для кэша с выключенным режимом можно выполнить в отдельном файле `internal/http/integration_test.go` (тот же build-тег).

Решение: реализовать оба подхода:
- В `internal/redisclient/integration_test.go`: проверка API `SetCache`/`GetCache` напрямую.
- В `internal/http/integration_test.go`: HTTP-тест с `cacheEnabled=false` — два последовательных GET `analyze` после POST.

#### 3.9. `TestIntegration_HTTP_AnalyzeWithCache`

Цель: проверить полный цикл HTTP — POST метрики, GET analyze с кэшем.

Шаги:
1. Создать RedisClient, запустить Engine, создать HTTP Server с `cacheEnabled=true`.
2. Выполнить 5 POST `/metrics`.
3. Выполнить GET `/analyze` — получить JSON с полями `prediction`, `isAnomaly`, `windowSize`, `isWarmup`.
4. Выполнить второй GET `/analyze` — тело должно совпадать (кэш).
5. Вызвать `UpdateAndRead` напрямую (не через POST) — изменить окно.
6. Выполнить третий GET `/analyze` — тело должно измениться (старый кэш истёк или пересчитан).

#### 3.10. `TestIntegration_HTTP_AnalyzeCacheDisabled`

Цель: проверить `GET /analyze` при `cacheEnabled=false`.

Шаги:
1. Создать RedisClient, запустить Engine, создать HTTP Server с `cacheEnabled=false`.
2. Выполнить 5 POST `/metrics`.
3. Выполнить GET `/analyze` — получить JSON.
4. Выполнить второй GET `/analyze` — тело должно совпадать (окно не изменилось).
5. Выполнить UPDATE напрямую через `RedisClient` — изменить окно.
6. Выполнить третий GET `/analyze` — тело должно измениться (без кэша всегда свежий результат).

### Действие 4. Документировать запуск

Добавить в конец `integration_test.go` (или в `README.md`) блок:

```
## Интеграционные тесты Redis

Для запуска тестов на реальном Redis:

1. Запустить Redis:
   docker run --rm -p 6379:6379 redis:7-alpine

2. Запустить тесты:
   go test -tags redis ./internal/redisclient/...

3. Опционально — указать адрес:
   REDIS_ADDR=localhost:6379 go test -tags redis ./internal/redisclient/...

Требования:
- Redis доступен на localhost:6379 (без пароля)
- Go 1.22+
- Docker (для запуска Redis)
```

---

## 4. Критерии приёмки

| № | Критерий | Статус |
|---|---|---|
| AC-1 | Файл `internal/redisclient/integration_test.go` существует с build-тегом `redis` | |
| AC-2 | `go test ./...` проходит без ошибок (без флага `-tags redis`) | |
| AC-3 | `go test -tags redis ./internal/redisclient/...` проходит на реальном Redis | |
| AC-4 | Тест `TestIntegration_WindowUpdate` подтверждает атомарность LPUSH+LTRIM+LRANGE | |
| AC-5 | Тест `TestIntegration_WindowLimit` подтверждает длину 51 после 55 записей | |
| AC-6 | Тест `TestIntegration_WindowMultiClient` подтверждает корректность при 10 concurrent клиентах | |
| AC-7 | Тест `TestIntegration_WriteError` подтверждает ошибку при недоступном Redis | |
| AC-8 | Тест `TestIntegration_CacheMiss` подтверждает пустую строку при отсутствии ключа | |
| AC-9 | Тест `TestIntegration_CacheHit` подтверждает возвращение сохранённого значения | |
| AC-10 | Тест `TestIntegration_CacheTTLExpiry` подтверждает истечение TTL | |
| AC-11 | Тест `TestIntegration_HTTP_AnalyzeWithCache` подтверждает цикл POST+GET с кэшем | |
| AC-12 | Тест `TestIntegration_HTTP_AnalyzeCacheDisabled` подтверждает работу без кэша | |
| AC-13 | Документация команды запуска присутствует в коде или README | |
| AC-14 | `gofmt -l` не показывает изменений | |
| AC-15 | `go build ./...` проходит без ошибок | |
| AC-16 | `go test -race ./...` проходит без race-детектора | |

---

## 5. Тест-кейсы (список функций)

| # | Имя тестовой функции | Тип | Описание |
|---|---|---|---|
| 1 | `TestIntegration_WindowUpdate` | Позитивный | Атомарное обновление окна через LPUSH+LTRIM+LRANGE |
| 2 | `TestIntegration_WindowLimit` | Позитивный | Ограничение окна 51 значением (LTRIM 0 50) |
| 3 | `TestIntegration_WindowMultiClient` | Позитивный | 10 concurrent клиентов, запись и чтение |
| 4 | `TestIntegration_WriteError` | Негативный | Ошибка при недоступном Redis |
| 5 | `TestIntegration_CacheMiss` | Позитивный | GetCache возвращает пустую строку для несуществующего ключа |
| 6 | `TestIntegration_CacheHit` | Позитивный | SetCache + GetCache возвращают сохранённое значение |
| 7 | `TestIntegration_CacheTTLExpiry` | Позитивный | GetCache возвращает пустую строку после истечения TTL (1 сек) |
| 8 | `TestIntegration_CacheDisabled` | Позитивный | API SetCache/GetCache напрямую + HTTP-тест без кэша |
| 9 | `TestIntegration_HTTP_AnalyzeWithCache` | Позитивный | Полный цикл POST → GET с кэшем (промах → попадание → обновление) |
| 10 | `TestIntegration_HTTP_AnalyzeCacheDisabled` | Позитивный | Полный цикл POST → GET без кэша |

---

## 6. Команды проверки

### Базовые проверки (до интеграции)

```bash
# Форматирование
gofmt -l .

# Сборка
go build ./...

# Unit-тесты (без Redis)
go test ./...

# Race-детектор
go test -race ./...
```

### Интеграционные проверки

```bash
# Запуск Redis в Docker
docker run --rm -d --name redis-test -p 6379:6379 redis:7-alpine

# Запуск интеграционных тестов
go test -tags redis ./internal/redisclient/...

# Интеграционные тесты с race-детектором
go test -tags redis -race ./internal/redisclient/...

# После завершения — остановка Redis
docker stop redis-test
```

### Команда для README

```bash
# Запустить Redis
docker run --rm -p 6379:6379 redis:7-alpine

# Запустить интеграционные тесты
REDIS_ADDR=localhost:6379 go test -tags redis ./internal/redisclient/...
```

---

## 7. Ожидаемые изменения файлов

| Файл | Действие | Описание |
|---|---|---|
| `internal/redisclient/integration_test.go` | **Создать** | Интеграционные тесты с build-тегом `redis`, ~300 строк |
| `README.md` | Обновить | Добавить секцию о запуске интеграционных тестов |

---

## 8. Ограничения и риски

### Ограничения
- Интеграционные тесты требуют запущенного Redis; при отсутствии Docker или Redis тесты пропускаются через `t.Skip()`.
- Параллельный запуск тестов с build-тегом `redis` может конфликтовать по ключам — каждый тест должен использовать уникальный префикс ключа (имя теста + PID + timestamp).
- TTL-тест зависит от точности системных часов — использовать задержку с запасом (2x TTL).

### Риски
- На macOS Redis через `localhost:6379` может не работать в некоторых Docker-конфигурациях (нужен `docker-desktop` или `colima`).
- `docker run --rm` может занять время — интеграционный тест не должен ждать запуска Redis (проверка `Ping()` с таймаутом 2 сек, затем `t.Skip()`).

### Блокеры
- Нет блокирующих факторов. Зависимости уже установлены (`github.com/redis/go-redis/v9`).
- Предыдущий этап 19 завершён успешно.

---

## 9. Структура нового файла `integration_test.go`

```
//go:build redis

package redisclient

import (
    "context"
    "fmt"
    "os"
    "os/exec"
    "strings"
    "sync"
    "testing"
    "time"

    "github.com/redis/go-redis/v9"
)

// helper: getTestRedisClient — создаёт клиент, проверяет Ping, возвращает cleanup
// test: TestIntegration_WindowUpdate
// test: TestIntegration_WindowLimit
// test: TestIntegration_WindowMultiClient
// test: TestIntegration_WriteError
// test: TestIntegration_CacheMiss
// test: TestIntegration_CacheHit
// test: TestIntegration_CacheTTLExpiry
// test: TestIntegration_CacheDisabled
// test: TestIntegration_HTTP_AnalyzeWithCache
// test: TestIntegration_HTTP_AnalyzeCacheDisabled
```

### Вспомогательная функция `getTestRedisClient`

```
func getTestRedisClient(t *testing.T, testName string) (*RedisClient, func())
```

- Считывает `REDIS_ADDR` (по умолчанию `localhost:6379`).
- Созёт `RedisClient` через `NewRedisClient`.
- Если `Ping()` не прошёл — `t.Skipf("Redis unavailable: %v", err)`.
- Уникальный префикс: `fmt.Sprintf("s20_%s_%d_", testName, os.Getpid())`.
- Возвращает cleanup-функцию, которая удаляет все ключи с префиксом.

### Вспомогательная функция `cleanupPrefix`

```
func cleanupPrefix(ctx context.Context, rc *RedisClient, prefix string) error
```

- Выполняет `SCAN` с паттерном `{prefix}*` и удаляет найденные ключи через `DEL`.
- Нужна для изоляции тестов между запусками.

---

## 10. Зависимости этапов

- **Этап 19** (completed): исправлена маршрутизация Ingress.
- **Этап 20** (текущий): не зависит от 19 логически, но требует стабильной работы всех unit-тестов.
- **Этап 21** (pending): воспроизводимое развёртывание — зависит от 20.

---

*План создан для субагента-реализатора этапа 20. Не изменять `docs/plan.md`, `docs/state.md` и production-код до начала реализации.*
