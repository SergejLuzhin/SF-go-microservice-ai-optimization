# Этап 17: README и проверка воспроизводимости

**Номер:** 17
**Статус:** pending
**Зависит от:** этап 16 (completed)
**Связанные файлы этапа:** `README.md` (обновить), проверка `docs/plan.md`, `docs/state.md` (обновить после выполнения)

---

## 1. Цель и границы этапа

### Цель
Написать содержательный `README.md` в корне проекта, который позволяет новому разработчику понять что делает сервис, как его запустить локально и в Minikube, получить доступ к мониторингу и воспроизвести нагрузочные тесты. Зафиксировать фактические результаты этапа 16 вместо целевых показателей.

### Границы
- **Делать:** обновить `README.md` (содержимое, структура, ссылки на файлы проекта), сверить объём Go-кода и цифры результатов с фактическими данными.
- **Не делать:** не писать новый Go-код, не менять YAML-манифесты, не запускать Minikube или Docker. Не редактировать `docs/plan.md` и `docs/state.md` — это делает агент `stage-tester` или главный агент после завершения этапа.

### Критерии приёмки этапа
1. `README.md` содержит все 10 секций из плана ниже.
2. В разделе «Фактические результаты» указаны числа из `docs/state.md` (этап 16), а не цели из `docs/plan.md`.
3. В README не содержится никаких секретов (пароли, токены, закрытые данные Redis).
4. Объём содержательного Go-кода (non-blank, non-comment строки в `.go` файлах) находится в диапазоне 200–300 строк по ориентиру задания.
5. Команды локального запуска в README синтаксически верны (bash —n проверку).

---

## 2. Связанные исходные файлы и данные

### Файлы для чтения (источники данных для README)

| Файл | Что взять |
|---|---|
| `README.md` (текущий) | Заменить содержимое (сейчас только заголовок `# SF-go-microservice-ai-optimization`) |
| `docs/state.md` | Фактические результаты этапа 16 для секции результатов |
| `loadtest/_report_stage16.txt` | Альтернативный источник цифр результата |
| `cmd/server/main.go` | Структура точки входа (упоминание в разделе архитектуры) |
| `internal/analysis/analysis.go` | Описание аналитики (rolling average + z-score) |
| `internal/engine/engine.go` | Описание движка (goroutines + channels + Redis window) |
| `internal/http/server.go` | Список эндпоинтов (`POST /metrics`, `GET /analyze`, `GET /metrics` Prometheus, `GET /healthz`) |
| `internal/http/metrics_request.go` | Формат входного JSON (`timestamp`, `cpu`, `rps`) |
| `internal/metrics/metrics.go` | Описание Prometheus-метрик (counters, histogram) |
| `internal/redisclient/redisclient.go` | Описание Redis (sliding window, кэш) |
| `internal/analysis/synthetic.go` | Упоминание синтетического тестового набора |
| `Dockerfile` | Команда сборки (`docker build -t go-service:local .`) |
| `k8s/minikube-start.sh` | Команда старта Minikube |
| `k8s/namespace.yaml` | Имя namespace `go-service` |
| `k8s/deployment.yaml` | Имя Deployment `go-service`, реплики, readiness probe |
| `k8s/service.yaml` | Service `go-service` port 80 → 8080 |
| `k8s/hpa.yaml` | HPA `go-service-hpa`, min 2, max 5, CPU target 70% |
| `k8s/ingress.yaml` | Ingress `go-service-ingress`, NGINX, rewrite-target |
| `k8s/configmap.yaml` | ConfigMap `go-service-config` |
| `k8s/prometheus-values.yaml` | Alert rule `HighAnomalyRate` |
| `k8s/grafana-values.yaml` | Grafana datasource → Prometheus |
| `k8s/prometheus-service.yaml` | Prometheus NodePort 30090 |
| `k8s/grafana-service.yaml` | Grafana NodePort 30091 |
| `go.mod` | Module name `go-microservice-ai-optimization`, Go 1.27.4 |
| `loadtest/locust_stage16.log` | Ссылка на лог теста |
| `loadtest/result_stats_16.csv` | Ссылка на результат теста |
| `loadtest/hpa_describe_stage16.txt` | Ссылка на HPA events |

### Что НЕ включать в README
- Значение `redis-password` из `k8s/redis-secret.yaml` (base64-кодированный секрет).
- Полные YAML-файлы (только ссылки).
- Логи тестов целиком (только ссылки).
- Скриншоты (примечание, что скриншоты создаются отдельно).

