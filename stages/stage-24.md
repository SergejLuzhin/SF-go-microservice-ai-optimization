# Этап 24 — Повторить сравнение кэша и профилирование

План этапа `refactor-plan.md`, пункт 24. Статус: `pending` → обновить после выполнения.

## 1. Цель и границы

### Цель

Повторить (улучшенной методикой относительно этапа 15) контролируемое сравнение задержки
`GET /analyze` с включённым и выключенным кэшем на одном заранее заполненном окне данных,
проверить применённые параметры Redis (`maxmemory`, `volatile-lru`), при необходимости снять
и разобрать CPU-профиль под достаточной нагрузкой. Зафиксировать честно, достигнута ли цель
«снижение p95 на ≥20% за счёт кэша».

### Границы

- Go-код сервиса на этом этапе **не меняется** (это измерительный этап). Если CPU-профиль
  выявит очевидную проблему — фиксируется в отчёте как находка; изменение кода выходит за
  рамки этапа и требует отдельного согласования (согласно `docs/plan.md`, этап 17: менять
  Go-код только при очевидной проблеме в профиле).
- Не вносить постоянных изменений в стенд: ConfigMap, Deployment, HPA не редактируются.
  Настройки Redis (`CONFIG SET`) применяются, только если параметры не заданы, и фиксируются.
- Исходные данные и расчёты сохраняются в `loadtest/stage24_*`; итог — `loadtest/stage24_results.txt`.
- Никаких Git-коммитов. Комментарии в код не добавлять (новый Python-сценарий Locust — тоже без комментариев).

## 2. Факты из кода и стенда (проверено на момент планирования)

| Fact | Источник |
|---|---|
| Кэш включается env-переменной `CACHE_ENABLED`; выключается только явным значением `"false"` (по умолчанию включён) | `cmd/server/main.go:51-54` |
| Кэш — один ключ `analyze:result`, TTL 1 секунда, пишется при промахе; ошибки и 404 не кэшируются | `internal/http/server.go:106-145` |
| Режим без кэша: каждый `GET /analyze` выполняет `LRANGE window:metrics 0 50` + parse + `analysis.Analyze` | `internal/http/server.go:116-134`, `internal/redisclient/redisclient.go:96-115` |
| Ключ окна — `window:metrics` (имя окна `"metrics"` передаётся в `NewRedisClient`) | `cmd/server/main.go:41`, `internal/redisclient/redisclient.go:44` |
| pprof доступен на том же порту приложения по префиксу `/debug/pprof/` | `cmd/server/main.go:7,19-27` |
| В k8s `CACHE_ENABLED` прокидывается из ConfigMap `go-service-config` (значение `"true"`) | `k8s/deployment.yaml:38-42`, `k8s/configmap.yaml:9` |
| Redis на стенде — bitnami/redis standalone в namespace `go-service`, пароль в README (`check-redis.sh`), pod-метрика `app.kubernetes.io/component=master` | `README.md:108-123`, `k8s/check-redis.sh` |
| Предыдущий замер (этап 15): p95 с кэшем 0.622 мс, без кэша 0.739 мс, изменение −15.83% — цель ≥20% уже тогда не была достигнута; профиль CPU тогда был непригоден (10 мс выборок, 0.1% CPU) | `loadtest/_cache_comparison_stage15.txt` |
| Методика этапа 15: два локальных `go run` (порты 8082/8083), последовательные curl-запросы по 100 шт. — малая выборка, шум | `stages/stage-15.md:200-304` |
| Gотовый POST-only сценарий Locust есть; GET-only сценария для `/analyze` изолированно нет (в `locustfile.py` GET смешан с POST task(1)) | `loadtest/locustfile_post_only.py`, `loadtest/locustfile.py:20-22` |

