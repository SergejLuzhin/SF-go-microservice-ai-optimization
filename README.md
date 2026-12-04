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
| `PORT` | `8080` | HTTP порт |
| `REDIS_ADDR` | `localhost:6379` | Адрес Redis |
| `REDIS_PASSWORD` | (пусто) | Пароль Redis |
| `CACHE_ENABLED` | `true` | Включить кэш GET /analyze |

## Развёртывание в Minikube

```bash
# 1. Старт Minikube
./k8s/minikube-start.sh

# 2. Создать namespace
kubectl apply -f k8s/namespace.yaml

# 3. Собрать Docker-образ
docker build -t go-service:local .

# 4. Загрузить образ в Minikube
minikube image load go-service:local

# 5. Развернуть Redis и приложение
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/redis-secret.yaml
kubectl apply -f k8s/deployment.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/hpa.yaml
kubectl apply -f k8s/ingress.yaml

# 6. Проверить pods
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
cmd/server/main.go            — точка входа
internal/analysis/            — rolling average + z-score
internal/engine/              — goroutines, channels, Redis window
internal/http/                — HTTP-маршрутизация, парсинг JSON
internal/metrics/             — Prometheus counters и histogram
internal/redisclient/         — Redis sliding window + кэш
k8s/                          — Kubernetes YAML-манифесты
loadtest/                     — сценарий Locust и артефакты тестов
```

Объём Go-кода: **630 строк** (исключая тесты, не считая `//`-комментариев и пустых строк). Ориентир задания — 200–300 строк; фактический объём превышает его, так как включает весь сервисный код: HTTP-сервер, аналитику, движок обработки, Prometheus-метрики и Redis-клиент.

## Примечания

- Данные временные: Redis хранит не более 51 значения RPS (последнее + 50 предыдущих).
- Ответ GET /analyze кэшируется в Redis с TTL 1 секунда.
- Секреты (пароли) не хранятся в репозитории в открытом виде; `k8s/redis-secret.yaml` содержит base64-заглушку.

## Ссылки на артефакты

- Лог нагрузочного теста: `loadtest/locust_stage16.log`
- Итоговая статистика: `loadtest/result_stats_16.csv`
- Таймлайн RPS: `loadtest/stats_history_16.csv`
- HPA events: `loadtest/hpa_describe_stage16.txt`
- Состояние Pod'ов: `loadtest/pods_stage16.txt`
- CPU после прогона: `loadtest/_cpu_after_stage16.txt`
- Агрегированный отчёт: `loadtest/_report_stage16.txt`
