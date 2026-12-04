# Этап 19 — Исправить маршрутизацию Ingress

## 1. Цель и границы

**Цель:** Устранить блокировку, при которой аннотация `rewrite-target: /` в NGINX Ingress переписывает все входящие пути в `/`, из-за чего Go 1.22+ `http.ServeMux` не может маршрутизировать запросы к обработчикам `POST /metrics`, `GET /metrics` и `GET /analyze`.

**Границы:**
- Изменить **только** файл `k8s/ingress.yaml`.
- Не трогать Go-код, Dockerfile, манифесты Deployment/Service/ConfigMap/HPA.
- Не выполнять Git-коммиты и не устанавливать новые зависимости.
- Применить манифест на кластере **только** при наличии рабочего контекста Minikube/Kind; без кластера — этап завершается с `NOT_RUN` для шага применения и проверки.

## 2. Предыстория и контекст

### Проблема
Текущий `k8s/ingress.yaml` содержит аннотацию:
```yaml
nginx.ingress.kubernetes.io/rewrite-target: /
```
и одно правило с `path: /` типа `Prefix`. NGINX Ingress Controller переписывает путь **любого** входящего запроса в `/`.

При этом Go-сервер использует маршрутизацию Go 1.22+ с шаблонами вида `"POST /metrics"`, `"GET /metrics"`, `"GET /analyze"`, `"GET /healthz"`. Запрос `POST /` не соответствует ни одному шаблону — сервер возвращает `405 Method Not Allowed` (или `404`), и клиенты получают ошибку.

### Решение
Удалить аннотацию `rewrite-target: /` и добавить явные правила маршрутизации для каждого пути. NGINX Ingress пересылает запросы на бэкенд с **исходным** путём, а Go-сервер применяет маршрутизацию по HTTP-методу и пути.

## 3. Связанные файлы и зависимости

| Файл / ресурс | Роль |
|---|---|
| `k8s/ingress.yaml` | **Единственный изменяемый файл.** NGINX Ingress манифест. |
| `k8s/deployment.yaml` | Deployment Go-сервера; `containerPort: 8080`, readinessProbe на `/healthz`. Не меняется. |
| `k8s/service.yaml` | Service `go-service`: `port: 80` → `targetPort: 8080`. Не меняется. |
| `internal/http/server.go` | Настройка маршрутов Go 1.22+: `GET /healthz`, `POST /metrics`, `GET /metrics`, `GET /analyze`. Не меняется. |
| Namespace `go-service` | Все манифесты привязаны к этому namespace. |

## 4. Подробные действия

### Действие 1. Проверить текущее состояние `k8s/ingress.yaml`
- Прочитать `k8s/ingress.yaml` и убедиться в наличии:
  - аннотации `nginx.ingress.kubernetes.io/rewrite-target: /`
  - единственного правила `path: /` с `pathType: Prefix`
- Убедиться, что namespace — `go-service`, имя Ingress — `go-service-ingress`.

### Действие 2. Подготовить новый `k8s/ingress.yaml`
Заменить содержимое файла на следующий YAML (без комментариев в самом YAML-файле):

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: go-service-ingress
  namespace: go-service
  annotations: {}
spec:
  ingressClassName: nginx
  rules:
    - http:
        paths:
          - path: /metrics
            pathType: Prefix
            backend:
              service:
                name: go-service
                port:
                  number: 80
          - path: /analyze
            pathType: Prefix
            backend:
              service:
                name: go-service
                port:
                  number: 80
          - path: /healthz
            pathType: Exact
            backend:
              service:
                name: go-service
                port:
                  number: 80