**Вывод о методике.** Этап 15 мерил 100 последовательными curl-запросами — выборка мала,
шум велик. На этапе 24 сравнение выполняется тем же принципом (два процесса сервиса с разными
значениями `CACHE_ENABLED`, один общий Redis и одно окно), но нагрузкой Locust с фиксированными
параметрами и выборкой в тысячи запросов. Сервисы запускаются локально (`go run`) и подключаются
к Redis стенда через `kubectl port-forward` — так сравнение идёт на одном и том же окне
`window:metrics`, без изменения манифестов стенда.

## 3. Связанные файлы и зависимости

| Файл | Роль на этапе |
|---|---|
| `cmd/server/main.go` | запуск сервиса, env `PORT`, `REDIS_ADDR`, `REDIS_PASSWORD`, `CACHE_ENABLED`; pprof на том же порту |
| `internal/http/server.go` | логика `HandleAnalyze` (кэш/без кэша) — только чтение |
| `internal/redisclient/redisclient.go` | ключи `window:metrics`, `analyze:result` — только чтение |
| `k8s/configmap.yaml`, `k8s/deployment.yaml` | справка: как `CACHE_ENABLED` устроен в k8s — не изменяются |
| `k8s/check-redis.sh` | шаблон поиска Redis pod и подключения redis-cli |
| `loadtest/locustfile_post_only.py` | образец сценария; используется для нагрузки при съёме CPU-профиля |
| `loadtest/locustfile_analyze_get.py` | **создаётся**: GET-only сценарий `GET /analyze` |
| `loadtest/stage24_*` | **создаются**: артефакты этапа |
| Зависимости | Go 1.27+ (локально), `locust` (уже в `loadtest/requirements.txt`), `kubectl`, `minikube`, `redis-cli` (доступен внутри pod Redis) |

## 4. Шаги выполнения

Все команды выполняются из корня репозитория. Пароль Redis брать из `k8s/check-redis.sh`/README,
в артефакты его не копировать (использовать переменную окружения).

### Шаг 0. Проверка рабочего дерева и стенда (предусловия)

```bash
git status
kubectl config current-context
kubectl get pods -n go-service
kubectl get pods -n go-service -l app.kubernetes.io/component=master
kubectl top pods -n go-service
```

- Контекст kubectl должен быть локальным (minikube/kind); имена namespace/pod'ов сверить с выводом.
- На стенде не должно идти фоновой нагрузки: CPU подов приложения близок к покою.
- Остановить локальный Redis-контейнер, если запущен (`docker ps`), чтобы не путать Redis.

### Шаг 1. Проверить параметры Redis `maxmemory` / `volatile-lru` (пункт 3)

```bash
export REDIS_PASSWORD='<пароль из README/check-redis.sh>'
export REDIS_POD=$(kubectl get pods -n go-service \
  -l app.kubernetes.io/component=master -o jsonpath='{.items[0].metadata.name}')

kubectl exec -n go-service "$REDIS_POD" -- \
  redis-cli -a "$REDIS_PASSWORD" --no-auth-warning CONFIG GET maxmemory
kubectl exec -n go-service "$REDIS_POD" -- \
  redis-cli -a "$REDIS_PASSWORD" --no-auth-warning CONFIG GET maxmemory-policy
kubectl exec -n go-service "$REDIS_POD" -- \
  redis-cli -a "$REDIS_PASSWORD" --no-auth-warning INFO memory | head -20
```

Всё сохранить в `loadtest/stage24_redis_config.txt`.

Если `maxmemory-policy` не равен `volatile-lru` или `maxmemory` не равен `64mb`, применить:

```bash
kubectl exec -n go-service "$REDIS_POD" -- \
  redis-cli -a "$REDIS_PASSWORD" --no-auth-warning CONFIG SET maxmemory 64mb
kubectl exec -n go-service "$REDIS_POD" -- \
  redis-cli -a "$REDIS_PASSWORD" --no-auth-warning CONFIG SET maxmemory-policy volatile-lru
# повторить CONFIG GET и приложить результат
```

Отметить в отчёте: политика применена runtime-командой и может сброситься при рестарте pod'а
bitnami-чарта (известное ограничение, зафиксировано в `stages/stage-15.md:431`). Перед каждым
измерительным прогона повторный `CONFIG GET` — параметры должны быть подтверждены на момент
измерения.

