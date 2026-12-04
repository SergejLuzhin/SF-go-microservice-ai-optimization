# Этап 09 — Deployment, Service, ConfigMap и Ingress приложения

**Статус:** pending
**Предшествующие этапы:** 01–08 (все completed)
**Зависимые этапы:** 10 (HPA на CPU)

---

## 1. Цель и границы этапа

**Цель:** Развернуть Go-сервис в кластере Minikube namespace `go-service` с двумя репликами, подключить Redis через ClusterIP Service, настроить ConfigMap для переменных окружения, HTTP readinessProbe и NGINX Ingress для внешнего доступа ко всем эндпоинтам (`/healthz`, `/metrics`, `/analyze`).

**Границы этапа:**
- Создаются только YAML-манифесты в `k8s/`: `configmap.yaml`, `deployment.yaml`, `service.yaml`, `ingress.yaml`.
- Go-код **не изменяется**.
- Существующие манифесты `k8s/namespace.yaml` и манифест/Secret `redis-secret` **не изменяются**.
- Helm-чарт Redis **не переставляется**.
- HPA (этап 10) создаётся позже.
- Prometheus, Grafana, Alertmanager (этап 11+) — вне границ.

---

## 2. Связанные исходные файлы, пакеты и зависимости

### Go-сервис (только для справки, не изменяется)

| Файл | Роль |
|---|---|
| `cmd/server/main.go` | Точка входа. Читает ENV: `PORT` (default `8080`), `REDIS_ADDR`, `REDIS_PASSWORD`, `CACHE_ENABLED` |
| `internal/http/server.go` | Роуты: `GET /healthz` (200), `POST /metrics` (приём событий), `GET /metrics` (promhttp), `GET /analyze` (аналитика) |
| `internal/redisclient/redisclient.go` | Клиент Redis. `NewRedisClient(addr, password, "metrics")` → ключ `window:metrics`. Интерфейс `WindowStore` |
| `internal/engine/engine.go` | Event-loop через буферизованный channel `eventsCh`. `ProcessEvent(rps, resp)` |
| `internal/metrics/metrics.go` | Prometheus collector: counters + histogram |
| `Dockerfile` | Multi-stage build, GOARCH=amd64, бинарник `/go-service`, `EXPOSE 8080` |
| `go.mod` | go 1.27.4, `prometheus/client_golang v1.25.0`, `redis/go-redis/v9 v9.24.1` |

### Существовавшая инфраструктура Minikube

| Ресурс | Имя | Порт | Примечание |
|---|---|---|---|
| Namespace | `go-service` | — | `k8s/namespace.yaml` |
| StatefulSet Redis | `redis-master` | 6379 | bitnami/redis 28.3.17, standalone |
| Service Redis | `redis-master` | 6379 | ClusterIP, стандартный для bitnami |
| Secret Redis | `redis-secret` | — | Ключ: `redis-password` |
| Ingress Controller | nginx | — | Аддон включён |
| Metrics Server | — | — | Аддон включён |

### Docker-образ

- Тег: `go-service:local`
- Архитектура: amd64 (совпадает с Minikube)
- Подгружается через `minikube image load go-service:local`

---

## 3. Создаваемые манифесты

### 3.1. `k8s/configmap.yaml` — ConfigMap для переменных окружения

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: go-service-config
  namespace: go-service
data:
  REDIS_ADDR: "redis-master.go-service.svc.cluster.local:6379"
  PORT: "8080"
  CACHE_ENABLED: "true"
