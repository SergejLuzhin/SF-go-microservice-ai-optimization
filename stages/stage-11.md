# Этап 11 — Prometheus и Alertmanager

## Цель и границы этапа

Установить Prometheus с Alertmanager в namespace `go-service` через Helm chart `prometheus-community/prometheus`, настроить скрейп метрик Go-сервиса (с сбором с каждой реплики отдельно), создать правило алерта на аномалии. Внешние уведомления (email, Slack и т.п.) не настраиваются.

**Границы:**
- Создаются файлы конфигурации в `k8s/`: ConfigMap с правилами алертов, Helm values, Service для доступа к Prometheus UI.
- Выполняется `helm install/upgrade` в namespace `go-service`.
- Go-код не изменяется (метрики уже экспортируются через `GET /metrics`).
- Grafana не устанавливается (этап 12).
- Minikube Docker driver требует `kubectl port-forward` или NodePort для доступа к UI Prometheus.

## Связанные исходные файлы и зависимости

| Ресурс | Роль |
|---|---|
| `k8s/namespace.yaml` | namespace `go-service` (уже создан) |
| `k8s/deployment.yaml` | Deployment `go-service`, 2 реплики, label `app: go-service`, containerPort 8080 |
| `k8s/service.yaml` | Service `go-service`, ClusterIP 80→8080 |
| `internal/metrics/metrics.go` | Имена метрик: `go_service_metrics_accepted_total`, `go_service_anomalies_total`, `go_service_post_duration_seconds` |
| `internal/http/server.go` | Экспорт метрик: `GET /metrics` через `promhttp.Handler()` на порту 8080 |
| `helm repo prometheus-community` | Chart `prometheus-community/prometheus` (standalone Prometheus + Alertmanager) |

**Ключевые факты:**
- `prometheus-community/prometheus` — standalone Prometheus (НЕ Prometheus Operator), scrape-конфигурация задаётся через `scrapeConfigs` / `extraScrapeConfigs` в values.yaml.
- Alertmanager является зависимостью chart (`alertmanager.enabled: true` по умолчанию).
- Метрики Go-сервиса: `go_service_anomalies_total` (counter), `go_service_metrics_accepted_total` (counter), `go_service_post_duration_seconds` (histogram).

## Действия

### 1. Добавить Helm-репозиторий

```bash
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo update
```

### 2. Создать ConfigMap с правилом алерта

Файл: `k8s/prometheus-alerting-rules.yml`

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-alerting-rules
  namespace: go-service
data:
  alerting_rules.yml: |
    groups:
      - name: go-service-anomalies
        rules:
          - alert: HighAnomalyRate
            expr: sum(increase(go_service_anomalies_total[1m])) > 5
            for: 0m
            labels:
              severity: warning
            annotations:
              summary: "Высокая частота аномалий"
              description: "Обнаружено более 5 аномалий за последние 1 минуту. Текущее значение: {{ $value }}"
```

### 3. Создать Helm values для Prometheus

Файл: `k8s/prometheus-values.yaml`

```yaml
server:
  scrapeInterval: 15s
  evaluationInterval: 15s

  scrapeConfigs:
    go-service:
      enabled: true
      job_name: go-service
      kubernetes_sd_configs:
        - role: pod
      selectors:
        - role: pod
          label: "app: go-service"
      metrics_path: /metrics
      scheme: http
      port: 8080

  serverFiles:
    alerting_rules.yml:
      groups:
        - name: go-service-anomalies
          rules:
            - alert: HighAnomalyRate
              expr: sum(increase(go_service_anomalies_total[1m])) > 5
              for: 0m
              labels:
                severity: warning
              annotations:
                summary: "Высокая частота аномалий"
                description: "Обнаружено более 5 аномалий за последние 1 минуту. Текущее значение: {{ $value }}"

alertmanager:
  enabled: true

alerting:
  rules:
    alerting_rules.yml:
      groups:
        - name: go-service-anomalies
          rules:
            - alert: HighAnomalyRate
              expr: sum(increase(go_service_anomalies_total[1m])) > 5
              for: 0m
              labels:
                severity: warning
              annotations:
                summary: "Высокая частота аномалий"
                description: "Обнаружено более 5 аномалий за последние 1 минуту. Текущее значение: {{ $value }}"

persistence:
  enabled: false