### Шаг 2. Пробросить Redis стенда и подготовить общий Redis-доступ

```bash
kubectl port-forward -n go-service "pod/${REDIS_POD}" 16379:6379 &
PF_PID=$!
redis-cli -p 16379 -a "$REDIS_PASSWORD" --no-auth-warning ping   # ожидаем PONG
```

Зафиксируйте, что все локальные процессы сервиса подключаются к `localhost:16379` — это Redis
стенда. Порт 16379 выбран, чтобы не конфликтовать с локальным Redis 6379.

### Шаг 3. Собрать GET-only сценарий Locust

Создать `loadtest/locustfile_analyze_get.py` по образцу `locustfile_post_only.py`
(без комментариев в коде): единственный task — `self.client.get("/analyze")`,
`wait_time` настраивается параметрами прогона, класс `AnalyzeUser(HttpUser)`.
Пример структуры:

```python
import os

from locust import HttpUser, between, task


class AnalyzeUser(HttpUser):
    wait_time = between(0.0, float(os.environ.get("LOCUST_WAIT_MAX", "0.1")))

    @task
    def get_analyze(self):
        self.client.get("/analyze")
```

### Шаг 4. Запустить два экземпляра сервиса (кэш / без кэша)

Оба процесса работают с одним Redis стенда и, следовательно, с одним и тем же окном
`window:metrics`.

```bash
# Экземпляр С кэшем
REDIS_ADDR=localhost:16379 REDIS_PASSWORD="$REDIS_PASSWORD" PORT=8082 CACHE_ENABLED=true \
  go run ./cmd/server > /tmp/stage24_server_cached.log 2>&1 &
SERVER_CACHED_PID=$!

# Экземпляр БЕЗ кэша
REDIS_ADDR=localhost:16379 REDIS_PASSWORD="$REDIS_PASSWORD" PORT=8083 CACHE_ENABLED=false \
  go run ./cmd/server > /tmp/stage24_server_nocache.log 2>&1 &
SERVER_NOCACHE_PID=$!

for p in 8082 8083; do
  for i in $(seq 1 20); do
    curl -sf "http://localhost:${p}/healthz" && break || sleep 0.5
  done
done
```

Проверить в логах/поведении, что `CACHE_ENABLED` прочитан: `GET /analyze` на :8082 создаёт ключ
`analyze:result` (проверка — шаг 6), на :8083 не создаёт.

### Шаг 5. Заполнить окно один раз (51 POST) и подтвердить состояние

```bash
for i in $(seq 1 51); do
  curl -s -X POST http://localhost:8082/metrics \
    -H 'Content-Type: application/json' \
    -d '{"timestamp":"2026-01-15T10:30:00Z","cpu":50,"rps":100}' > /dev/null
done

redis-cli -p 16379 -a "$REDIS_PASSWORD" --no-auth-warning LLEN window:metrics   # ожидаем 51
```

Команды заполнения и вывод `LLEN` сохранить в `loadtest/stage24_window_fill.txt`.
До и после каждого измерительного прогона повторять `LLEN` — окно не должно меняться
(значения фиксированы, POST во время замеров не отправляются).

### Шаг 6. Прогон А: `GET /analyze` с кэшем (порт 8082)

Параметры нагрузки одинаковые для обоих прогонов: 100 пользователей, мгновенный спавн,
120 секунд, запись CSV.

```bash
cd loadtest
locust -f locustfile_analyze_get.py --headless \
  -u 100 -r 100 -t 120s \
  --host http://localhost:8082 \
  --csv stage24_run_cached --html stage24_run_cached.html \
  > stage24_run_cached.log 2>&1
```

Проверки во время и после прогона (сохранить в `loadtest/stage24_cache_key_check.txt`):