```

- `REDIS_ADDR` — полное DNS-имя сервиса Redis в кластере.
- `PORT` — порт HTTP-сервера, совпадает с `EXPOSE` в Dockerfile.
- `CACHE_ENABLED` — включает кэш `/analyze`, по умолчанию `true`.

### 3.2. `k8s/deployment.yaml` — Deployment Go-сервиса

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: go-service
  namespace: go-service
spec:
  replicas: 2
  selector:
    matchLabels:
      app: go-service
  template:
    metadata:
      labels:
        app: go-service
    spec:
      containers:
        - name: go-service
          image: go-service:local
          imagePullPolicy: Never
          ports:
            - containerPort: 8080
          env:
            - name: REDIS_ADDR
              valueFrom:
                configMapKeyRef:
                  name: go-service-config
                  key: REDIS_ADDR
            - name: REDIS_PASSWORD
              valueFrom:
                secretKeyRef:
                  name: redis-secret
                  key: redis-password
            - name: PORT
              valueFrom:
                configMapKeyRef:
                  name: go-service-config
                  key: PORT
            - name: CACHE_ENABLED
              valueFrom:
                configMapKeyRef:
                  name: go-service-config
                  key: CACHE_ENABLED
          readinessProbe:
            httpGet:
              path: /healthz
              port: 8080
            initialDelaySeconds: 5
            periodSeconds: 5
            failureThreshold: 3
          resources:
            requests:
              cpu: 50m
```

**Ключевые решения:**

| Параметр | Значение | Обоснование |
|---|---|---|
| `replicas` | 2 | По требованию этапа; HPA (этап 10) минимизирует до 2 |
| `imagePullPolicy` | `Never` | Локальный образ в Minikube; `Always` вызовет ImagePullError |
| `containerPort` | 8080 | Совпадает с Dockerfile `EXPOSE 8080` и дефолтным `PORT` |
| `readinessProbe.httpGet.port` | 8080 | Порт контейнера, а не Service |
| `resources.requests.cpu` | 50m | Требуется для HPA (этап 10); HPA считает % относительно этого значения |
| `REDIS_ADDR` | через ConfigMap | Полное FQDN: `redis-master.go-service.svc.cluster.local:6379` |
| `REDIS_PASSWORD` | через Secret | Ключ `redis-password` из `redis-secret` |
| `initialDelaySeconds` | 5 | Даём контейнеру время на инициализацию Redis |
| `periodSeconds` | 5 | Достаточно частый опрос без перегрузки |
| `failureThreshold` | 3 | ~15 секунд до статуса NotReady |

### 3.3. `k8s/service.yaml` — ClusterIP Service

```yaml
apiVersion: v1
kind: Service
metadata:
  name: go-service
  namespace: go-service
spec:
  type: ClusterIP
  selector:
    app: go-service
  ports:
    - port: 80
      targetPort: 8080
      protocol: TCP
```

**Важно:** `port: 80` → `targetPort: 8080`. Service-порт 80 удобен для Ingress, targetPort указывает на реальный порт контейнера.

### 3.4. `k8s/ingress.yaml` — NGINX Ingress

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: go-service-ingress
  namespace: go-service
  annotations:
    nginx.ingress.kubernetes.io/rewrite-target: /
spec:
  ingressClassName: nginx
  rules:
    - http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: go-service
                port:
                  number: 80