```

**Пояснения к значениям:**
- `scrapeInterval: 15s` — частый сбор для корректного отслеживания аномалий в реальном времени.
- `evaluationInterval: 15s` — частая оценка правил, чтобы алерт срабатывал promptly.
- `kubernetes_sd_configs` с `role: pod` и `selectors` — обнаружение Pod напрямую (не через Service), что даёт отдельную цель скрейпа для каждой реплики.
- `persistence: enabled: false` — Minikube docker driver, пустой Dir достаточно для учебного стенда.
- `alertmanager.enabled: true` — включён по умолчанию в chart, явно указан для ясности.

### 4. Установить Prometheus через Helm

```bash
helm install prometheus prometheus-community/prometheus \
  --namespace go-service \
  --values k8s/prometheus-values.yaml \
  --create-namespace
```

### 5. Создать Service для доступа к Prometheus UI

Файл: `k8s/prometheus-service.yaml`

```yaml
apiVersion: v1
kind: Service
metadata:
  name: prometheus-server
  namespace: go-service
spec:
  type: NodePort
  selector:
    app.kubernetes.io/name: prometheus
  ports:
    - port: 80
      targetPort: http-web
      nodePort: 30090
      name: http-web
```

### 6. Проверить развертывание

```bash
# Ожидание готовности
kubectl wait --namespace go-service \
  --for=condition=available --timeout=300s deploy/prometheus-server

# Проверка подов
kubectl get pods --namespace go-service -l app.kubernetes.io/name=prometheus

# Проверка Alertmanager
kubectl get pods --namespace go-service -l app.kubernetes.io/name=alertmanager
```

### 7. Проверить scrape targets

```bash
kubectl port-forward --namespace go-service svc/prometheus-server 9090:80 &
PORTFORWARD_PID=$!

# Проверить targets
curl -s http://localhost:9090/api/v1/targets | python3 -m json.tool

# Проверить, что обе реплики go-service имеют status=up
curl -s http://localhost:9090/api/v1/targets | python3 -c "
import json, sys
data = json.load(sys.stdin)
for t in data['data']['activeTargets']:
    labels = t['labels']
    state = t['health']
    job = labels.get('job', '?')
    instance = labels.get('instance', '?')
    print(f'{job} -> {instance}: {state}')
"

kill $PORTFORWARD_PID
```

Ожидаемый результат: два target'а с `job=go-service` и `health=up`.

### 8. Проверить доступность метрик

```bash
kubectl port-forward --namespace go-service svc/prometheus-server 9090:80 &
PORTFORWARD_PID=$!

# Проверить метрики go_service_anomalies_total
curl -s http://localhost:9090/api/v1/query?query=go_service_anomalies_total | python3 -m json.tool

# Проверить метрики go_service_metrics_accepted_total
curl -s http://localhost:9090/api/v1/query?query=go_service_metrics_accepted_total | python3 -m json.tool

# Проверить метрики go_service_post_duration_seconds
curl -s http://localhost:9090/api/v1/query?query=go_service_post_duration_seconds | python3 -m json.tool

kill $PORTFORWARD_PID
```

### 9. Проверить правило алерта

```bash
kubectl port-forward --namespace go-service svc/prometheus-server 9090:80 &
PORTFORWARD_PID=$!

# Проверить загруженные правила
curl -s http://localhost:9090/api/v1/rules | python3 -m json.tool

# Проверить алерты (должно быть пусто до генерации аномалий)
curl -s http://localhost:9090/api/v1/alerts | python3 -m json.tool

kill $PORTFORWARD_PID
```

### 10. Проверить работу алерта через генерацию аномалий

```bash
# Получить порт Ingress для go-service
INGRESS_PORT=$(kubectl get ingress -n go-service -o jsonpath='{.items[0].spec.rules[0].host}' 2>/dev/null || true)

# Если host нет, использовать port-forward на go-service
kubectl port-forward --namespace go-service svc/go-service 8080:80 &
GW_PID=$!

# Отправить более 5 POST-запросов с аномальным RPS
for i in $(seq 1 10); do
  curl -s -X POST http://localhost:8080/metrics \
    -H 'Content-Type: application/json' \
    -d "{\"timestamp\":\"$(date -u +%Y-%m-%dT%H:%M:%S.%3NZ)\",\"cpu\":99.5,\"rps\":9999}" &
done
wait

# Подождать 30 секунд для обработки и скрейпа
sleep 30

# Проверить метрики аномалий
curl -s http://localhost:8080/metrics | grep go_service_anomalies_total

