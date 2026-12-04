# SF-go-microservice-ai-optimization

## Описание

Высоконагруженный HTTP-сервис на Go для приёма метрик (timestamp, CPU, RPS) с аналитикой на основе rolling average и z-score. Сервис кеширует результат аналитики в Redis с коротким TTL. Все данные временные: Redis хранит не более 51 значения RPS (последнее значение плюс 50 предыдущих), persistence не требуется.

## Стек

- Go 1.27+ (module: `go-microservice-ai-optimization`)
- Redis (sliding window + кэш)
- Kubernetes / Minikube (Deployment, HPA, Ingress)
- Prometheus + Grafana (мониторинг, алерты)
- Locust (нагрузочное тестирование)

## API

| Метод | Путь | Описание |
|---|---|---|
| POST | `/metrics` | Принять метрику (JSON: `timestamp`, `cpu`, `rps`) |
| GET | `/analyze` | Текущий прогноз аналитики (с кэшем) |
| GET | `/metrics` | Prometheus metrics |
| GET | `/healthz` | Health check |

Пример запроса POST `/metrics`:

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
docker run --rm -d --name redis-local -p 6379:6379 redis:7-alpine

# 2. Запустить сервис
go run ./cmd/server

# Или собрать и запустить бинарник:
go build -o go-service ./cmd/server
./go-service

# 3. Остановка Redis
docker stop redis-local
```

Переменные окружения:

| Переменная | По умолчанию | Описание |
|---|---|---|
| `PORT` | `8080` | HTTP порт |
| `REDIS_ADDR` | `localhost:6379` | Адрес Redis |
| `REDIS_PASSWORD` | (пусто) | Пароль Redis |
| `CACHE_ENABLED` | `true` | Включить кэш GET /analyze |

## Проверки воспроизводимости

Перед развёртыванием убедиться, что все инструменты установлены:

```bash
kubectl version --client
minikube version
helm version
docker version
go version
python3 --version
```

После `minikube start` проверить кластер:

```bash
kubectl get nodes
kubectl get pods -n kube-system | grep -E 'ingress|metrics'
```

После `helm install` проверить поды:

```bash
kubectl get pods -n go-service
```

## Развёртывание в Minikube

Полная последовательность от чистого кластера до работающего сервиса. Нужен доступ к Docker Hub, `registry.k8s.io`, `quay.io` и Helm-репозиториям. Команды установки рассчитаны на новый кластер и должны выполняться в одном shell-сеансе.

Результат проверки на отдельном новом профиле — в [`docs/reproducibility-check.md`](docs/reproducibility-check.md).

### 1. Старт Minikube

```bash
export MINIKUBE_PROFILE="${MINIKUBE_PROFILE:-minikube}"
bash k8s/minikube-start.sh
kubectl config current-context
```

Скрипт запускает выбранный профиль Minikube с 2 CPU, 4 ГБ RAM, драйвером docker и аддонами `ingress` и `metrics-server`. Для отдельного стенда задайте другое имя `MINIKUBE_PROFILE` до запуска; Minikube переключит текущий контекст `kubectl` на этот профиль. Перед дальнейшими командами убедитесь, что вы работаете с нужным кластером.

### 2. Namespace

```bash
kubectl apply -f k8s/namespace.yaml
```

### 3. Установка Redis (Helm)

```bash
# Добавить репозиторий bitnami (если ещё не добавлен)
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

# Задать пароль Redis (сгенерировать новый или взять существующий — см. примечание ниже)
REDIS_PASSWORD=$(openssl rand -base64 18)

# Установить Redis в standalone-режиме
helm install redis bitnami/redis --version 28.3.17 \
  --set auth.password="$REDIS_PASSWORD" \
  --set architecture=standalone \
  --set master.persistence.enabled=false \
  --set-string 'master.extraFlags[0]=--maxmemory' \
  --set-string 'master.extraFlags[1]=64mb' \
  --set-string 'master.extraFlags[2]=--maxmemory-policy' \
  --set-string 'master.extraFlags[3]=volatile-lru' \
  -n go-service --create-namespace --wait --timeout 5m

# Проверить готовность
kubectl rollout status statefulset/redis-master -n go-service --timeout=300s
kubectl get pods -n go-service -l app.kubernetes.io/component=master
bash k8s/check-redis.sh "$REDIS_PASSWORD" go-service

# Создать Secret приложения с тем же паролем
kubectl create secret generic redis-secret -n go-service \
  --from-literal=redis-password="$REDIS_PASSWORD" \
  --dry-run=client -o yaml | kubectl apply -f -