```

**Почему `path: /` с `pathType: Prefix`:**
- Покрытие `/healthz`, `/metrics`, `/analyze` одним правилом.
- `rewrite-target: /` убирает необходимость сложного path-matching для префиксных путей.
- Ingress перенаправляет весь трафик на Service `go-service:80`, который балансирует на Pod-ы 8080.

**Альтернатива (отдельные пути) — не используется:**
Можно было бы определить три отдельных path-правила (`/healthz`, `/metrics`, `/analyze`), но это избыточно при префиксном совпадении и усложняет манифест.

---

## 4. Пошаговые действия

### Действие 1: Подготовка и проверка кластера

1. Убедиться, что Minikube запущен:
   ```bash
   minikube status
   ```
2. Проверить, что namespace `go-service` существует:
   ```bash
   kubectl get ns go-service
   ```
3. Проверить, что Redis готов:
   ```bash
   kubectl get pods -n go-service -l app.kubernetes.io/name=redis
   ```
4. Загрузить Docker-образ в Minikube:
   ```bash
   minikube image load go-service:local
   ```

**Риск:** Если `minikube image load` не находит образ, убедиться, что Docker-демон и minikube используют один и тот же Docker context:
```bash
minikube docker-env
eval $(minikube docker-env)
docker images go-service:local
```

### Действие 2: Создание манифестов

Создать четыре YAML-файла в `k8s/`:
- `k8s/configmap.yaml`
- `k8s/deployment.yaml`
- `k8s/service.yaml`
- `k8s/ingress.yaml`

**Проверка:** Убедиться, что namespace `go-service` указан во всех манифестах.

### Действие 3: Валидация манифестов (dry-run)

```bash
kubectl apply --dry-run=server -f k8s/configmap.yaml -f k8s/deployment.yaml -f k8s/service.yaml -f k8s/ingress.yaml -n go-service
```

**Ожидаемый результат:** `clusterrole.rbac.authorization.k8s.io "..." not found` — **нет ошибок**; вывод подтверждает, что манифесты валидны для сервера.

**Негативный сценарий:** Если ошибка — исправить перед применением. Распространённые ошибки:
- Опечатка в `ingressClassName` (должно быть `nginx`, а не `ingress`)
- Несоответствие портов (`port` Service ≠ `number` в Ingress backend)
- Неверное имя Secret

### Действие 4: Применение манифестов

```bash
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/deployment.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/ingress.yaml
```

### Действие 5: Ожидание готовности реплик

```bash
kubectl rollout status deployment/go-service -n go-service --timeout=120s
```

**Ожидаемый результат:** `deployment "go-service" successfully rolled out` за ≤ 120 секунд.

### Действие 6: Проверка состояния подов

```bash
kubectl get pods -n go-service -l app=go-service -o wide
```

**Ожидаемый результат:** 2 реплики со статусом `Running` и `READY 1/1`.

### Действие 7: Проверка readinessProbe

```bash
kubectl get pods -n go-service -l app=go-service -o jsonpath='{range .items[*]}{.metadata.name}: Ready={.status.conditions[?(@.type=="Ready")].status}{"\n"}{end}'
```

**Ожидаемый результат:** `Ready=True` для обеих реплик.

### Действие 8: Проверка Ingress

```bash
kubectl get ingress -n go-service
```

**Ожидаемый результат:** Ingress `go-service-ingress` с адресом (IP Minikube).

### Действие 9: Проверка эндпоинтов через Ingress

Получить IP Ingress:
```bash
INGRESS_IP=$(minikube ip)
```

9a. **GET /healthz:**
```bash
curl -s -o /dev/null -w "%{http_code}" http://$INGRESS_IP/healthz
```
Ожидаемо: `200`.

9b. **POST /metrics (приём события):**
```bash
curl -s -X POST http://$INGRESS_IP/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-01-01T00:00:00Z","CPU":45.5,"RPS":100}'
```
Ожидаемо: `200`, тело `{"accepted":true,"anomaly":false}`.

9c. **GET /metrics (Prometheus):**
```bash
curl -s http://$INGRESS_IP/metrics | head -5
```
Ожидаемо: строки в формате Prometheus (начинаются с `# HELP`, `# TYPE`, `go_`).

9d. **GET /analyze (аналитика):**
```bash
curl -s http://$INGRESS_IP/analyze
```
Ожидаемо: `200`, JSON с полями `prediction`, `isAnomaly`, `windowSize`, `isWarmup`.

**Негативный сценарий:** Если GET /analyze возвращает `404 {"error":"no data"}` — это нормально до первого POST /metrics. После POST должен вернуть 200 с аналитикой.

### Действие 10: Проверка связности с Redis

```bash
kubectl exec -n go-service deploy/go-service -- sh -c 'echo ping | redis-cli -a "$(redis-cli --no-auth-warning -h redis-master -p 6379 PING 2>/dev/null)" -h redis-master -p 6379 PING 2>/dev/null || true'
```

Более простой способ:
```bash
kubectl logs -n go-service deploy/go-service --tail=10
```

**Ожидаемый результат:** Нет ошибок `Redis connection failed` в логах.