# Проверить алерты в Prometheus
kubectl port-forward --namespace go-service svc/prometheus-server 9090:80 &
sleep 10
curl -s http://localhost:9090/api/v1/alerts | python3 -c "
import json, sys
data = json.load(sys.stdin)
alerts = data['data'].get('activeAlerts', [])
for a in alerts:
    print(f'ALERT: {a[\"labels\"][\"alertname\"]} - {a[\"annotations\"][\"summary\"]}')
if not alerts:
    print('No active alerts')
"

kill $GW_PID
kill $PORTFORWARD_PID
```

## Критерии приёмки

| # | Критерий | Статус |
|---|---|---|
| 1 | Prometheus установлен через Helm chart `prometheus-community/prometheus` в namespace `go-service` | |
| 2 | Prometheus scrapes обе реплики Go-сервиса (не только Service) | |
| 3 | Метрики `go_service_anomalies_total` и `go_service_metrics_accepted_total` видны в Prometheus | |
| 4 | Alertmanager установлен вместе с Prometheus | |
| 5 | Создано правило алерта: `sum(increase(go_service_anomalies_total[1m])) > 5` | |
| 6 | Внешние уведомления не настроены (alertmanager использует default route с `blackhole` или пустой receiver) | |
| 7 | Обе реплики `up=1` в Prometheus (targets health=up) | |
| 8 | Алерт появляется в Alertmanager/Prometheus после серии >5 аномалий за минуту | |

## Тест-кейсы

### TC11-1: Prometheus поды запущены
- **Действие:** `kubectl get pods --namespace go-service -l app.kubernetes.io/name=prometheus`
- **Ожидаемый результат:** pod `prometheus-server-*` в статусе `Running` / `Ready`

### TC11-2: Alertmanager под запущен
- **Действие:** `kubectl get pods --namespace go-service -l app.kubernetes.io/name=alertmanager`
- **Ожидаемый результат:** pod `alertmanager-prometheus-alertmanager-0` в статусе `Running` / `Ready`

### TC11-3: Две реплики go-service доступны как targets
- **Действие:** Запрос к `/api/v1/targets`, фильтрация по `job=go-service`
- **Ожидаемый результат:** 2 target'а, оба `health=up`, label `job=go-service`

### TC11-4: Метрики доступны
- **Действие:** `go_service_anomalies_total`, `go_service_metrics_accepted_total`, `go_service_post_duration_seconds` через `/api/v1/query`
- **Ожидаемый результат:** метрики возвращают данные (хотя бы после отправки одного POST)

### TC11-5: Правило алерта загружено
- **Действие:** `/api/v1/rules`, поиск `go-service-anomalies`
- **Ожидаемый результат:** группа `go-service-anomalies` с правилом `HighAnomalyRate`

### TC11-6: Алерт срабатывает после >5 аномалий
- **Действие:** Отправить 10 POST с аномальными значениями, подождать 30s, проверить `/api/v1/alerts`
- **Ожидаемый результат:** активный алерт `HighAnomalyRate`

### TC11-7: Нет внешних уведомлений (негативный сценарий)
- **Действие:** Проверить конфигурацию alertmanager: `kubectl get configmap -n go-service -l app.kubernetes.io/name=alertmanager -o yaml`
- **Ожидаемый результат:** route не настроен на внешние receiver'ы (email, slack, webhook и т.п.)

### TC11-8: Alertmanager недоступен извне (негативный сценарий)
- **Действие:** Проверить тип Service alertmanager
- **Ожидаемый результат:** alertmanager Service имеет тип `ClusterIP` (не `NodePort` / `LoadBalancer`)

## Команды проверки

```bash
# 1. Проверка подов
kubectl get pods --namespace go-service

# 2. Проверка Deployment Prometheus
kubectl get deploy --namespace go-service -l app.kubernetes.io/name=prometheus

# 3. Проверка StatefulSet Alertmanager
kubectl get sts --namespace go-service -l app.kubernetes.io/name=alertmanager

# 4. Проверка Service Prometheus
kubectl get svc --namespace go-service -l app.kubernetes.io/name=prometheus

# 5. Проверка Service Alertmanager
kubectl get svc --namespace go-service -l app.kubernetes.io/name=alertmanager

# 6. Проверка ConfigMap с правилами
kubectl get configmap prometheus-alerting-rules --namespace go-service