```

**Пояснения к выбору путей:**
- `/metrics` (Prefix) — обрабатывает **оба** `GET /metrics` (Prometheus) и `POST /metrics` (приём данных). NGINX Ingress не различает HTTP-методы на уровне маршрутизации, поэтому оба метода попадут к Go-серверу, где `http.ServeMux` разделит их по паттернам.
- `/analyze` (Prefix) — `GET /analyze`.
- `/healthz` (Exact) — `GET /healthz`. `pathType: Exact` важен, так как readinessProbe в Deployment проверяет именно `/healthz`; префикс `/healthz` с `Prefix` также сработает, но `Exact` точнее отражает контракт.
- Аннотация `rewrite-target` удалена — `annotations: {}` явно указывает на отсутствие переписывания. Если аннотаций больше нет, можно оставить строку `annotations:` пустой или удалить блок целиком — оба варианта валидны.

> **Примечание по `annotations: {}`:** YAML-пустой маппинг валиден. Альтернатива — удалить ключ `annotations` полностью. В плане используется `annotations: {}` для явности. Если редактор не позволяет пустой маппинг, удалить строку `annotations:` целиком.

### Действие 3. Проверить синтаксис YAML
- Если `kubectl` доступен: `kubectl apply -f k8s/ingress.yaml --dry-run=client` — убедиться в отсутствии ошибок валидации.
- Если `kubectl` недоступен: проверить структуру YAML вручную, сверив с эталоном из действия 2.

### Действие 4. Применить манифест (только при наличии кластера)
1. Проверить контекст: `kubectl config current-context`.
2. Убедиться, что namespace существует: `kubectl get namespace go-service`.
3. Применить: `kubectl apply -f k8s/ingress.yaml`.
4. Проверить результат: `kubectl get ingress -n go-service` — убедиться, что Ingress имеет статус ADDRESS или IP.
5. Дождаться обновления: `kubectl get ingress go-service-ingress -n go-service -w` (ожидать появления ADDRESS, Ctrl+C через 15 секунд).

### Действие 5. Проверить маршрутизацию через Ingress (только при наличии кластера)
1. **Найти адрес Ingress:**
   ```bash
   INGRESS_HOST=$(kubectl get ingress go-service-ingress -n go-service -o jsonpath='{.status.loadBalancer.ingress[0].ip}')
   ```
   Если `IP` пуст, использовать `minikube service go-service-ingress -n go-service --url` или `kubectl port-forward` на ingress-nginx pod.

2. **Проверить `POST /metrics`:**
   ```bash
   curl -s -X POST http://${INGRESS_HOST}/metrics \
     -H "Content-Type: application/json" \
     -d '{"timestamp":"2026-01-01T00:00:00Z","CPU":50.0,"RPS":100}'
   ```
   Ожидаемый ответ: `{"accepted":true,"anomaly":false}` или с `"anomaly":true` если значение — выброс.

3. **Проверить `GET /analyze`:**
   ```bash
   curl -s http://${INGRESS_HOST}/analyze
   ```
   Ожидаемый ответ: JSON с полями `prediction`, `isAnomaly`, `windowSize`, `isWarmup`, либо `{"error":"no data"}` если данных ещё нет.

4. **Проверить `GET /metrics` (Prometheus):**
   ```bash
   curl -s http://${INGRESS_HOST}/metrics | head -5
   ```
   Ожидаемый ответ: строки в формате Prometheus exposition format, начинающиеся с имён метрик (например, `go_*`, `http_*`, `accepted_*`).

5. **Проверить `GET /healthz`:**
   ```bash
   curl -s -o /dev/null -w "%{http_code}" http://${INGRESS_HOST}/healthz
   ```
   Ожидаемый ответ: `200`.

### Действие 6. Документировать результат
- Если кластер недоступен: записать `NOT_RUN` для шагов 4–5, указать, что манифест подготовлен и готов к применению.
- Если кластер доступен: записать фактические HTTP-коды и фрагменты ответов для каждого из трёх эндпоинтов.

## 5. Критерии приёмки

| # | Критерий | Статус (заполняется при выполнении) |
|---|---|---|
| AC-1 | Аннотация `rewrite-target: /` удалена из `k8s/ingress.yaml` | |
| AC-2 | В `spec.rules[0].http.paths` есть правило для `/metrics` (Prefix) | |
| AC-3 | В `spec.rules[0].http.paths` есть правило для `/analyze` (Prefix) | |
| AC-4 | В `spec.rules[0].http.paths` есть правило для `/healthz` (Exact) | |
| AC-5 | Все три правила направляют на service `go-service` port `80` | |
| AC-6 | `kubectl apply --dry-run=client` проходит без ошибок | |
| AC-7 | `POST /metrics` через Ingress возвращает `200` с `{"accepted":true,...}` | |
| AC-8 | `GET /analyze` через Ingress возвращает `200` с JSON анализа | |
| AC-9 | `GET /metrics` через Ingress возвращает `200` с Prometheus-метриками | |
| AC-10 | `GET /healthz` через Ingress возвращает `200` | |

**Приёмка этапа:** AC-1..AC-6 обязательны всегда. AC-7..AC-10 обязательны, если кластер доступен; если кластер недоступен — отмечать `NOT_RUN` с пояснением.

## 6. Тест-кейсы и негативные сценарии

| № | Сценарий | Команда | Ожидаемый результат |
|---|---|---|---|
| T1 | `POST /metrics` с валидным телом | `curl -X POST ... /metrics` | `200`, `{"accepted":true,...}` |
| T2 | `POST /metrics` с неверным JSON | `curl -X POST ... /metrics -d 'bad'` | `400`, тело содержит `"error"` |
| T3 | `GET /analyze` без данных (пустой Redis) | `curl http://.../analyze` | `404`, `{"error":"no data"}` |
| T4 | `GET /analyze` с данными | (после T1) `curl http://.../analyze` | `200`, JSON с `prediction`, `isAnomaly`, `windowSize` |
| T5 | `GET /metrics` (Prometheus) | `curl http://.../metrics` | `200`, вывод содержит метрики Prometheus |
| T6 | `POST /healthz` — невалидный метод | `curl -X POST http://.../healthz` | `405 Method Not Allowed` (Go-сервер проверяет метод) |
| T7 | Запрос к несуществующему пути | `curl http://.../nonexistent` | `404` или `405` (нет handler для этого пути) |
| T8 | `GET /analyze` после истечения TTL кэша (1 сек) — после нового POST | (после T1 + пауза >1с) `curl http://.../analyze` | `200`, `windowSize` увеличился на 1 |