---

## 3. Упорядоченные действия

### Шаг 17.1 — Подсчёт объёма Go-кода (до записи в README)

1. Посчитать non-blank, non-comment строки в следующих файлах (исключая `_test.go`):
   - `cmd/server/main.go`
   - `internal/analysis/analysis.go`
   - `internal/analysis/synthetic.go`
   - `internal/engine/engine.go`
   - `internal/http/server.go`
   - `internal/http/metrics_request.go`
   - `internal/metrics/metrics.go`
   - `internal/redisclient/redisclient.go`

**Ориентир из задания:** 200–300 строк содержательного Go-кода. Если фактическое число выходит за пределы, зафиксировать фактическое значение в README без попытки подогнать.

**Как считать:** для каждого `.go` файла (исключая тесты) — посчитать строки, которые не пустые и не начинаются с `//`. Суммировать по всем файлам.

### Шаг 17.2 — Написать структуру README

Создать файл `README.md` со следующей структурой секций:

```
# SF-go-microservice-ai-optimization

## Описание

Краткое описание: высоконагруженный HTTP-сервис на Go для приёма метрик (timestamp, CPU, RPS) с аналитикой на основе rolling average и z-score. Сервис кеширует результат аналитики в Redis с коротким TTL. Все данные временные (окно 50 последних событий), persistence не требуется.

## Стек

- Go 1.27+ (module: go-microservice-ai-optimization)
- Redis (sliding window + кэш)
- Kubernetes / Minikube (Deployment, HPA, Ingress)
- Prometheus + Grafana (мониторинг, алерты)
- Locust (нагрузочное тестирование)

## API

Таблица эндпоинтов:

| Метод | Путь | Описание |
|---|---|---|
| POST | /metrics | Принять метрику (JSON: timestamp, cpu, rps) |
| GET | /analyze | Текущий прогноз аналитики (с кэшем) |
| GET | /metrics | Prometheus metrics |
| GET | /healthz | Health check |

Пример запроса POST /metrics:

```bash
curl -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-12-04T10:00:00Z","cpu":45.2,"rps":500}'
```

Пример ответа:

```json
{"accepted":true,"anomaly":false}
```

## Локальный запуск

```bash
# 1. Запустить локальный Redis
redis-server

# 2. Запустить сервис
go run ./cmd/server

# Или собрать и запустить бинарник:
go build -o go-service ./cmd/server
./go-service
```

Переменные окружения:

| Переменная | По умолчанию | Описание |
|---|---|---|
| PORT | 8080 | HTTP порт |
| REDIS_ADDR | localhost:6379 | Адрес Redis |
| REDIS_PASSWORD | (пусто) | Пароль Redis |
| CACHE_ENABLED | true | Включить кэш GET /analyze |

## Развёртывание в Minikube

```bash
# 1. Старт Minikube
./k8s/minikube-start.sh

# 2. Создать namespace
kubectl apply -f k8s/namespace.yaml

# 3. Загрузить образ
minikube image load go-service:local

# 4. Развернуть всё
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/redis-secret.yaml
kubectl apply -f k8s/deployment.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/hpa.yaml
kubectl apply -f k8s/ingress.yaml

# 5. Проверить pods
kubectl get pods -n go-service
```

## Мониторинг

| Сервис | Доступ | Порт (NodePort) |
|---|---|---|
| Prometheus | `kubectl port-forward svc/prometheus-server -n go-service 9090:80` | 30090 |
| Grafana | `kubectl port-forward svc/grafana -n go-service 3000:80` | 30091 |
| Grafana (внешний) | http://localhost:30091 | 30091 |

Дашборды Grafana:
- `k8s/grafana-dashboard-requests.json` — RPS и задержка
- `k8s/grafana-dashboard-analytics.json` — аномалии в минуту

Алерт Alertmanager: `HighAnomalyRate` — более 5 аномалий за минуту.

## Тесты

```bash
# Unit-тесты
go test ./...

# Проверка на race
go test -race ./...

# Проверка форматирования
gofmt -l .