```bash
# во время прогона (в отдельном терминале): ключ должен существовать с TTL <= 1
redis-cli -p 16379 -a "$REDIS_PASSWORD" --no-auth-warning EXISTS analyze:result
redis-cli -p 16379 -a "$REDIS_PASSWORD" --no-auth-warning TTL  analyze:result
```

Из `stage24_run_cached__stats.csv` зафиксировать: количество запросов (выборка), p50/p95/p99,
долю ошибок по `GET /analyze`.

### Шаг 7. Прогон Б: `GET /analyze` без кэша (порт 8083)

Убедиться, что ключ кэша истёк (`TTL analyze:result` → `-2`), затем тот же прогон:

```bash
locust -f locustfile_analyze_get.py --headless \
  -u 100 -r 100 -t 120s \
  --host http://localhost:8083 \
  --csv stage24_run_nocache --html stage24_run_nocache.html \
  > stage24_run_nocache.log 2>&1
```

Проверка: во время прогона ключ `analyze:result` **не создаётся** (в моменте проверки `TTL` =
`-2` или ключ отсутствует — с учётом TTL 1 с достаточно зафиксировать несколько замеров в
прогоне и приложить их в `stage24_cache_key_check.txt`). Повторить `LLEN window:metrics` (51).

Никаких искусственных замедлений режима без кэша: тот же host-профиль машины, тот же Locust,
те же параметры; отличие только в env-переменной `CACHE_ENABLED` процесса.

После прогонов остановить сервисы и port-forward:

```bash
kill $SERVER_CACHED_PID $SERVER_NOCACHE_PID $PF_PID 2>/dev/null
```

### Шаг 8. Расчёт процентного изменения (пункты 1–2, 5)

Из `stage24_run_cached__stats.csv` и `stage24_run_nocache__stats.csv` (колонка `95%`) взять оба
p95 и вычислить:

```
Изменение p95 = (p95_cached − p95_nocache) / p95_nocache × 100%
```

Цель «снижение ≥20%» — `PASS` только если изменение ≤ −20%. Иначе честно зафиксировать
`FAIL — цель не достигнута` с фактическим процентом. Ожидание по данным этапа 15: результат
может снова быть в районе −10…−20%; подменять факт целевым значением запрещено.

Дополнительно указать в расчёте: объём выборки каждого прогона, RPS, долю ошибок, время прогонов.
Если p95 одного из прогонов близок к нулю/шуму и процент нестабилен — зафиксировать сырые числа
и оговорку, не «подгоняя» выборку.

### Шаг 9. CPU-профиль под достаточной нагрузкой (пункт 4)

Профиль необходимости («при необходимости») обоснован: профиль этапа 15 содержал 10 мс выборок (0.1% CPU) и непригоден — значит
«при необходимости» выполняется: снимаем новый профиль под нагрузкой.

1. Запустить экземпляр с кэшем на :8082 (шаг 4) и заполнить окно (шаг 5, если окно сброшено).
2. Создать нагрузку POST-ами (CPU-ёмкий путь) тем же `locustfile_post_only.py`:

```bash
cd loadtest
locust -f locustfile_post_only.py --headless -u 200 -r 50 -t 90s \
  --host http://localhost:8082 > stage24_pprof_load.log 2>&1 &
LOCPID=$!
```

3. Через ~20 секунд после старта нагрузки снять 30-секундный профиль:

```bash
curl -s "http://localhost:8082/debug/pprof/profile?seconds=30" \
  -o stage24_pprof_cpu.pprof
```

4. Разобрать и сохранить:

```bash
go tool pprof -top -nodecount=30 stage24_pprof_cpu.pprof > stage24_pprof_top.txt
```

Критерий «достаточной» нагрузки: ≥100 CPU-сэмплов в профиле и ≥100 RPS в `stage24_pprof_load.log`
одновременно с забором. Если сэмплов мало — поднять число пользователей и повторить один раз.

5. Остановить Locust и сервер; записать в `stage24_pprof_top.txt`/отчёт краткий вывод: какие
функции доминируют, есть ли «очевидная проблема» (по правилу docs/plan.md — менять Go-код только
при очевидной проблеме; на этом этапе — зафиксировать вывод, код не менять).