# 7. Проверка scrape targets (через port-forward)
kubectl port-forward --namespace go-service svc/prometheus-server 9090:80 &
curl -s http://localhost:9090/api/v1/targets | python3 -c "
import json, sys
targets = json.load(sys.stdin)['data']['activeTargets']
for t in targets:
    labels = t['labels']
    if labels.get('job') == 'go-service':
        print(f'  {labels[\"instance\"]}: {t[\"health\"]}')
"

# 8. Проверка метрик
curl -s http://localhost:9090/api/v1/query?query=go_service_anomalies_total | python3 -m json.tool

# 9. Проверка правил
curl -s http://localhost:9090/api/v1/rules | python3 -c "
import json, sys
rules = json.load(sys.stdin)['data']['groups']
for g in rules:
    if 'go-service-anomalies' in g['name']:
        print(f'  Группа: {g[\"name\"]}')
        for r in g['rules']:
            print(f'    Правило: {r[\"name\"]}')
            print(f'    Expr: {r[\"query\"]}')
"

# 10. Проверка алертов
curl -s http://localhost:9090/api/v1/alerts | python3 -m json.tool

# 11. Проверка alertmanager config
kubectl exec --namespace go-service -l app.kubernetes.io/name=alertmanager -c alertmanager \
  -- amtool check-config /etc/alertmanager/alertmanager.yml
```

## Ограничения, риски и блокеры

### Риски

1. **Helm chart version.** Версия chart `prometheus-community/prometheus` может менять API. Использовать актуальную стабильную версию из repo. Если `scrapeConfigs` в values.yaml не поддерживается текущей версией, использовать `extraScrapeConfigs` как fallback.

2. **Discovery role: pod vs role: serviceendpoint.** Использование `role: pod` обнаруживает каждый Pod индивидуально, что соответствует требованию (отдельные счётчики для каждой реплики). Однако в некоторых версиях chart селекторы `selectors` могут работать иначе — нужно протестировать и при необходимости использовать `kubernetes_sd_configs` с `relabel_configs`.

3. **Port name в scrape config.** Prometheus chart может требовать имя порта вместо числа. Если `port: 8080` не работает, использовать `__meta_kubernetes_pod_container_port_number` в relabel_configs.

4. **Minikube docker driver и persistence.** `persistence.enabled: false` означает emptyDir — данные пропадут при перезапуске пода. Для учебного стенда допустимо.

5. **Access to Prometheus UI.** На macOS с Minikube docker driver нет прямого доступа к NodePort. Потребуется `kubectl port-forward`.

### Блокеры

- **Нет:** критических блокеров нет. Все зависимости (namespace, deployment, service, metrics) уже созданы на предыдущих этапах.
- **Soft-блокировка:** если `helm repo add` не работает из-за сетевых ограничений, потребуется загрузить chart офлайн.

### Альтернативы и принятые решения

| Решение | Обоснование |
|---|---|
| Standalone Prometheus (не kube-prometheus-stack) | Chart `prometheus-community/prometheus` не требует Prometheus Operator, меньше overhead. ServiceMonitor/PodMonitor не поддерживаются. |
| `scrapeConfigs` в values.yaml вместо `extraScrapeConfigs` | Чистый подход, встроенный в chart. Fallback: `extraScrapeConfigs` если chart старая версия. |
| `role: pod` вместо `role: endpointslice` | Прямое обнаружение Pod даёт один target на реплику, что соответствует требованию «не опрашивать только Service». |
| `persistence: false` | Minikube docker driver, учебный стенд, нет persistent storage. |
| `NodePort` для Prometheus UI | Простой доступ через port-forward; Service `NodePort` упрощает команду port-forward. |
| Без внешних receiver'ов в Alertmanager | По заданию внешние уведомления не нужны. |

## Изменяемые файлы

| Файл | Действие |
|---|---|
| `k8s/prometheus-alerting-rules.yml` | **Создан** — ConfigMap с правилом алерта |
| `k8s/prometheus-values.yaml` | **Создан** — Helm values для Prometheus |
| `k8s/prometheus-service.yaml` | **Создан** — Service для доступа к Prometheus UI |

## Неизменяемые файлы

- `k8s/deployment.yaml` — не менять
- `k8s/service.yaml` — не менять
- `k8s/namespace.yaml` — не менять
- `internal/` — весь Go-код не менять
- `docs/plan.md`, `docs/state.md` — обновляются после выполнения этапа
