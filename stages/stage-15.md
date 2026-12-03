# Этап 15: Профилирование и сравнение кэша

**Статус:** `pending`
**Предшествующие этапы:** 01–14 — `completed`
**Зависимые этапы:** 16, 17 — могут зависеть от результатов этого этапа

---

## Цель и границы этапа

Снять базовый CPU-профиль Go-сервиса через `net/http/pprof` в локальном запуске, настроить Redis с ограничениями памяти и политикой `volatile-lru` для вытеснения кэша с TTL (а не окна RPS), провести контролируемое сравнение производительности `GET /analyze` с включённым и выключенным кэшем (`CACHE_ENABLED`) на одном и том же заранее заполненном окне данных. Результаты записать в `loadtest/_cache_comparison_stage15.txt`.

**Границы:**
- Изменять Go-код только если профиль выявил очевидную проблему (например, отсутствие регистрации pprof-маршрутов).
- Не проводить стресс-тест вытеснения ключей в Redis.
- Не выставлять `pprof` через Ingress — только через локальный порт.
- Не замедлять режим без кэша искусственно (не добавлять `time.Sleep` и т. п.).
- Не изменять публичные API-контракты.

---

## Связанные исходные файлы, пакеты и зависимости

### Файлы для чтения (фактические, существующие)
| Файл | Роль |
|---|---|
| `cmd/server/main.go` | Точка входа — требуется добавить импорт `net/http/pprof` и регистрацию маршрута |
| `internal/http/server.go` | `HandleAnalyze` — логика кэширования: `GetCache` / `SetCache` с TTL 1 сек |
| `internal/redisclient/redisclient.go` | `WindowStore` интерфейс, методы `GetCache`, `SetCache` |
| `internal/engine/engine.go` | `Engine.ProcessEvent` — обработка POST |
| `internal/analysis/analysis.go` | `Analyze` — вычисление prediction/anomaly |
| `go.mod` | Зависимости: `github.com/redis/go-redis/v9`, `github.com/prometheus/client_golang` |
| `Dockerfile` | Многостадийная сборка |
| `k8s/deployment.yaml` | ConfigMap `go-service-config` содержит `CACHE_ENABLED` |

### Файлы для создания
| Файл | Роль |
|---|---|
| `loadtest/_cache_comparison_stage15.txt` | Файл результатов сравнения кэша |
| `loadtest/_pprof_cpu_stage15.txt` | Текстовая расшифровка CPU-профиля |

### Файлы без изменений
- Все тестовые файлы (`*_test.go`) — не изменяем.
- `k8s/*.yaml` — не меняем (настройка Redis выполняется локально, не в кластере).
- `go.mod`, `go.sum` — не меняем.

---

## Детальные действия

### Шаг 1. Добавить `net/http/pprof` в точку входа

**Файл:** `cmd/server/main.go`

**Контекст:** В файле нет импорта `net/http/pprof`. Стандартный `net/http/pprof` регистрирует маршруты на `/debug/pprof/*`. Так как `main.go` создаёт сервер через `http.Server` с явным `Handler: srv` (где `srv` — экземпляр `http.Server`, использующий свой `ServeMux`), маршруты pprof не попадут в обработчик. Их нужно зарегистрировать явно.

**Действия:**

1. Добавить импорт `net/http/pprof` в список импортов `cmd/server/main.go`.

2. После вызова `srv.SetupRoutes()` добавить:

```go
http.HandleFunc("/debug/pprof/", pprof.Index)
http.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
http.HandleFunc("/debug/pprof/profile", pprof.Profile)
http.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
```

Это разместит pprof-маршруты на корневом `http.ServeMux`, который используется `http.Server`, до того как запросы передадутся `srv`.

**Почему так:** `http.Server` без явного `Handler` использует `DefaultServeMux`, куда `pprof` регистрирует свои маршруты. В текущем коде `Handler: srv` перехватывает всё, поэтому profiler недоступен. Регистрация на глобальном `DefaultServeMux` решит это без изменения `Server` или его `ServeHTTP`.

**Проверка после шага:** `go build ./...` должен пройти без ошибок.

---

### Шаг 2. Локальный запуск сервиса и проверка pprof

**Действия:**

1. Убедиться, что локальный Redis запущен:

```bash
redis-cli ping
```

Если не отвечает — запустить через Docker:

```bash
docker run -d --name redis-stage15 -p 6379:6379 redis:7-alpine
```

2. Запустить Go-сервис с включённым кэшем (по умолчанию):

```bash
REDIS_ADDR=localhost:6379 REDIS_PASSWORD="" PORT=8080 go run ./cmd/server
```

3. В другом терминале проверить доступность pprof:

```bash
curl -s http://localhost:8080/debug/pprof/ | head -20
```

Должны быть ссылки: `cmdline`, `goroutine`, `heap`, `profile`, `symbol`, `trace`.

4. Проверить конкретный endpoint:

```bash
curl -s http://localhost:8080/debug/pprof/profile?seconds=5 > /dev/null
```

Это сформирует 5-секундный CPU-профиль в памяти.

5. Остановить сервис (`Ctrl-C`).

---

### Шаг 3. Снять CPU-профиль и сохранить расшифровку

**Действия:**

1. Запустить сервис с заполненным окном данных (чтобы профиль был репрезентативным для `GET /analyze`):

```bash
REDIS_ADDR=localhost:6379 REDIS_PASSWORD="" PORT=8081 go run ./cmd/server &
SERVER_PID=$!
```

2. Заполнить окно 51 POST-запросом (аналогично тестам в `server_test.go`):

```bash
for i in $(seq 1 51); do
  curl -s -X POST http://localhost:8081/metrics \
    -H 'Content-Type: application/json' \
    -d '{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}' > /dev/null
done
```

3. Снять CPU-профиль (5 секунд при фоновых запросах):

```bash
curl -s "http://localhost:8081/debug/pprof/profile?seconds=5" -o /tmp/cpu_stage15.pprof
```

4. Расшифровать профиль и сохранить:

```bash
go tool pprof -top -nodecount=30 /tmp/cpu_stage15.pprof > loadtest/_pprof_cpu_stage15.txt
```

5. Зафиксировать первые 10 строк результата в файле сравнения (см. Шаг 6).

6. Остановить сервис:

```bash
kill $SERVER_PID 2>/dev/null
wait $SERVER_PID 2>/dev/null
```

---

### Шаг 4. Настроить Redis: `maxmemory` + `volatile-lru`

**Контекст:** В текущей архитектуре Redis хранит два типа ключей:
- Список окна RPS: `window:metrics` — не имеет TTL, не должен вытесняться.
- Кэш результата: `analyze:result` — имеет TTL (1 секунда), должен вытесняться при нехватке памяти.

**Действия:**

1. Подключиться к локальному Redis и задать параметры:

```bash
redis-cli CONFIG SET maxmemory 64mb
redis-cli CONFIG SET maxmemory-policy volatile-lru
```

2. Проверить настройки:

```bash
redis-cli CONFIG GET maxmemory
redis-cli CONFIG GET maxmemory-policy
```

Ожидаемый вывод:
```
1) "maxmemory"
2) "67108864"
1) "maxmemory-policy"
2) "volatile-lru"
```

3. Записать результат настройки в `loadtest/_cache_comparison_stage15.txt`.

**Примечание:** `volatile-lru` удаляет ключи с установленным TTL по алгоритму LRU, сохраняя ключи без TTL (наш список окна RPS). Это именно то, что требуется.

---

### Шаг 5. Сравнение кэша: прогон с кэшем и без

**Контекст:** Нужно сравнить задержку `GET /analyze` на одном и том же заранее заполненном окне данных при двух конфигурациях: `CACHE_ENABLED=true` (по умолчанию) и `CACHE_ENABLED=false`.

**Важно:** Сравнение проводится на одном сервере с одним Redis. Сначала — с кэшем, затем — без. Между прогнами окно данных не должно меняться (не отправлять POST).

#### 5.1. Прогон с кэшем (`CACHE_ENABLED=true`)

1. Запустить сервис с включённым кэшем:

```bash
REDIS_ADDR=localhost:6379 REDIS_PASSWORD="" PORT=8082 CACHE_ENABLED=true go run ./cmd/server &
SERVER_PID=$!
```

2. Подождать готовности:

```bash
for i in $(seq 1 10); do
  curl -s http://localhost:8082/healthz > /dev/null && break
  sleep 0.5
done
```

3. Заполнить окно 51 POST-запросом:

```bash
for i in $(seq 1 51); do
  curl -s -X POST http://localhost:8082/metrics \
    -H 'Content-Type: application/json' \
    -d '{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}' > /dev/null
done
```

4. Выполнить 100 запросов `GET /analyze` с замером времени, сохранить p50 и p95:

```bash
curl -s http://localhost:8082/debug/pprof/profile?seconds=2 > /dev/null &

# Замер с кэшем
START=$(date +%s%N)
for i in $(seq 1 100); do
  curl -s -o /dev/null -w "%{time_total}\n" http://localhost:8082/analyze >> /tmp/cache_enabled_times.txt
done
END=$(date +%s%N)

# Рассчитать p95
sort -n /tmp/cache_enabled_times.txt | awk 'NR==1{min=$0} {a[NR]=$0} END{idx=int(NR*0.95); if(idx<1) idx=1; print a[idx]}' > /tmp/cache_enabled_p95.txt
awk '{sum+=$1} END{print sum/NR}' /tmp/cache_enabled_times.txt > /tmp/cache_enabled_p50.txt
```

5. Остановить сервис:

```bash
kill $SERVER_PID 2>/dev/null
wait $SERVER_PID 2>/dev/null
```

#### 5.2. Прогон без кэша (`CACHE_ENABLED=false`)

1. Запустить сервис с отключённым кэшем (на другом порту, чтобы не было конфликтов):

```bash
REDIS_ADDR=localhost:6379 REDIS_PASSWORD="" PORT=8083 CACHE_ENABLED=false go run ./cmd/server &
SERVER_PID=$!
```

2. Подождать готовности:

```bash
for i in $(seq 1 10); do
  curl -s http://localhost:8083/healthz > /dev/null && break
  sleep 0.5
done
```

3. Заполнить окно **теми же самыми значениями** (51 POST-запрос с `rps:100`):

```bash
for i in $(seq 1 51); do
  curl -s -X POST http://localhost:8083/metrics \
    -H 'Content-Type: application/json' \
    -d '{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}' > /dev/null
done
```

4. Выполнить 100 запросов `GET /analyze`:

```bash
START=$(date +%s%N)
for i in $(seq 1 100); do
  curl -s -o /dev/null -w "%{time_total}\n" http://localhost:8083/analyze >> /tmp/cache_disabled_times.txt
done
END=$(date +%s%N)

sort -n /tmp/cache_disabled_times.txt | awk 'NR==1{min=$0} {a[NR]=$0} END{idx=int(NR*0.95); if(idx<1) idx=1; print a[idx]}' > /tmp/cache_disabled_p95.txt
awk '{sum+=$1} END{print sum/NR}' /tmp/cache_disabled_times.txt > /tmp/cache_disabled_p50.txt
```

5. Остановить сервис:

```bash
kill $SERVER_PID 2>/dev/null
wait $SERVER_PID 2>/dev/null
```

---

### Шаг 6. Записать результаты в `loadtest/_cache_comparison_stage15.txt`

Содержимое файла:

```
=== Этап 15: Профилирование и сравнение кэша ===

--- CPU-профиль (top-10) ---
[содержимое первых 10 строк из loadtest/_pprof_cpu_stage15.txt]

--- Настройка Redis ---
maxmemory: 64mb (67108864 байт)
maxmemory-policy: volatile-lru

--- Сравнение кэша (100 запросов GET /analyze) ---

С кэшем (CACHE_ENABLED=true):
  p50: [значение из /tmp/cache_enabled_p50.txt] сек
  p95: [значение из /tmp/cache_enabled_p95.txt] сек

Без кэша (CACHE_ENABLED=false):
  p50: [значение из /tmp/cache_disabled_p50.txt] сек
  p95: [значение из /tmp/cache_disabled_p95.txt] сек

Процент изменения p95:
  [формула: (p95_enabled - p95_disabled) / p95_disabled * 100]%

Вывод: [если выигрыш >= 20% → "Кэш обеспечивает снижение p95 на X%. Цель достигнута."
        иначе → "Кэш обеспечивает снижение p95 на X%. Цель снижения >= 20% не достигнута,
        но фактический результат зафиксирован."]
```

---

### Шаг 7. Запуск тестов

Выполнить все обязательные проверки:

```bash
# 1. Форматирование
gofmt -d cmd/server/main.go

# 2. Сборка
go build ./...

# 3. Юнит-тесты
go test ./...

# 4. Гоночные тесты (engine использует goroutines)
go test -race ./...
```