### Шаг 10. Сводный отчёт и обновление документов

Создать `loadtest/stage24_results.txt` (формат — см. раздел 7), в который включить:

- все команды (или ссылки на сохранённые логи) для воспроизведения;
- параметры стенда и нагрузки;
- вывод `CONFIG GET maxmemory` / `maxmemory-policy` на момент измерений;
- объёмы выборок, оба p95, расчёт процента, статус цели (`PASS`/`FAIL` честно);
- результаты проверки ключа кэша в обоих режимах;
- CPU-профиль: краткий top и вывод;
- ограничения (шум локальной машины, port-forward, runtime-настройка Redis и т.п.).

После проверки `stage-tester` обновить статус этапа 24 в `refactor-plan.md` и checkpoint в
`docs/state.md`.

## 5. Критерии приёмки (измеримые)

| # | Критерий | Как проверяется |
|---|---|---|
| A1 | `maxmemory=67108864` (64mb) и `maxmemory-policy=volatile-lru` подтверждены `CONFIG GET` на стенде на момент измерений (применены, если не были заданы; факт зафиксирован) | `loadtest/stage24_redis_config.txt` |
| A2 | Оба прогона выполнены на одном и том же окне: `LLEN window:metrics` = 51 до и после каждого прогона; POST-трафик во время замеров отсутствовал | `stage24_window_fill.txt`, логи |
| A3 | Параметры нагрузки обоих прогонов идентичны (users, spawn rate, duration, host-шаблон); сохранены объёмы выборок (число запросов), p50/p95/p99, доля ошибок | `stage24_run_cached__stats.csv`, `stage24_run_nocache__stats.csv`, отчёт |
| A4 | Процентное изменение p95 рассчитано по явной формуле и зафиксировано; режим без кэша не замедлялся искусственно (отличие прогонов — только `CACHE_ENABLED`) | `stage24_results.txt` |
| A5 | Цель «снижение p95 ≥20%» имеет честный статус: `PASS` при достижении, иначе `FAIL — цель не достигнута` с фактическим числом | `stage24_results.txt` |
| A6 | Факт работы кэша подтверждён: ключ `analyze:result` существует с TTL ≤1 с в режиме кэша и не создаётся в режиме без кэша | `stage24_cache_key_check.txt` |
| A7 | CPU-профиль снят под достаточной нагрузкой (≥100 сэмплов, ≥100 RPS), разобран `go tool pprof -top`, вывод сохранён и прокомментирован | `stage24_pprof_cpu.pprof`, `stage24_pprof_top.txt` |
| A8 | Результаты воспроизводимы: в отчёте/логах есть все команды; факты не подменены целевыми значениями | ревизия `stage24_results.txt` |

Негативные/контрольные сценарии:

- N1: если `CACHE_ENABLED=false` не сработал (ключ `analyze:result` создаётся) — прогон Б
  невалиден, остановить и разобрать причину (env не передан), повторить.
- N2: если окно изменилось между прогонами (`LLEN` ≠ 51 или в окне посторонний трафик) —
  оба прогона повторить после выяснения источника POST-трафика.
- N3: если Redis стенда недоступен или port-forward рвётся — не подменять Redis локальным молча;
  зафиксировать и согласовать вариант (локальный docker Redis как в этапе 15) как отдельный
  документированный вариант с пометкой об отличии условий.

## 6. Команды проверки

Go-код на этапе не изменяется, поэтому:

| Проверка | Статус на этапе |
|---|---|
| `gofmt -l .` | NOT_RUN — не применимо (код не менялся); при любом изменении файлов `.go` выполнить обязательно |
| `go build ./...` | NOT_RUN — не применимо; рекомендуется однократно выполнить как sanity-проверку перед `go run` |
| `go test ./...` | NOT_RUN — не применимо (как на этапе 23) |
| `go test -race ./...` | NOT_RUN — не применимо |
| Фактические проверки этапа | шаги 1–9: `CONFIG GET`, `LLEN`, Locust-прогоны, `EXISTS`/`TTL` ключа кэша, `go tool pprof -top` |