## 7. Команды проверки

### Форматирование и сборка (Go)
```bash
gofmt -l .
go build ./...
go test ./...
go test -race ./...
```
> Эти команды не должны вернуть изменений или ошибок, так как Go-код не меняется. Они выполняются как регрессия.

### Валидация YAML (если kubectl доступен)
```bash
kubectl apply -f k8s/ingress.yaml --dry-run=client
```

### Применение (если кластер доступен)
```bash
kubectl apply -f k8s/ingress.yaml
kubectl get ingress -n go-service
```

### Проверка маршрутизации (если кластер доступен)
См. **Действие 5** выше.

### Если кластер недоступен
```bash
# Проверяем только формат файла
python3 -c "import yaml; yaml.safe_load(open('k8s/ingress.yaml'))"
# Или
yq eval '.' k8s/ingress.yaml
```

## 8. Ограничения, риски и блокеры

| Риск / ограничение | Описание | Митигация |
|---|---|---|
| **Нет кластера Minikube** | Шаги применения и проверки не выполнимы | Этап завершается с `NOT_RUN` для шагов 4–5; манифест готов. |
| **`annotations: {}` парсер YAML** | Некоторые валидаторы не принимают пустой маппинг аннотаций | Альтернатива: удалить ключ `annotations` целиком из YAML. |
| **NGINX Ingress Controller не запущен** | Даже с кластером Ingress может не работать, если addon `ingress` не включён | Проверить: `kubectl get pods -n ingress-nginx`; если нет — `minikube addons enable ingress`. |
| **`minikube service` порт** | На macOS адрес Ingress может быть доступен только через `minikube service` с пробросом порта | Использовать `minikube service go-service-ingress -n go-service --url` для получения URL. |
| **Конфликт с другими Ingress** | В кластере могут быть другие Ingress для того же host | В текущем проекте один Ingress; конфликта нет. |

## 9. Итоговый изменённый файл

**Единственный изменённый файл:** `k8s/ingress.yaml`

Полный контент:
```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: go-service-ingress
  namespace: go-service
spec:
  ingressClassName: nginx
  rules:
    - http:
        paths:
          - path: /metrics
            pathType: Prefix
            backend:
              service:
                name: go-service
                port:
                  number: 80
          - path: /analyze
            pathType: Prefix
            backend:
              service:
                name: go-service
                port:
                  number: 80
          - path: /healthz
            pathType: Exact
            backend:
              service:
                name: go-service
                port:
                  number: 80
```

Блок `annotations` удалён полностью, так как он пуст и не несёт значения.

## 10. Статус

**STATUS: COMPLETED**

Файл плана: `stages/stage-19.md`
Путь к манифесту для изменения: `k8s/ingress.yaml`