# Сборка
go build ./...
```

Нагрузочное тестирование (Locust):

```bash
cd loadtest
pip install -r requirements.txt
locust -f locustfile.py --host http://<ingress-address> --users 1700 --spawn-rate 100 --run-time 4m
```

## Фактические результаты (этап 16)

> Ниже указаны фактические цифры прогона ≥ 1 000 RPS, а не целевые показатели.

- **RPS (POST /metrics):** avg 1 010, peak 1 030 (цель ≥ 1 000 — выполнена)
- **p95 задержка POST:** 20 мс
- **p99 задержка POST:** 64 мс
- **p95 задержка GET /analyze:** 16 мс
- **p99 задержка GET /analyze:** 46 мс
- **Доля успешных POST:** 100% (236 495 POST, 0 ошибок)
- **Всего запросов:** 315 105 (236 495 POST + 78 610 GET)
- **Реплики HPA:** 2 → 5
- **Счётчик аномалий Prometheus:** 10
- **CPU HPA (после прогона):** 119% / 70% (max replicas reached)
- **Длительность прогона:** 4 минуты (разгон ~17 сек + 3 мин устойчивого)

## Структура кода

```
cmd/server/main.go          — точка входа
internal/analysis/          — rolling average + z-score
internal/engine/            — goroutines, channels, Redis window
internal/http/              — HTTP-маршрутизация, парсинг JSON
internal/metrics/           — Prometheus counters и histogram
internal/redisclient/       — Redis sliding window + кэш
k8s/                        — Kubernetes YAML-манифесты
loadtest/                   — сценарий Locust и артефакты тестов
```

Объём Go-кода: **[заполнить по результатам шага 17.1]** строк (исключая тесты).

## Примечания

- Данные временные: Redis хранит не более 51 значения RPS (последнее + 50 предыдущих).
- Ответ GET /analyze кэшируется в Redis с TTL 1 секунда.
- Секреты (пароли) не хранятся в репозитории; `k8s/redis-secret.yaml` содержит base64-заглушку.

## Ссылки на артефакты

- Лог нагрузочного теста: `loadtest/locust_stage16.log`
- Итоговая статистика: `loadtest/result_stats_16.csv`
- Таймлайн RPS: `loadtest/stats_history_16.csv`
- HPA events: `loadtest/hpa_describe_stage16.txt`
- Состояние Pod'ов: `loadtest/pods_stage16.txt`
- CPU после прогона: `loadtest/_cpu_after_stage16.txt`
- Агрегированный отчёт: `loadtest/_report_stage16.txt`
```

### Шаг 17.3 — Подставить фактическое число строк Go-кода

После шага 17.1 вставить реальное число строк в секцию «Объём Go-кода». Если число выходит за пределы 200–300, указать фактическое значение и примечание (например, «превышает ориентир, включает весь сервисный код»).

### Шаг 17.4 — Проверка безопасности

Пройтись по тексту README и убедиться, что:
1. Нет паролей, токенов, base64-значений секретов.
2. Нет закрытых IP-адресов или внутренних доменов кластера, которые могут быть чувствительными (hostname Redis `redis-master.go-service.svc.cluster.local` допустим в документации).
3. Нет закомментированных секций с секретными данными.

### Шаг 17.5 — Проверка синтаксиса команд

1. Проверить bash —n на каждой команде shell в README (или хотя бы ключевые: `go build`, `go test`, `kubectl apply`, `redis-server`).
2. Проверить, что все относительные пути к файлам в README соответствуют реальному дереву проекта.

### Шаг 17.6 — Финальная вычитка

1. Убедиться, что секция «Фактические результаты» ссылается на цифры из `docs/state.md` (этап 16) и не содержит целевых значений из `docs/plan.md`.
2. Убедиться, что все 10 секций присутствуют и осмысленны.
3. Убедиться, что форматирование Markdown корректно (заголовки, таблицы, кодовые блоки с языковой подсветкой).

---

## 4. Критерии приёмки и тест-кейсы

### Обязательные проверки (критерии приёмки)

| # | Проверка | Статус |
|---|---|---|
| 1 | `README.md` существует и содержит ≥ 10 секций | |
| 2 | В секции «Фактические результаты» указаны цифры из `docs/state.md` (этап 16), а не цели | |
| 3 | В README не содержится никаких секретов (паролей, токенов, base64-значений) | |
| 4 | Объём Go-кода (non-blank, non-comment .go файлы без тестов) в диапазоне 200–300 или фактическое число указано с примечанием | |
| 5 | Команды `go build ./...`, `go test ./...`, `go test -race ./...`, `gofmt -l .` выполняются без ошибок | |
| 6 | Все относительные пути к файлам в README существуют на диске | |
| 7 | `bash -n` на командах shell в README проходит без ошибок синтаксиса | |
| 8 | Ссылка на `loadtest/locustfile.py` соответствует реальному файлу | |

### Негативные сценарии