## 7. Ожидаемый формат итоговых результатов (`loadtest/stage24_results.txt`)

```
=== Этап 24: сравнение кэша и профилирование ===
Дата/время, контекст kubectl, версия locust, версия go (go version)

--- Redis (на момент измерений) ---
maxmemory: <значение CONFIG GET>
maxmemory-policy: <значение CONFIG GET>
(применялось ли CONFIG SET на этом этапе: да/нет)

--- Условия сравнения ---
Окно: window:metrics, LLEN=51 до/после прогонов, POST-трафик на стенде отсутствовал
Нагрузка (оба прогона): users=100, spawn=100/s, duration=120s, host=<...>
Инстансы: :8082 CACHE_ENABLED=true, :8083 CACHE_ENABLED=false, Redis стенда через port-forward :16379

--- Результаты ---
С кэшем:     запросов N1, p50=…, p95=…, p99=…, ошибки …%
Без кэша:    запросов N2, p50=…, p95=…, p99=…, ошибки …%
Изменение p95: (p95_cached − p95_nocache)/p95_nocache × 100% = …%
Проверка ключа analyze:result: с кэшем EXISTS=1/TTL≤1; без кэша не создавался

--- Цель: снижение p95 ≥20% ---
Статус: PASS|FAIL — <фактическое число, без подмены>

--- CPU-профиль (30s под нагрузкой) ---
Сэмплов: …, RPS в момент забора: …
Топ-10: <из stage24_pprof_top.txt>
Вывод: <очевидная проблема: да/нет; Go-код не изменялся>

--- Воспроизведение ---
<полный список команд по шагам 1–9>

--- Ограничения ---
<шум локальной машины, port-forward, runtime-настройка Redis и пр.>
```

## 8. Риски и их обработка

| Риск | Вероятность | Обработка |
|---|---|---|
| Шум локальной машины/ port-forward скрывает эффект кэша (разница p95 в пределах шума) | средняя | Замерить оба p95 с выборками; при подозрении на шум повторить пару прогонов один раз и зафиксировать вариативность; результат — честный, без «улучшения» цифр |
| Redis стенда перезапускается и сбрасывает `maxmemory`/`volatile-lru` (bitnami chart) | низкая | `CONFIG GET` непосредственно перед каждым прогоном; повторный `CONFIG SET` + пометка в отчёте |
| Посторонний POST-трафик на стенде меняет окно между прогонами | низкая | Проверка `LLEN` до/после; отсутствие параллельных нагрузочных прогонов на стенде; при изменении — повтор по N2 |
| Кэш на :8082 маскирует разницу (TTL 1 с при высокой RPS → почти 100% попаданий) — это штатное поведение, но нужно доказать | — | Проверка A6: `EXISTS`/`TTL` ключа в обоих режимах |
| pprof под малой нагрузкой снова даст непригодный профиль (как этап 15) | средняя | Критерий ≥100 сэмплов и ≥100 RPS; один повтор с большей нагрузкой |
| Conflicting port 8082/8083/16379 заняты | низкая | Проверить `lsof -i :8082 -i :8083 -i :16379` перед шагом 4 |
| `go run` компиляция замедляет старт | низкая | Ждать `/healthz` до 10 с (цикл в шаге 4) |

## 9. Блокеры (проверено при планировании)

Ничего не блокирует: механизм переключения кэша (`CACHE_ENABLED` env) подтверждён кодом
(`cmd/server/main.go`), k8s-конфигурация и Redis стенда — манифестами и README, доступ к
pprof — из кода `cmd/server/main.go`. Предусловие выполнения: стенд запущен и Redis стенда
доступен через `kubectl`/port-forward. Если на момент выполнения стенд недоступен — этап
пометить `blocked` с причиной, не подменяя условия локальным Redis без явной фиксации в отчёте.