Все команды должны завершиться с кодом 0.

---

## Критерии приёмки

| № | Критерий | Статус |
|---|---|---|
| 1 | `go tool pprof` открывает профиль (файл `/tmp/cpu_stage15.pprof` существует, расшифровка в `loadtest/_pprof_cpu_stage15.txt`) | [ ] |
| 2 | Redis применил политику `volatile-lru` + `maxmemory` (подтверждено через `CONFIG GET`) | [ ] |
| 3 | Записаны оба значения p95 (с кэшем и без кэша) | [ ] |
| 4 | Записан процент изменения p95 относительно режима без кэша | [ ] |
| 5 | Если выигрыш < 20% — результат зафиксирован, статус цели `FAIL` (не `PASS`) | [ ] |
| 6 | `go build ./...` проходит без ошибок | [ ] |
| 7 | `go test ./...` проходит без ошибок | [ ] |
| 8 | `go test -race ./...` проходит без race conditions | [ ] |
| 9 | Файл `loadtest/_cache_comparison_stage15.txt` создан и содержит все данные | [ ] |
| 10 | pprof не выставлен через Ingress (маршруты только на `/debug/pprof/`, не в `k8s/ingress.yaml`) | [ ] |

---

## Тест-кейсы (негативные сценарии)

| № | Сценарий | Ожидаемое поведение |
|---|---|---|
| N1 | `curl /debug/pprof/` недоступен | Ошибка этапа: pprof не зарегистрирован — проверить шаг 1 |
| N2 | Redis не отвечает при CONFIG SET | Ошибка этапа: проверить `redis-cli ping` |
| N3 | Окно данных пустое при прогоне кэша | `GET /analyze` возвращает 404 — это корректно, нужно заполнить данными |
| N4 | Окно данных разное между двумя прогонами | Результат сравнения некорректен — повторить прогон |
| N5 | POST запрос во время прогона `GET` | Изменяет окно — не допускать, использовать разные порты/процессы |
| N6 | `CACHE_ENABLED` не считывается | Сервис работает с кэшем всегда — проверить лог запуска |

---

## Команды проверки (итоговые)

```bash
# Форматирование
gofmt -d cmd/server/main.go
# Должен быть пустой вывод (файл уже отформатирован)

# Сборка
go build ./...
# Должен завершиться с кодом 0

# Юнит-тесты
go test ./...
# Все тесты должны пройти

# Гоночные тесты
go test -race ./...
# Без race detection warnings
```

---

## Ограничения, риски и блокеры

### Риски
1. **Локальный Redis не запущен.** Решить: `docker run -d --name redis-stage15 -p 6379:6379 redis:7-alpine`.
2. **Порт 8080 занят.** Использовать альтернативные порты 8081–8083.
3. **Результат сравнения может быть шумным** из-за фоновых процессов. Использовать `curl -s -o /dev/null` для минимизации вывода.
4. **Go-профилирование через HTTP** требует, чтобы сервер работал в то время как снимается профиль — это нормальная практика и не является блокировкой.

### Блокеры
- **Нет.** Все зависимости (Redis, Go, curl) доступны в локальной среде.
- **pprof не в коде** — это не блокер, а часть шага 1 (нужно добавить импорт).

### Ограничения
- Сравнение проводится на одном локальном узле — результаты не репрезентативны для много-реплик K8s.
- 100 запросов — малая выборка; для production нужно больше.
- `volatile-lru` — политика на одном instance Redis; в K8s (bitnami chart) настройка может перезаписываться при рестарте.

---

## Изменения исходных файлов

| Файл | Изменение |
|---|---|
| `cmd/server/main.go` | Добавить импорт `net/http/pprof` и регистрацию pprof-маршрутов |
| `loadtest/_cache_comparison_stage15.txt` | **Создать** — результаты сравнения |
| `loadtest/_pprof_cpu_stage15.txt` | **Создать** — расшифровка CPU-профиля |
| `docs/plan.md` | Обновить статус этапа 15 → `completed` (после выполнения) |
| `docs/state.md` | Обновить checkpoint (после выполнения) |

---

## Вопросы

Нет несогласованных существенных решений. Все параметры (TTL кэша, размер окна, число запросов, политика eviction) определены заранее и согласованы с `docs/plan.md`.