```

> Примечание: пароль не фиксируется в документации. Фактический пароль текущего стенда можно получить из секрета Helm-релиза:
>
> ```bash
> kubectl get secret redis -n go-service -o jsonpath='{.data.redis-password}' | base64 -d
> ```
>
> Приложение получает пароль через созданный выше Secret `redis-secret`. Локальный файл `k8s/redis-secret.yaml` для развёртывания не требуется.
>
> Настройки вытеснения передаются в Helm и сохраняются при перезапуске pod'а. Проверка:
>
> ```bash
> kubectl exec -n go-service redis-master-0 -- redis-cli -a "$REDIS_PASSWORD" CONFIG GET maxmemory
> kubectl exec -n go-service redis-master-0 -- redis-cli -a "$REDIS_PASSWORD" CONFIG GET maxmemory-policy
> ```

### 4. Сборка и загрузка Docker-образа

```bash
export GO_SERVICE_IMAGE="${GO_SERVICE_IMAGE:-go-service:local}"
docker build -t "$GO_SERVICE_IMAGE" .
docker image inspect "$GO_SERVICE_IMAGE" --format '{{.Size}}'  # должно быть < 300 МБ
minikube -p "$MINIKUBE_PROFILE" image load "$GO_SERVICE_IMAGE"
```

### 5. Развёртывание приложения

```bash
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/deployment.yaml
kubectl set image deployment/go-service "go-service=$GO_SERVICE_IMAGE" -n go-service
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/hpa.yaml
kubectl apply -f k8s/ingress.yaml
```

### 6. Проверка Pods

```bash
kubectl get pods -n go-service
kubectl wait --for=condition=ready pod -l app=go-service -n go-service --timeout=120s
```

Должно быть 2 готовых реплики.

### 7. Установка Prometheus и Grafana (Helm)

```bash
# Prometheus
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo add grafana https://grafana.github.io/helm-charts
helm repo update
helm install prometheus prometheus-community/prometheus --version 31.0.2 \
  --values k8s/prometheus-values.yaml \
  -n go-service --wait --timeout 5m

# Grafana
helm install grafana grafana/grafana --version 10.5.15 \
  --values k8s/grafana-values.yaml \
  -n go-service --wait --timeout 5m
```

### 8. Импорт дашбордов Grafana

```bash
# Дождаться готовности Grafana
kubectl wait --for=condition=ready pod -l app.kubernetes.io/name=grafana -n go-service --timeout=120s

# Порт-форвард на Grafana
kubectl port-forward svc/grafana -n go-service 3000:80 &
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS http://localhost:3000/api/health

# Импорт дашборда RPS и задержки
python3 -c 'import json; d=json.load(open("k8s/grafana-dashboard-requests.json")); d["id"]=None; print(json.dumps({"dashboard":d,"overwrite":True}))' | curl -f -X POST http://admin:admin@localhost:3000/api/dashboards/db \
  -H "Content-Type: application/json" \
  -d @-

# Импорт дашборда аномалий
python3 -c 'import json; d=json.load(open("k8s/grafana-dashboard-analytics.json")); d["id"]=None; print(json.dumps({"dashboard":d,"overwrite":True}))' | curl -f -X POST http://admin:admin@localhost:3000/api/dashboards/db \
  -H "Content-Type: application/json" \
  -d @-
```

### 9. Доступ через Ingress

NGINX Ingress-controller слушает порт 80. На macOS с драйвером docker:

```bash
# Port-forward на ingress-nginx controller (для localhost)
kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80
```

Теперь приложение доступно на `http://localhost:8080` (через Ingress):

```bash
# Health check
curl -s http://localhost:8080/healthz

# POST метрики
curl -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-12-04T10:00:00Z","cpu":45.2,"rps":500}'

# GET аналитика
curl -s http://localhost:8080/analyze

# GET Prometheus metrics
curl -s http://localhost:8080/metrics
```

### 10. Нагрузочное тестирование

```bash
cd loadtest
pip install -r requirements.txt
locust -f locustfile_post_only.py --headless \
  --host http://localhost:8080 \
  --users 650 --spawn-rate 50 --run-time 6m --csv stage23_repeat
```

Результаты сохраняются в CSV в каталоге `loadtest/`. Исходные данные контрольного пятиминутного интервала Run A: строки с `Timestamp` 1796405336 и 1796405636 в `stage23_runA__stats_history.csv`; разница счётчиков `(159619 - 3945) / 300 = 518.91` успешных POST/с, число ошибок на обеих границах равно нулю.

## Мониторинг

Доступ к мониторингу из кластера Minikube:

| Сервис | Порт-форвард | URL |
|---|---|---|
| Prometheus | `kubectl port-forward svc/prometheus-server -n go-service 9090:80` | http://localhost:9090 |
| Grafana | `kubectl port-forward svc/grafana -n go-service 3000:80` | http://localhost:3000 |
| Ingress | `kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80` | http://localhost:8080 |
| Alertmanager | `kubectl port-forward svc/prometheus-alertmanager -n go-service 9093:9093` | http://localhost:9093 |

Пароль Grafana: `admin/admin` (указан в `k8s/grafana-values.yaml`).

Алерт Alertmanager: `HighAnomalyRate` — более 5 аномалий за минуту. На этапе 22 алерт не сработал из-за `scrape_interval=1m`; после исправления Helm values повторная проверка на отдельном стенде `ai-review` прошла: правило перешло в `firing`, алерт появился в Alertmanager.

Дашборды Grafana:

- `k8s/grafana-dashboard-requests.json` — RPS и задержка
- `k8s/grafana-dashboard-analytics.json` — аномалии в минуту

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

Интеграционные тесты Redis:

```bash
# 1. Запустить Redis в Docker
docker run --rm -d --name redis-test -p 6379:6379 redis:7-alpine

# 2. Запустить интеграционные тесты (требуют флага -tags redis)
go test -count=1 -tags redis ./internal/redisclient/... ./internal/http/...

# 3. Опционально — указать адрес
REDIS_ADDR=localhost:6379 go test -count=1 -tags redis ./internal/redisclient/... ./internal/http/...

# 4. С race-детектором
go test -count=1 -tags redis -race ./internal/redisclient/... ./internal/http/...

# 5. Остановка Redis
docker stop redis-test
```

Требования: Redis доступен на localhost:6379 (без пароля), Go 1.27+, Docker.
Тесты помечены build-тегом `redis` и не влияют на обычный `go test ./...`.

Нагрузочное тестирование (Locust):

```bash
cd loadtest
pip install -r requirements.txt
locust -f locustfile_post_only.py --headless --host http://localhost:8080 --users 650 --spawn-rate 50 --run-time 6m --csv stage23_repeat
```

Адрес `http://localhost:8080` — это Ingress через port-forward (см. этап развёртывания п. 9).

## Фактические результаты

Итоговые и подтверждённые измерения — этапы 22–24 плана доработки (`refactor-plan.md`); артефакты в `loadtest/stage22_*`, `loadtest/stage23_*`, `loadtest/stage24_*`. Сводка: `docs/final-report.md`.

### Цели нагрузочного тестирования (этап 23, трафик только через Ingress)

| Цель | Результат | Статус |
|---|---|---|
| ~500 успешных POST/с в течение 5 минут | Run A: 518.91 успешных POST/с за 300 с; пересчёт по `stage23_runA__stats_history.csv` | PASS |
| p95 < 50 мс под нагрузкой | Run A: p95 = 6 мс | PASS |
| ≥99% успешных запросов | Run A: 100.00%; Run B: 99.96% (вне устойчивого интервала) | PASS |
| Рост HPA минимум до 4 готовых реплик | HPA 2 → 4 → 5 реплик (этапы 22, 23) | PASS |
| ≥1 000 успешных POST/с за устойчивый интервал | Run B: 1116.00 успешных POST/с за интервал 145 с (`stage23_runB_stable_window.csv`) | PASS |
| Снижение p95 чтения ≥20% с кэшем | −14.29% (этап 24; этап 15 — −15.83%) | **FAIL — цель не достигнута** |

### Мониторинг и масштабирование (этап 22)

| Проверка | Результат | Статус |
|---|---|---|
| Prometheus собирает метрики каждой реплики, обе цели `up=1` | 2 реплики, оба `health=up` | PASS |
| Дашборды Grafana: RPS, p95, аномалии | `go-service-requests` (2 панели), `go-service-analytics` (1 панель), корректные PromQL | PASS |
| Алерт `HighAnomalyRate` (>5 аномалий за минуту) | Исправленная конфигурация проверена на `ai-review`: 8 аномалий, `firing` в Prometheus и `active` в Alertmanager | **PASS на отдельном стенде** |
| HPA: цель CPU 70%, min 2, max 5, метрика доступна | Подтверждено, `averageUtilization=70` | PASS |
| Автоматический рост реплик под нагрузкой | 2 → 5 реплик (800 users, ~480 POST/с, события `SuccessfulRescale`) | PASS |

### Сравнение кэша и профилирование (этап 24)