### Действие 11: Проверка Service

```bash
kubectl get svc -n go-service go-service
```

Ожидаемо: ClusterIP, порт `80:3xxxx/TCP`, selector `app=go-service`.

---

## 5. Критерии приёмки и тест-кейсы

| # | Критерий | Команда | Ожидаемый результат | Статус |
|---|---|---|---|---|
| C1 | `kubectl apply --dry-run=server` без ошибок | `kubectl apply --dry-run=server -f k8s/*.yaml -n go-service` | Выход без ошибок валидации | |
| C2 | 2 реплики Deployment Ready/Running | `kubectl get pods -n go-service -l app=go-service` | 2 строки, STATUS=Running, READY=1/1 | |
| C3 | POST /metrics через Ingress → 200 | `curl -s -o /dev/null -w "%{http_code}" -X POST http://<IP>/metrics -d '...'` | HTTP 200 | |
| C4 | GET /analyze через Ingress → 200 (после POST) | `curl -s -o /dev/null -w "%{http_code}" http://<IP>/analyze` | HTTP 200 | |
| C5 | GET /metrics через Ingress → Prometheus формат | `curl -s http://<IP>/metrics` | Строки с `# HELP`, `# TYPE`, `go_`, `http_`, `post_` | |
| C6 | readinessProbe: Pod Ready только после /healthz 200 | `kubectl get pods -n go-service -l app=go-service` | READY=1/1, без CrashLoopBackOff | |

### Негативные сценарии

| # | Сценарий | Ожидаемое поведение |
|---|---|---|
| N1 | Redis недоступен | Pod не запускается (CrashLoopBackOff из-за `log.Fatalf` в main.go при failed ping) |
| N2 | imagePullPolicy: Always для local-образа | ImagePullError в логах Pod |
| N3 | targetPort ≠ 8080 | 502 Bad Gateway от Ingress при запросе |
| N4 | Порт Service ≠ port в Ingress backend | 502 Bad Gateway или DNS-resolve fail |
| N5 | Запрос GET на /metrics (конфликт с POST) | Prometheus handler обрабатывает GET, POST — обработчик `HandlePostMetrics`. Go 1.22+ `mux.HandleFunc` с методом в пути корректно разделяет. GET `/metrics` → promhttp, POST `/metrics` → обработчик событий |

---

## 6. Команды проверки

### Форматирование
```bash
# Нет Go-кода для форматирования — создаются только YAML-манифесты
```

### Сборка Go (проверка, что Go-код не сломан)
```bash
go build ./...
go test ./...
go test -race ./...
```

### Валидация K8s
```bash
kubectl apply --dry-run=server -f k8s/configmap.yaml -f k8s/deployment.yaml -f k8s/service.yaml -f k8s/ingress.yaml -n go-service
```

### Применение
```bash
kubectl apply -f k8s/configmap.yaml -f k8s/deployment.yaml -f k8s/service.yaml -f k8s/ingress.yaml -n go-service
```

### Проверка ресурсов
```bash
kubectl get all -n go-service -l app=go-service
kubectl get ingress -n go-service
kubectl get svc -n go-service
kubectl get configmap -n go-service go-service-config
```

### Проверка подов
```bash
kubectl get pods -n go-service -l app=go-service -o wide
kubectl rollout status deployment/go-service -n go-service --timeout=120s
kubectl logs -n go-service deploy/go-service --tail=20
```

### Проверка через Ingress
```bash
INGRESS_IP=$(minikube ip)
curl -s -w "\nHTTP %{http_code}\n" http://$INGRESS_IP/healthz
curl -s -w "\nHTTP %{http_code}\n" -X POST http://$INGRESS_IP/metrics -H "Content-Type: application/json" -d '{"timestamp":"2026-01-01T00:00:00Z","CPU":45.5,"RPS":100}'
curl -s -w "\nHTTP %{http_code}\n" http://$INGRESS_IP/analyze
curl -s -w "\nHTTP %{http_code}\n" http://$INGRESS_IP/metrics | head -10
```

