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

Полная последовательность от чистого кластера до работающего сервиса.

### 1. Старт Minikube

```bash
./k8s/minikube-start.sh
```

Скрипт запускает Minikube с 2 CPU, 4 ГБ RAM, драйвером docker и аддонами `ingress` и `metrics-server`.

### 2. Namespace

```bash
kubectl apply -f k8s/namespace.yaml
```

### 3. Установка Redis (Helm)

```bash
# Добавить репозиторий bitnami (если ещё не добавлен)
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

# Установить Redis в standalone-режиме
helm install redis bitnami/redis \
  --set auth.password=Rck806dYj1/eRThnoo6OXugZunNQVE1 \
  -n go-service --create-namespace

# Проверить готовность
kubectl get pods -n go-service -l app.kubernetes.io/component=master
./k8s/check-redis.sh Rck806dYj1/eRThnoo6OXugZunNQVE1 go-service
```

> Примечание: пароль в `k8s/redis-secret.yaml` — заглушка для учебного проекта. В продакшене используйте секретный менеджер.

### 4. Сборка и загрузка Docker-образа

```bash
docker build -t go-service:local .
docker image inspect go-service:local --format '{{.Size}}'  # должно быть < 300 МБ
minikube image load go-service:local
```

### 5. Развёртывание приложения

```bash
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/redis-secret.yaml
kubectl apply -f k8s/deployment.yaml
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
helm install prometheus bitnami/prometheus \
  --values k8s/prometheus-values.yaml \
  -n go-service

# Grafana
helm install grafana bitnami/grafana \
  --values k8s/grafana-values.yaml \
  -n go-service
```

### 8. Импорт дашбордов Grafana

```bash
# Порт-форвард на Grafana
kubectl port-forward svc/grafana -n go-service 3000:80 &

# Дождаться готовности Grafana
kubectl wait --for=condition=ready pod -l app.kubernetes.io/name=grafana -n go-service --timeout=120s

# Импорт дашборда RPS и задержки
curl -X POST http://admin:admin@localhost:3000/api/dashboards/import \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-requests.json

# Импорт дашборда аномалий
curl -X POST http://admin:admin@localhost:3000/api/dashboards/import \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-analytics.json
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
locust -f locustfile.py \
  --host http://localhost:8080 \
  --users 1700 --spawn-rate 100 --run-time 4m
```

Результаты сохраняются в CSV в каталоге `loadtest/`.

## Мониторинг

Доступ к мониторингу из кластера Minikube:

| Сервис | Порт-форвард | URL |
|---|---|---|
| Prometheus | `kubectl port-forward svc/prometheus-server -n go-service 9090:80` | http://localhost:9090 |
| Grafana | `kubectl port-forward svc/grafana -n go-service 3000:80` | http://localhost:3000 |
| Ingress | `kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80` | http://localhost:8080 |
| Alertmanager | `kubectl port-forward svc/prometheus-alertmanager -n go-service 9093:9093` | http://localhost:9093 |

Пароль Grafana: `admin/admin` (указан в `k8s/grafana-values.yaml`).

Алерт Alertmanager: `HighAnomalyRate` — более 5 аномалий за минуту.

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
go test -tags redis ./internal/redisclient/...

# 3. Опционально — указать адрес
REDIS_ADDR=localhost:6379 go test -tags redis ./internal/redisclient/...

# 4. С race-детектором
go test -tags redis -race ./internal/redisclient/...

# 5. Остановка Redis
docker stop redis-test
```

Требования: Redis доступен на localhost:6379 (без пароля), Go 1.27+, Docker.
Тесты помечены build-тегом `redis` и не влияют на обычный `go test ./...`.

Нагрузочное тестирование (Locust):

```bash
cd loadtest
pip install -r requirements.txt
locust -f locustfile.py --host http://localhost:8080 --users 1700 --spawn-rate 100 --run-time 4m
```

Адрес `http://localhost:8080` — это Ingress через port-forward (см. этап развёртывания п. 9).

## Фактические результаты (этап 16)

> Ниже указаны фактические цифры прогона >= 1 000 RPS, а не целевые показатели.

- **RPS (POST /metrics):** avg 1 010, peak 1 030 (цель >= 1 000 — выполнена)
- **p95 задержка POST:** 20 мс
- **p99 задержка POST:** 64 мс
- **p95 задержка GET /analyze:** 16 мс
- **p99 задержка GET /analyze:** 46 мс
- **Доля успешных POST:** 100% (236 495 POST, 0 ошибок)
- **Всего запросов:** 315 105 (236 495 POST + 78 610 GET)
- **Реплики HPA:** 2 -> 5
- **Счётчик аномалий Prometheus:** 10
- **CPU HPA (после прогона):** 119% / 70% (max replicas reached)
- **Длительность прогона:** 4 минуты (разгон ~17 сек + 3 мин устойчивого)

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

- Ingress не маршрутизирует `/debug/pprof` — доступен только через прямой port-forward на Pod.
- Redis в Helm-чарт bitnami использует StatefulSet, а не Deployment — это корректно, но если нужен именно Deployment, требуется кастомный манифест.
- Пароль Redis в `redis-secret.yaml` — заглушка; в продакшене использовать Kubernetes Secrets или external secret manager.
- Дашборды импортируются вручную через Grafana API — автоматизация через sidecar dashboards отключена в `grafana-values.yaml`.
- Port-forward на ingress-nginx-controller на macOS с драйвером `docker` может быть нестабильным при высокой нагрузке.

## Ссылки на артефакты

- Лог нагрузочного теста: `loadtest/locust_stage16.log`
- Итоговая статистика: `loadtest/result_stats_16.csv`
- Таймлайн RPS: `loadtest/stats_history_16.csv`
- HPA events: `loadtest/hpa_describe_stage16.txt`
- Состояние Pod'ов: `loadtest/pods_stage16.txt`
- CPU после прогона: `loadtest/_cpu_after_stage16.txt`
- Агрегированный отчёт: `loadtest/_report_stage16.txt`
