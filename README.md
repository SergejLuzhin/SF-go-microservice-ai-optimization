# Go Microservice: анализ и оптимизация нагрузки

Это учебный сервис для наблюдения за нагрузкой другого приложения или системы. Внешний клиент регулярно отправляет ему измерения: время, загрузку CPU и количество запросов в секунду (RPS). Сервис сохраняет последние значения RPS, оценивает привычный уровень нагрузки и показывает, насколько новое измерение от него отличается.

Например, если клиент долго передаёт значения около 100 RPS, а затем присылает 500 RPS, сервис может отметить такой скачок как аномалию. Через API можно получить среднее предыдущих значений — простой ориентир ожидаемой нагрузки — и признак аномалии последнего события. Метрики и дашборды помогают наблюдать за частотой запросов, задержками и обнаруженными отклонениями.

Главная особенность проекта — **статистическая аналитика вместо полноценной ИИ-модели**: для оценки ожидаемой нагрузки используется скользящее среднее, а для обнаружения отклонений — z-score. Это демонстрация подхода к анализу потоковых данных, а не самообучающаяся система или точный прогноз будущего.

Сервис не измеряет нагрузку внешнего приложения самостоятельно: данные должен отправлять клиент. Аналитика и обнаружение аномалий работают по переданному полю `rps`; CPU и время проверяются как часть события, но в расчёт не входят. Масштабирование реплик в Kubernetes выполняется отдельно, стандартным HPA по фактической загрузке CPU самого сервиса.

Сервис можно запустить локально или развернуть в Minikube вместе с Redis, Prometheus, Grafana и автоматическим масштабированием Kubernetes.

## Оглавление