---

## 7. Ограничения, риски и блокеры

### Риски

| Риск | Вероятность | Митигация |
|---|---|---|
| `minikube image load` не находит образ | Средняя | Проверить `docker images go-service:local` и context через `minikube docker-env` |
| Redis Secret `redis-secret` не существует или ключ `redis-password` неверен | Низкая | Проверить `kubectl get secret redis-secret -n go-service -o jsonpath='{.data.redis-password}'` перед применением |
| Ingress Controller не готов | Низкая | `kubectl get pods -n ingress-nginx` должен показать `Ready`. Если нет — подождать или перезапустить аддон |
| Конфликт портов Go 1.22+ mux (GET vs POST /metrics) | Низкая | Go 1.22+ поддерживает `HandleFunc("GET /path", ...)` и `HandleFunc("POST /path", ...)`, mux корректно разделяет по методу |
| readinessProbe слишком агрессивный | Низкая | `initialDelaySeconds: 5` даёт время на инициализацию; Redis ping может занять до 2 секунд |

### Блокеры

| Блокер | Решение |
|---|---|
| Minikube не запущен или namespace `go-service` не существует | Запустить `minikube start` и `kubectl apply -f k8s/namespace.yaml` |
| Redis StatefulSet не готов (поды Pending/CrashLoopBackOff) | Ждать готовности Redis; проверить логи `redis-master-0` |
| Docker-образ не собран (`go-service:local` отсутствует) | Выполнить `docker build -t go-service:local .` перед `minikube image load` |

### Ограничения

- Этап создаёт только YAML-манифесты; Go-код не изменяется.
- HPA не создаётся на этом этапе (этап 10).
- Prometheus/Grafana не устанавливаются (этап 11+).
- Ingress использует `rewrite-target: /` — для префиксных путей это прозрачно, но если позже потребуются path-specific правила, возможно потребуется доработка.
- CPU request 50m — минимальное значение, достаточное для HPA. Если реальный CPU выше, HPA будет масштабироваться раньше.

---

## 8. Порядок применения

1. `minikube image load go-service:local`
2. `kubectl apply -f k8s/namespace.yaml` (если не применялся)
3. `kubectl apply -f k8s/configmap.yaml`
4. `kubectl apply -f k8s/deployment.yaml`
5. `kubectl apply -f k8s/service.yaml`
6. `kubectl apply -f k8s/ingress.yaml`
7. `kubectl rollout status deployment/go-service -n go-service --timeout=120s`
8. Проверки C1–C6

---

## 9. Файлы, создаваемые на этом этапе

| Файл | Описание |
|---|---|
| `k8s/configmap.yaml` | ConfigMap `go-service-config` с ENV |
| `k8s/deployment.yaml` | Deployment `go-service`, 2 реплики, readinessProbe, CPU request |
| `k8s/service.yaml` | Service `go-service`, ClusterIP 80→8080 |
| `k8s/ingress.yaml` | Ingress `go-service-ingress`, nginx, path `/` Prefix |

---

## 10. Вопросы и решения

| Вопрос | Решение | Альтернатива |
|---|---|---|
| Какой path использовать в Ingress? | `/` с `pathType: Prefix` покрывает все эндпоинты | Отдельные пути для `/metrics` и `/analyze` — избыточно |
| imagePullPolicy для локального образа? | `Never` — образ загружен через `minikube image load` | `IfNotPresent` — тоже сработает, но `Never` точнее отражает intent |
| Нужно ли отдельное Service для Prometheus? | Нет, один Service `go-service:80` через Ingress обслуживает все маршруты | Можно добавить отдельный Service с annotation `prometheus.io/scrape: "true"`, но Prometheus (этап 11) использует Pod discovery |
| TTL для readinessProbe? | `initialDelaySeconds: 5`, `periodSeconds: 5`, `failureThreshold: 3` (~15 сек) | Меньшие значения рискуют убить pod до инициализации Redis |