| № | Сценарий | Что проверяем |
|---|---|---|
| N1 | Пароль Redis найден в README | grep по паролю из `k8s/redis-secret.yaml` → должно быть 0 совпадений |
| N2 | В секции результатов указаны цели вместо фактов | Сравнить числа из README с `docs/state.md` — расхождений быть не должно |
| N3 | Путь к файлу в README не существует | Для каждой ссылки на файл — проверить `test -f` |
| N4 | Команда `go build ./...` падает | Запустить в терминале |
| N5 | Команда `go test -race ./...` находит race condition | Запустить в терминале |

---

## 5. Команды проверки

### Обязательные команды

```bash
# Проверить сборку проекта
cd /Users/sergeyluzhin/Documents/Golang/go-microservice-ai-optimization
go build ./...

# Проверить форматирование
gofmt -l .

# Запустить unit-тесты
go test ./...

# Проверить на race condition
go test -race ./...
```

### Дополнительные проверки

```bash
# Проверить синтаксис shell-команд в README
grep -oP '(?<=\`\`\`bash\n).*?(?=\`\`\`)' README.md | bash -n

# Проверить существование файлов, на которые есть ссылки в README
while read -r line; do
  filepath=$(echo "$line" | grep -oP '[a-zA-Z0-9_./-]+(?=`)')
  [ -n "$filepath" ] && [ ! -f "$filepath" ] && echo "NOT FOUND: $filepath"
done < <(grep '`' README.md | grep -v '```' | grep -v 'curl' | grep -v 'locust')
```

### Проверка объёма Go-кода (ориентир 200–300 строк)

```bash
# Подсчёт non-blank, non-comment строк в Go-исходниках (без тестов)
for f in cmd/server/main.go \
         internal/analysis/analysis.go \
         internal/analysis/synthetic.go \
         internal/engine/engine.go \
         internal/http/server.go \
         internal/http/metrics_request.go \
         internal/metrics/metrics.go \
         internal/redisclient/redisclient.go; do
  [ -f "$f" ] && echo "$f: $(grep -cvE '^\s*$|^\s*//' $f)"
done
```

### Проверка на секреты

```bash
# Проверить, что в README нет base64-строки пароля Redis
grep -c 'STRxck8wNmRZajEvZVJUaG5vbzZPWHVnWnVuTlFWRTE=' README.md && echo "SECRET FOUND" || echo "OK"
```

---

## 6. Ограничения, риски и блокеры

### Ограничения
- README — текстовый файл, не влияет на работоспособность сервиса.
- Проверка воспроизводимости ограничена проверкой синтаксиса команд и существованием файлов; фактический запуск Minikube/Docker не требуется на этом этапе.
- Объём Go-кода может превысить 300 строк — это не блокирующий фактор, а факт для фиксации.

### Риски
- **Риск:** Если `docs/state.md` будет изменён после этого плана, цифры в README могут не совпасть. **Митигация:** читать `docs/state.md` непосредственно перед написанием README.
- **Риск:** Форматирование Markdown может нарушиться при ручном редактировании. **Митигация:** использовать шаблон из шага 17.2 как основу.
- **Риск:** Пути к файлам в проекте могли измениться. **Митигация:** проверять каждое отношение `test -f`.

### Блокеры
- Нет критических блокеров. Если `docs/state.md` или `docs/plan.md` недоступны, запросить актуальные версии у главного агента.

---

## 7. Обновление документов после выполнения

После успешного выполнения этапа:

1. **`docs/plan.md`** — изменить статус этапа 17 с `pending` на `completed`.
2. **`docs/state.md`** — добавить checkpoint этапа 17:
   - Фактический объём Go-кода (число строк).
   - Статус всех проверок (PASS / FAIL / NOT_RUN).
   - Список изменённых файлов (только `README.md`).

---

## 8. Итоговый чек-лист

- [ ] Подсчитан объём Go-кода (non-blank, non-comment, без тестов)
- [ ] Написан `README.md` со всеми 10 секциями
- [ ] Секция «Фактические результаты» содержит цифры из `docs/state.md`
- [ ] Секретов в README нет (проверка grep)
- [ ] `go build ./...` проходит
- [ ] `gofmt -l .` не выдаёт файлов
- [ ] `go test ./...` проходит
- [ ] `go test -race ./...` проходит
- [ ] Все ссылки на файлы ведут к существующим файлам
- [ ] `bash -n` на shell-командах в README проходит
- [ ] `docs/plan.md` статус этапа 17 → `completed`
- [ ] `docs/state.md` обновлён checkpoint'ом этапа 17