- [Как работает сервис](#как-работает-сервис)
- [Требования](#требования)
- [Локальный запуск](#локальный-запуск)
- [API и примеры запросов](#api-и-примеры-запросов)
- [Развёртывание в Minikube](#развёртывание-в-minikube)
- [Мониторинг и масштабирование](#мониторинг-и-масштабирование)
- [Проверка системы](#проверка-системы)
- [Структура проекта](#структура-проекта)

## Как работает сервис

```mermaid
flowchart LR
    Client["Клиент"] -->|"Отправляет метрики<br/>и получает анализ"| Service["Go-сервис<br/>прогноз и аномалии"]
    Service <-->|"Окно и кэш"| Redis[("Redis")]
    Service -->|"Метрики"| Monitoring["Prometheus<br/>и Grafana"]
    Monitoring -->|"Оповещения"| Alerts["Alertmanager"]
```

В Kubernetes клиент обращается к сервису через Ingress, а HPA отдельно управляет числом реплик по загрузке CPU. При локальном запуске клиент подключается напрямую.

1. Клиент отправляет событие с временной меткой, загрузкой CPU и значением RPS в `POST /metrics`.
2. HTTP-обработчик передаёт событие через канал в goroutine обработки. Redis хранит общее для реплик скользящее окно: последнее значение RPS и до 50 предыдущих.
3. Прогноз рассчитывается как среднее предыдущих значений RPS. Аномалией считается отклонение текущего значения от среднего более чем на два стандартных отклонения. Пока не накоплено 50 предыдущих событий, результат помечается как прогрев.
4. `GET /analyze` возвращает последний результат. Для ускорения повторного чтения ответ кэшируется в Redis на одну секунду, поэтому он может ненадолго отставать от новых событий.
5. Prometheus собирает метрики каждой реплики; Grafana отображает частоту запросов, задержку и аномалии. Kubernetes HPA масштабирует приложение по загрузке CPU.

Анализ ведётся по полю `rps`; `cpu` и `timestamp` принимаются и проверяются как часть события. Данные в Redis временные и могут быть потеряны при его перезапуске.

## Требования

- Go версии, указанной в [`go.mod`](go.mod), или совместимый установленный Go toolchain.
- Docker и работающий Docker daemon.
- Для Kubernetes: Minikube, `kubectl`, Helm, `openssl`, Python 3 и `curl`.
- Для нагрузочного теста: Python 3 и `pip`.
- Доступ к Docker Hub, `registry.k8s.io`, `quay.io`, репозиториям Helm и Go-зависимостям. Автономная установка без сети не предусмотрена.

Команды ниже выполняются из корня проекта. Порты `6379`, `8080`, `3000`, `9090` и `9093` должны быть свободны при использовании соответствующих примеров.

## Локальный запуск

### 1. Запустите Redis

```bash
docker run --rm -d --name redis-local -p 6379:6379 redis:7-alpine
```

### 2. Запустите сервис

В отдельном терминале:

```bash
go run ./cmd/server
```

Либо соберите бинарник командой `go build -o go-service ./cmd/server` и запустите `./go-service`. По умолчанию сервер доступен на `http://localhost:8080`. Для быстрой проверки и отправки событий используйте примеры из раздела [API](#api-и-примеры-запросов).

Чтобы остановить сервис, нажмите `Ctrl+C` в его терминале. Затем остановите созданный контейнер Redis:

```bash
docker stop redis-local
```

### Настройки

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `PORT` | `8080` | Порт HTTP-сервера |
| `REDIS_ADDR` | `localhost:6379` | Адрес Redis |
| `REDIS_PASSWORD` | пусто | Пароль Redis |
| `CACHE_ENABLED` | `true` | При значении `false` отключает кэш `GET /analyze` |

Например, для локального запуска без кэша:

```bash
CACHE_ENABLED=false go run ./cmd/server
```

## API и примеры запросов

| Метод | Путь | Назначение |
|---|---|---|
| `POST` | `/metrics` | Принять событие |
| `GET` | `/analyze` | Получить результат анализа последнего события |
| `GET` | `/metrics` | Получить метрики Prometheus |
| `GET` | `/healthz` | Проверить, отвечает ли приложение |

### Проверка доступности

```bash
curl -fsS http://localhost:8080/healthz
```

Ответ: `{"status":"ok"}`. Эта проверка подтверждает ответ приложения, но сама по себе не проверяет доступность Redis.

### Отправка события

```bash
curl -fsS -X POST http://localhost:8080/metrics \
  -H 'Content-Type: application/json' \
  -d "{\"timestamp\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"cpu\":45.2,\"rps\":500}"
```

Все поля обязательны: `timestamp` — строка RFC 3339, `cpu` — число от 0 до 100, `rps` — неотрицательное число. Успешный ответ:

```json
{"accepted":true,"anomaly":false}
```

Некорректное событие возвращает `400`, недоступность Redis или ошибка записи — `503`.

### Получение аналитики

```bash
curl -fsS http://localhost:8080/analyze
```

Пример ответа после первого события:

```json
{"prediction":0.000000,"isAnomaly":false,"windowSize":0,"isWarmup":true}
```

`prediction` — среднее предыдущих значений RPS, `isAnomaly` — признак аномалии последнего события, `windowSize` — число предыдущих значений, `isWarmup` — признак неполного окна. До первого события возвращается `404`; при недоступности Redis — `503`.

Метрики Prometheus доступны командой:

```bash
curl -fsS http://localhost:8080/metrics
```

## Развёртывание в Minikube

Инструкция рассчитана на **новый кластер**. Выполняйте команды в одном shell-сеансе: переменные `MINIKUBE_PROFILE`, `REDIS_PASSWORD` и `GO_SERVICE_IMAGE` используются на последующих шагах. При выборе существующего профиля сначала убедитесь, что изменения в нём допустимы.

### 1. Запустите кластер

```bash
export MINIKUBE_PROFILE="${MINIKUBE_PROFILE:-minikube}"
bash k8s/minikube-start.sh
kubectl config current-context
kubectl apply -f k8s/namespace.yaml
```

Скрипт запускает профиль с драйвером Docker, 2 CPU и 4 ГБ RAM, а также включает Ingress и Metrics Server. Чтобы использовать отдельный профиль, задайте `MINIKUBE_PROFILE` до запуска. Minikube переключает текущий контекст `kubectl`; проверьте его перед продолжением.

### 2. Установите Redis

```bash
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

REDIS_PASSWORD=$(openssl rand -base64 18)
helm install redis bitnami/redis --version 28.3.17 \
  --set auth.password="$REDIS_PASSWORD" \
  --set architecture=standalone \
  --set master.persistence.enabled=false \
  --set-string 'master.extraFlags[0]=--maxmemory' \
  --set-string 'master.extraFlags[1]=64mb' \
  --set-string 'master.extraFlags[2]=--maxmemory-policy' \
  --set-string 'master.extraFlags[3]=volatile-lru' \
  -n go-service --create-namespace --wait --timeout 5m

kubectl rollout status statefulset/redis-master -n go-service --timeout=300s
bash k8s/check-redis.sh "$REDIS_PASSWORD" go-service

kubectl create secret generic redis-secret -n go-service \
  --from-literal=redis-password="$REDIS_PASSWORD" \
  --dry-run=client -o yaml | kubectl apply -f -
```

Redis разворачивается в standalone-режиме без постоянного тома. Если пароль понадобится в новом shell-сеансе, его можно получить из Secret Helm-релиза:

```bash
REDIS_PASSWORD=$(kubectl get secret redis -n go-service -o jsonpath='{.data.redis-password}' | base64 -d)
```

### 3. Соберите образ и разверните приложение

```bash
export GO_SERVICE_IMAGE="${GO_SERVICE_IMAGE:-go-service:local}"
docker build -t "$GO_SERVICE_IMAGE" .
docker image inspect "$GO_SERVICE_IMAGE" --format '{{.Size}}'
minikube -p "$MINIKUBE_PROFILE" image load "$GO_SERVICE_IMAGE"

kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/deployment.yaml
kubectl set image deployment/go-service "go-service=$GO_SERVICE_IMAGE" -n go-service
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/hpa.yaml
kubectl apply -f k8s/ingress.yaml
kubectl rollout status deployment/go-service -n go-service --timeout=180s
kubectl get pods,hpa -n go-service
```

Ожидаются две готовые реплики приложения. HPA использует CPU с целью 70% и допускает от двух до пяти реплик.

### 4. Установите мониторинг

```bash
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo add grafana https://grafana.github.io/helm-charts
helm repo update

helm install prometheus prometheus-community/prometheus --version 31.0.2 \
  --values k8s/prometheus-values.yaml -n go-service --wait --timeout 5m
helm install grafana grafana/grafana --version 10.5.15 \
  --values k8s/grafana-values.yaml -n go-service --wait --timeout 5m
```

### 5. Импортируйте дашборды

```bash
kubectl wait --for=condition=ready pod -l app.kubernetes.io/name=grafana -n go-service --timeout=120s
kubectl port-forward svc/grafana -n go-service 3000:80 &
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS http://localhost:3000/api/health

python3 -c 'import json; d=json.load(open("k8s/grafana-dashboard-requests.json")); d["id"]=None; print(json.dumps({"dashboard":d,"overwrite":True}))' | \
  curl -fsS -X POST http://admin:admin@localhost:3000/api/dashboards/db -H 'Content-Type: application/json' -d @-
python3 -c 'import json; d=json.load(open("k8s/grafana-dashboard-analytics.json")); d["id"]=None; print(json.dumps({"dashboard":d,"overwrite":True}))' | \
  curl -fsS -X POST http://admin:admin@localhost:3000/api/dashboards/db -H 'Content-Type: application/json' -d @-
```

Откройте Grafana по адресу `http://localhost:3000`; учётные данные учебного стенда — `admin` / `admin`.

### 6. Откройте доступ к API

В отдельном терминале запустите проброс порта на Ingress:

```bash
kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80
```

Теперь примеры из раздела [API](#api-и-примеры-запросов) работают через Ingress по адресу `http://localhost:8080`. Чтобы завершить проброс, нажмите `Ctrl+C` в его терминале.

## Мониторинг и масштабирование

| Компонент | Доступ |
|---|---|
| Grafana | `kubectl port-forward svc/grafana -n go-service 3000:80`, затем `http://localhost:3000` |
| Prometheus | `kubectl port-forward svc/prometheus-server -n go-service 9090:80`, затем `http://localhost:9090` |
| Alertmanager | `kubectl port-forward svc/prometheus-alertmanager -n go-service 9093:9093`, затем `http://localhost:9093` |

В Grafana доступны дашборды **Requests** и **Analytics**. Prometheus собирает счётчики принятых событий и аномалий, а также гистограмму длительности POST-запросов. Правило `HighAnomalyRate` срабатывает при более чем пяти обнаруженных аномалиях за минуту.

Проверить реплики и работу HPA:

```bash
kubectl get deployment,pods,hpa -n go-service
kubectl top pods -n go-service
```

При отсутствии нагрузки рост числа реплик не ожидается. Доступность CPU-метрик может появиться с задержкой после запуска Metrics Server.

## Проверка системы

### Автоматические тесты

```bash
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
gofmt -l .
```

Для интеграционных тестов нужен отдельный Redis без пароля. Не запускайте эти тесты на Redis с нужными данными:

```bash
docker run --rm -d --name redis-test -p 16379:6379 redis:7-alpine
REDIS_ADDR=localhost:16379 go test -count=1 -tags redis ./internal/redisclient/... ./internal/http/...
REDIS_ADDR=localhost:16379 go test -count=1 -race -tags redis ./internal/redisclient/... ./internal/http/...
docker stop redis-test
```

### Нагрузочный тест

Запустите приложение через Ingress, как описано выше, и оставьте проброс порта работающим. Затем в отдельном терминале:

```bash
cd loadtest
python3 -m pip install -r requirements.txt
locust -f locustfile_post_only.py --headless \
  --host http://localhost:8080 \
  --users 650 --spawn-rate 50 --run-time 6m --csv load-result
```

Сценарий отправляет только `POST /metrics`; результаты сохраняются в CSV в каталоге `loadtest/`. Число пользователей не равно числу запросов в секунду: фактические RPS, ошибки и задержки нужно смотреть в результатах Locust. Во время прогона состояние масштабирования можно наблюдать командой `kubectl get hpa,pods -n go-service -w`.

## Структура проекта

```text
cmd/server/          Точка входа и запуск HTTP-сервера
internal/analysis/   Скользящее среднее и обнаружение аномалий
internal/engine/     Обработка событий через goroutine и канал
internal/http/       HTTP-маршруты и проверка входных данных
internal/metrics/    Метрики Prometheus
internal/redisclient/ Окно событий и кэш в Redis
k8s/                 Манифесты и настройки развёртывания
loadtest/            Сценарии нагрузочного тестирования
```