- Одно заполненное окно `window:metrics`, два локальных инстанса (:8082 кэш / :8083 без кэша), идентичная нагрузка 100 users × 120 с, только `GET /analyze`.
- Выборки 225 151 / 224 101 запросов, 0 ошибок; p95 = 6 мс (кэш) vs 7 мс (без кэша): **изменение p95 = −14.29%** (avg −5.29%, p99 −2.56%). Цель «≥20%» — не достигнута (см. таблицу выше).
- Redis: `maxmemory=64mb` / `volatile-lru` применены runtime-командой `CONFIG SET` (сбрасываются при рестарте pod'а).
- Новый CPU-профиль: 30 с под нагрузкой 156 RPS, 323 сэмпла; доминируют syscall I/O и планировщик, «очевидной проблемы» в Go-коде нет.

### Исторические цифры (этап 16, до исправления маршрутизации Ingress)

Прогон снят до исправления обработки ошибок Redis (этап 18) и маршрутизации Ingress (этап 19); как подтверждённый результат после доработок не используется. Хранится для истории: avg 1 010 POST/с (peak 1 030) за устойчивый интервал, p95 POST 20 мс, 236 495 POST с 0 ошибок, HPA 2 → 5 реплик. Артефакты: `loadtest/locust_stage16.log`, `loadtest/result_stats_16.csv`, `loadtest/_report_stage16.txt`.

## Структура кода

```
cmd/server/main.go            -- точка входа
internal/analysis/            -- rolling average + z-score
internal/engine/              -- goroutines, channels, Redis window
internal/http/                -- HTTP-маршрутизация, парсинг JSON
internal/metrics/             -- Prometheus counters и histogram
internal/redisclient/         -- Redis sliding window + кэш
k8s/                          -- Kubernetes YAML-манифесты
loadtest/                     -- сценарий Locust и артефакты тестов
```

Объём Go-кода: **630 строк** (исключая тесты, не считая `//`-комментариев и пустых строк). Ориентир задания — 200-300 строк; фактический объём превышает его, так как включает весь сервисный код: HTTP-сервер, аналитику, движок обработки, Prometheus-метрики и Redis-клиент.

## Ограничения

- **Цель «снижение p95 ≥20% с кэшем» не достигнута** (−14.29%, этап 24): при базовой задержке ~3 мс экономия одного Redis round-trip невелика; p95 квантуется в целые миллисекунды, доступ до стенда Redis — через port-forward.
- **Алерт `HighAnomalyRate`:** исправленная конфигурация проверена на отдельном и исходном стендах; в обоих правило перешло в `firing`, а алерт появился в Alertmanager.
- На существующем стенде настройки Redis ранее применялись через `CONFIG SET` и могут сброситься; новая инструкция установки передаёт их через Helm.
- В Run B этапа 23 зафиксированы 88×HTTP 502 при кратковременном scale-down HPA — до начала устойчивого интервала, на результат интервала не влияют.
- Контроль скорости через `sum()`-счётчики Prometheus непригоден для Run B (замена pod'ов + `scrape_interval=1m`); контроль — по секундным данным Locust и счётчику за устойчивый интервал.
- CPU-профиль этапа 15 признан непригодным и переснят в этапе 24.
- Ingress не маршрутизирует `/debug/pprof` — доступен только через прямой port-forward на Pod.
- Redis в Helm-чарт bitnami использует StatefulSet, а не Deployment — это корректно, но если нужен именно Deployment, требуется кастомный манифест.
- Пароль Redis в `k8s/redis-secret.yaml` — учебный; в продакшене использовать Kubernetes Secrets или external secret manager.
- Дашборды импортируются вручную через Grafana API — автоматизация через sidecar dashboards отключена в `grafana-values.yaml`.
- Port-forward на ingress-nginx-controller на macOS с драйвером `docker` может быть нестабильным при высокой нагрузке.

## Ссылки на артефакты

Итоговый отчёт: [`docs/final-report.md`](docs/final-report.md).

Этапы 22–24 (подтверждённые результаты):

- Итоги этапов: `loadtest/stage22_results.txt`, `loadtest/stage23_results.txt`, `loadtest/stage24_results.txt`
- Run A (~500 POST/с): `loadtest/stage23_runA_report.txt`, `loadtest/stage23_runA_locust.log`, `loadtest/stage23_runA_hpa_timeline.txt`
- Run B (≥1 000 POST/с): `loadtest/stage23_runB_report.txt`, `loadtest/stage23_runB_stable_window.csv`
- Проверка алерта: `loadtest/stage22_alert_test.txt`
- Сравнение кэша: `loadtest/stage24_results.txt`, `loadtest/stage24_cache_key_check.txt`

Этапы 14/16 (исторические, до исправления Ingress):

- `loadtest/locust_stage14_v3.log`, `loadtest/hpa_describe_stage14.txt`, `loadtest/deployment_stage14.txt`
- `loadtest/locust_stage16.log`, `loadtest/result_stats_16.csv`, `loadtest/_report_stage16.txt`
