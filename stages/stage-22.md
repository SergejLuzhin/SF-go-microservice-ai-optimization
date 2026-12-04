# Этап 22 — Повторить проверки мониторинга и масштабирования

## Статус

`pending`

## Цель и границы этапа

Повторно проверить корректность работы всего стека мониторинга, алертинга и автоматического масштабирования на живом кластере Minikube. Зафиксировать результаты с временными метками и условиями, чтобы подтвердить соответствие требованиям `docs/plan.md` (этапы 11, 12, 14, 16) и `refactor-plan.md` (этап 22).

**Границы:**
- Не изменяется Go-код, YAML-манифесты, Helm-values и дашборды Grafana.
- Только чтение состояния кластера, генерация тестового трафика и запись результатов.
- Все проверки выполняются в namespace `go-service`.
- Результаты сохраняются в каталог `loadtest/` (новые файлы с префиксом `stage22_`).

**Не входит в этап:**
- Настройка или изменение Prometheus, Grafana, HPA, Ingress.
- Новый нагрузочный прогон 500–1000 RPS (это этапы 23).
- Сравнение кэша и профилирование (этап 24).

---

## Связанные файлы и зависимости

### Существующие (не изменяются)

| Ресурс | Роль |
|---|---|
| `k8s/deployment.yaml` | Deployment `go-service`, 2 реплики, `resources.requests.cpu: 50m` |
| `k8s/hpa.yaml` | HPA `go-service-hpa`, CPU target 70%, minReplicas 2, maxReplicas 5 |
| `k8s/ingress.yaml` | Ingress NGINX, маршруты /metrics, /analyze, /healthz |
| `k8s/prometheus-values.yaml` | Prometheus scrape interval 15s, alerting rules, alertmanager enabled |
| `k8s/prometheus-alerting-rules.yml` | ConfigMap с правилом `HighAnomalyRate`: `sum(increase(go_service_anomalies_total[1m])) > 5` |
| `k8s/prometheus-service.yaml` | Service `prometheus-server`, NodePort 30090 |
| `k8s/grafana-values.yaml` | Grafana bitnami, datasource → Prometheus |
| `k8s/grafana-service.yaml` | Service `grafana`, NodePort 30091 |
| `k8s/grafana-dashboard-requests.json` | Дашборд RPS + p95 latency |
| `k8s/grafana-dashboard-analytics.json` | Дашборд аномалий в минуту |
| `internal/metrics/metrics.go` | Имена метрик: `go_service_metrics_accepted_total`, `go_service_anomalies_total`, `go_service_post_duration_seconds` |
| `loadtest/locustfile.py` | Сценарий нагрузочного теста |

### Зависимости от предыдущих этапов (обязательны)

| Этап | Что должно быть готово |
|---|---|
| 08 | Minikube запущен, аддоны `ingress` и `metrics-server` включены |
| 09 | Deployment, Service, ConfigMap, Ingress применены, ≥2 реплики готовы |
| 10 | HPA создан, `kubectl top pods` показывает CPU (не `<unknown>`) |
| 11 | Prometheus установлен, scrapes обе реплики, правило алерта загружено |
| 12 | Grafana установлена, два дашборда импортированы |
| 19 | Ingress маршрутизирует `/metrics` и `/analyze` корректно |
| 21 | README содержит команды доступа к стеку (port-forward'ы) |

---

## Пререквизиты (что должно быть запущено)

Перед началом этапа убедиться:

1. **Minikube работает:**
   ```bash
   minikube status
   ```
   **Ожидаемый результат:** `minikube: Running`, `kubelet: Running`, `apiserver: Running`, `kubeconfig: Configured`.

2. **Namespace `go-service` существует и Pod'ы готовы:**
   ```bash
   kubectl get pods -n go-service
   ```
   **Ожидаемый результат:** `go-service-*` — 2/2 Ready, `redis-master-*` — 1/1 Ready.

3. **HPA активен:**
   ```bash
   kubectl get hpa go-service-hpa -n go-service
   ```
   **Ожидаемый результат:** `Target CPU` = `70%`, `Current CPU` ≠ `<unknown>`.

4. **Prometheus доступен и scrapes обе реплики:**
   ```bash
   kubectl port-forward svc/prometheus-server -n go-service 9090:80 &
   ```
   ```bash
   curl -s http://localhost:9090/api/v1/targets | python3 -c "
   import json, sys
   data = json.load(sys.stdin)
   go_targets = [t for t in data['data']['activeTargets'] if t['labels'].get('job') == 'go-service']
   for t in go_targets:
       print(f\"  {t['labels']['instance']}: {t['health']}\")
   print(f'Total go-service targets: {len(go_targets)}')
   "
   ```
   **Ожидаемый результат:** 2 target'а, оба `health=up`.

5. **Grafana доступна:**
   ```bash
   kubectl port-forward svc/grafana -n go-service 3000:80 &
   ```

6. **Ingress доступен через port-forward:**
   ```bash
   kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80 &
   curl -s http://localhost:8080/healthz
   ```
   **Ожидаемый результат:** ответ `{"status":"ok"}` (HTTP 200).

7. **Порты форварда свободны:** проверить, что порты 9090, 3000, 8080 не заняты другими процессами.

---

## Пошаговый план

### Шаг 1: Фиксация начального состояния кластера

Записать базовое состояние до любой генерации нагрузки.

**Команды:**

```bash
# 1.1. Состояние всех Pod'ов
kubectl get pods -n go-service -o wide > loadtest/stage22_baseline_pods.txt 2>&1

# 1.2. Состояние Deployment
kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}' \
  > loadtest/stage22_baseline_replicas.txt 2>&1

# 1.3. Состояние HPA
kubectl get hpa go-service-hpa -n go-service -o yaml \
  > loadtest/stage22_baseline_hpa.yaml 2>&1

# 1.4. CPU каждого Pod
kubectl top pods -n go-service -l app=go-service --no-headers \
  > loadtest/stage22_baseline_cpu.txt 2>&1

# 1.5. Prometheus targets (JSON)
curl -s http://localhost:9090/api/v1/targets \
  > loadtest/stage22_prometheus_targets.json 2>&1

# 1.6. Prometheus rules (JSON)
curl -s http://localhost:9090/api/v1/rules \
  > loadtest/stage22_prometheus_rules.json 2>&1

# 1.7. Alertmanager alerts (должно быть пусто)
curl -s http://localhost:9090/api/v1/alerts \
  > loadtest/stage22_alertmanager_alerts_pre.json 2>&1

# 1.8. Текущие значения счётчиков Prometheus
echo "=== accepted ===" >> loadtest/stage22_baseline_metrics.txt
curl -s 'http://localhost:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; d=json.load(sys.stdin); [print(f'  {r[\"metric\"][\"instance\"]}: {r[\"value\"][1]}') for r in d['data'].get('result',[])]" \
  >> loadtest/stage22_baseline_metrics.txt 2>&1

echo "=== anomalies ===" >> loadtest/stage22_baseline_metrics.txt
curl -s 'http://localhost:9090/api/v1/query?query=go_service_anomalies_total' \
  | python3 -c "import sys,json; d=json.load(sys.stdin); [print(f'  {r[\"metric\"][\"instance\"]}: {r[\"value\"][1]}') for r in d['data'].get('result',[])]" \
  >> loadtest/stage22_baseline_metrics.txt 2>&1

echo "=== latency p95 ===" >> loadtest/stage22_baseline_metrics.txt
curl -s 'http://localhost:9090/api/v1/query?query=histogram_quantile(0.95,sum(rate(go_service_post_duration_seconds_bucket[5m]))by(le))' \
  >> loadtest/stage22_baseline_metrics.txt 2>&1

echo "=== Timestamp ===" >> loadtest/stage22_baseline_metrics.txt
date -u +%Y-%m-%dT%H:%M:%SZ >> loadtest/stage22_baseline_metrics.txt
```

**Критерий PASS Шага 1:** Все файлы успешно созданы, Prometheus targets содержит 2 реплики с `health=up`, HPA показывает CPU, Alertmanager не имеет активных алертов.

---

### Шаг 2: Проверка Prometheus — отдельные реплики, `up=1`

**Цель:** Подтвердить, что Prometheus собирает метрики с каждой реплики отдельно, а не через балансированный Service.

**Команды:**

```bash
# 2.1. Запросить все targets
curl -s http://localhost:9090/api/v1/targets | python3 -c "
import json, sys
data = json.load(sys.stdin)
go_targets = [t for t in data['data']['activeTargets'] if t['labels'].get('job') == 'go-service']

print(f'Количество target go-service: {len(go_targets)}')
all_up = True
for t in go_targets:
    instance = t['labels'].get('instance', '?')
    health = t['health']
    pod_name = t['labels'].get('pod', '?')
    status = 'PASS' if health == 'up' else 'FAIL'
    if health != 'up':
        all_up = False
    print(f'  {status} | instance={instance} | pod={pod_name} | health={health}')

if all_up and len(go_targets) >= 2:
    print('ИТОГ: ДВЕ РЕПИКИ up — PASS')
else:
    print('ИТОГ: НЕ все реплики up ИЛИ меньше двух — FAIL')
" > loadtest/stage22_prometheus_check.txt 2>&1

# 2.2. Проверить, что счётчики имеют разные значения на разных репликах
# (это подтверждает, что сбор идёт независимо)
curl -s 'http://localhost:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "
import json, sys
data = json.load(sys.stdin)
results = data['data'].get('result', [])
print(f'Популярных метрик accepted_total: {len(results)}')
for r in results:
    inst = r['metric'].get('instance', '?')
    val = r['value'][1]
    print(f'  instance={inst}: {val}')
" > loadtest/stage22_accepted_per_pod.txt 2>&1
```

**Ожидаемый результат:**
- `len(go_targets) >= 2` и все `health=up`.
- Вывод `stage22_prometheus_check.txt` содержит `ИТОГ: ДВЕ РЕПИКИ up — PASS`.

**Критерий PASS Шага 2:** В файле `loadtest/stage22_prometheus_check.txt` содержится `ИТОГ: ДВЕ РЕПИКИ up — PASS`.

---

### Шаг 3: Проверка Grafana — два дашборда

**Цель:** Подтвердить, что оба дашборда загружаются и содержат корректные визуализации.

**Команды:**

```bash
# 3.1. Получить список дашбордов из Grafana API
curl -s http://admin:admin@localhost:3000/api/search?query=go-service \
  | python3 -c "
import json, sys
data = json.load(sys.stdin)
print(f'Дашбордов с тегом go-service: {len(data)}')
for d in data:
    print(f'  Title: {d.get(\"title\",\"?\")} | UID: {d.get(\"uid\",\"?\")} | Folder: {d.get(\"folderTitle\",\"?\")}')
" > loadtest/stage22_grafana_dashboards.txt 2>&1

# 3.2. Проверить, что дашборд Requests содержит панель RPS
# (запрос к Grafana API для получения метаданных дашборда)
curl -s http://admin:admin@localhost:3000/api/dashboards/uid/go-service-requests \
  | python3 -c "
import json, sys
data = json.load(sys.stdin)
dashboard = data['dashboard']
print(f'Название: {dashboard.get(\"title\",\"?\")}')
panels = dashboard.get('panels', [])
print(f'Количество панелей: {len(panels)}')
for p in panels:
    title = p.get('title', '?')
    expr = p.get('targets', [{}])[0].get('expr', '?') if p.get('targets') else '?'
    print(f'  Панель: {title}')
    print(f'    Query: {expr[:80]}...' if len(expr) > 80 else f'    Query: {expr}')
" > loadtest/stage22_grafana_requests_panel.txt 2>&1

# 3.3. Проверить, что дашборд Analytics содержит панель аномалий
curl -s http://admin:admin@localhost:3000/api/dashboards/uid/go-service-analytics \
  | python3 -c "
import json, sys
data = json.load(sys.stdin)
dashboard = data['dashboard']
print(f'Название: {dashboard.get(\"title\",\"?\")}')
panels = dashboard.get('panels', [])
print(f'Количество панелей: {len(panels)}')
for p in panels:
    title = p.get('title', '?')
    expr = p.get('targets', [{}])[0].get('expr', '?') if p.get('targets') else '?'
    print(f'  Панель: {title}')
    print(f'    Query: {expr[:80]}...' if len(expr) > 80 else f'    Query: {expr}')
" > loadtest/stage22_grafana_analytics_panel.txt 2>&1

# 3.4. Сохранить JSON-экспорт каждого дашборда
curl -s http://admin:admin@localhost:3000/api/dashboards/uid/go-service-requests \
  > loadtest/stage22_grafana_requests_export.json 2>&1

curl -s http://admin:admin@localhost:3000/api/dashboards/uid/go-service-analytics \
  > loadtest/stage22_grafana_analytics_export.json 2>&1
```

**Ожидаемый результат:**
- `stage22_grafana_dashboards.txt`: 2 дашборда, UID `go-service-requests` и `go-service-analytics`.
- `stage22_grafana_requests_panel.txt`: 2 панели (RPS и p95 Latency), выражения используют `go_service_metrics_accepted_total` и `go_service_post_duration_seconds_bucket`.
- `stage22_grafana_analytics_panel.txt`: 1 панель (Anomalies per Minute), выражение использует `go_service_anomalies_total`.

**Критерий PASS Шага 3:** Все файлы созданы, в экспортах обнаружены ожидаемые панели с корректными PromQL-запросами.

---

### Шаг 4: Проверка алерта Alertmanager — генерация аномалий

**Цель:** Создать более 5 обнаруженных аномалий за минуту и подтвердить срабатывание правила `HighAnomalyRate` в Alertmanager.

**Метод:** Отправить серию POST-запросов с заведомо аномальным RPS (например, 9999) через Ingress. Сервис должен определить каждое такое значение как аномалию (z-score > 2σ от базовой линии).

**Команды:**

```bash
# 4.1. Зажурналить начало
echo "=== Alert test start ===" > loadtest/stage22_alert_test.txt
echo "Start time: $(date -u +%Y-%m-%dT%H:%M:%SZ)" >> loadtest/stage22_alert_test.txt

# 4.2. Отправить 15 POST-запросов с аномальными значениями
# (каждый RPS=9999 гарантированно превышает порог z-score, если база стабильна)
ANOMALY_COUNT=15
echo "Отправка $ANOMALY_COUNT POST с aRPS=9999..." >> loadtest/stage22_alert_test.txt

for i in $(seq 1 $ANOMALY_COUNT); do
  curl -s -o /dev/null -w "Request $i: HTTP %{http_code}\n" \
    -X POST http://localhost:8080/metrics \
    -H 'Content-Type: application/json' \
    -d "{\"timestamp\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"cpu\":99.5,\"rps\":9999}" &
done
wait
echo "Все запросы отправлены." >> loadtest/stage22_alert_test.txt

# 4.3. Подождать 60 секунд ( scrape interval 15s + evaluation interval 15s + задержка )
echo "Ожидание 60 секунд для обработки..." >> loadtest/stage22_alert_test.txt
sleep 60

# 4.4. Проверить Prometheus: счётчик аномалий
echo "=== Prometheus anomalies after test ===" >> loadtest/stage22_alert_test.txt
curl -s 'http://localhost:9090/api/v1/query?query=go_service_anomalies_total' \
  | python3 -c "
import json, sys
data = json.load(sys.stdin)
results = data['data'].get('result', [])
for r in results:
    inst = r['metric'].get('instance', '?')
    val = r['value'][1]
    print(f'  instance={inst}: anomalies_total={val}')
" >> loadtest/stage22_alert_test.txt

# 4.5. Проверить Alertmanager: активные алерты
echo "=== Active alerts ===" >> loadtest/stage22_alert_test.txt
curl -s http://localhost:9090/api/v1/alerts | python3 -c "
import json, sys
data = json.load(sys.stdin)
alerts = data['data'].get('activeAlerts', [])
if alerts:
    print(f'Активных алертов: {len(alerts)}')
    for a in alerts:
        name = a['labels'].get('alertname', '?')
        severity = a['labels'].get('severity', '?')
        status = a['status'].get('state', '?')
        summary = a['annotations'].get('summary', '?')
        instance = a['labels'].get('instance', '?')
        print(f'  ALERT: {name} | severity={severity} | state={status} | instance={instance}')
        print(f'    Summary: {summary}')
else:
    print('Активных алертов: 0')
    print('Алерт HighAnomalyRate не сработал.')
" >> loadtest/stage22_alert_test.txt

# 4.6. Записать конец теста
echo "End time: $(date -u +%Y-%m-%dT%H:%M:%SZ)" >> loadtest/stage22_alert_test.txt
```

**Альтернативный метод (если Ingress порт-forward блокирует POST):**
Прямой порт-forward на go-service:
```bash
kubectl port-forward svc/go-service -n go-service 8081:80 &
# ... отправить запросы на localhost:8081 ...
```

**Ожидаемый результат:**
- Все 15 POST вернули HTTP 200.
- Счётчик `go_service_anomalies_total` увеличился на каждом Pod.
- Alertmanager показывает активный алерт `HighAnomalyRate` со статусом `firing`.

**Критерий PASS Шага 4:** В файле `loadtest/stage22_alert_test.txt` обнаружен активный алерт `HighAnomalyRate` с `state=firing`.

---

### Шаг 5: Проверка HPA — конфигурация и метрики CPU

**Цель:** Подтвердить правильность конфигурации HPA и доступность CPU-метрик.

**Команды:**

```bash
# 5.1. Проверить конфигурацию HPA
echo "=== HPA Configuration ===" > loadtest/stage22_hpa_config.txt
kubectl get hpa go-service-hpa -n go-service -o yaml \
  >> loadtest/stage22_hpa_config.txt 2>&1

# 5.2. Парсить ключевые поля
kubectl get hpa go-service-hpa -n go-service \
  -o jsonpath='{range .spec.metrics[0].resource}{.name}: target={.target.averageUtilization}m, '} \
  -o jsonpath='{.spec.minReplicas}: min={.spec.minReplicas}, ' \
  -o jsonpath='{.spec.maxReplicas}: max={.spec.maxReplicas}, ' \
  -o jsonpath='{.status.currentCPUUtilizationPercentage}: current_cpu=%\n' \
  >> loadtest/stage22_hpa_config.txt 2>&1

# 5.3. Проверить CPU каждого Pod (metrics-server)
echo "=== Pod CPU ===" >> loadtest/stage22_hpa_config.txt
kubectl top pods -n go-service -l app=go-service --no-headers \
  >> loadtest/stage22_hpa_config.txt 2>&1

# 5.4. Проверить, что CPU metric не <unknown>
kubectl describe hpa go-service-hpa -n go-service \
  > loadtest/stage22_hpa_describe.txt 2>&1
```

**Проверка конфигурации (парсинг результатов):**

```bash
python3 -c "
import yaml, sys

with open('loadtest/stage22_hpa_config.txt') as f:
    content = f.read()

hpa_yaml = yaml.safe_load(content)
spec = hpa_yaml['spec']

# Проверка target
metrics = spec.get('metrics', [])
cpu_metric = [m for m in metrics if m.get('type') == 'Resource' and m.get('resource', {}).get('name') == 'cpu']
if cpu_metric:
    target = cpu_metric[0]['resource']['target']['averageUtilization']
    print(f'CPU target: {target}%')
    status = 'PASS' if target == 70 else 'FAIL'
    print(f'Цель 70%: {status}')
else:
    print('CPU metric не найден: FAIL')

# Проверка min/max
min_r = spec.get('minReplicas')
max_r = spec.get('maxReplicas')
print(f'Min replicas: {min_r}')
print(f'Max replicas: {max_r}')
print(f'Min=2: {\"PASS\" if min_r == 2 else \"FAIL\"}')
print(f'Max=5: {\"PASS\" if max_r == 5 else \"FAIL\"}')

# Проверка CPU current
status_section = hpa_yaml.get('status', {})
current_cpu = status_section.get('currentMetrics', [{}])[0].get('resource', {}).get('current', {}).get('averageUtilization')
if current_cpu is not None:
    print(f'Current CPU: {current_cpu}%')
    print(f'CPU metric доступен: PASS')
else:
    print('Current CPU: <unknown>')
    print(f'CPU metric доступен: FAIL')
" > loadtest/stage22_hpa_validation.txt 2>&1
```

**Критерий PASS Шага 5:**
- `averageUtilization: 70` → PASS.
- `minReplicas: 2` → PASS.
- `maxReplicas: 5` → PASS.
- `currentCPUUtilizationPercentage` ≠ `<unknown>` → PASS.

---

### Шаг 6: Нагрузочный прогон с сохранением таймлайна HPA

**Цель:** Во время прогона сохранять таймлайн HPA и числа готовых реплик для подтверждения автоматического роста минимум до четырёх реплик.

**Параметры:**
- Цель: ~500 успешных POST /metrics в секунду.
- Источник расчёта: этап 14 (800 пользователей, spawn-rate 50, 5 минут).
- Для этапа 22 достаточно укороченного 3-минутного прогона — цель не в точных цифрах, а в демонстрации роста реплик.

**Команды (Шаг 6.1 — запуск мониторинга HPA параллельно):**

```bash
# 6.1.1. Очистка предыдущего лога
echo "=== HPA Timeline (Stage 22) ===" > loadtest/stage22_hpa_timeline.txt
echo "Start: $(date -u +%Y-%m-%dT%H:%M:%SZ)" >> loadtest/stage22_hpa_timeline.txt

# 6.1.2. Запустить фоновый цикл сбора HPA каждые 15 секунд
(
while true; do
    echo "--- $(date -u +%Y-%m-%dT%H:%M:%SZ) ---" >> loadtest/stage22_hpa_timeline.txt
    kubectl get hpa go-service-hpa -n go-service --no-headers 2>/dev/null \
      >> loadtest/stage22_hpa_timeline.txt 2>&1
    kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas} ready/{.status.readyReplicas} desired/{.spec.replicas}' 2>/dev/null \
      >> loadtest/stage22_hpa_timeline.txt 2>&1
    echo "" >> loadtest/stage22_hpa_timeline.txt
    sleep 15
done
) &
TIMELINE_PID=$!

# 6.1.3. Запустить фоновый сбор CPU
(
while true; do
    echo "CPU $(date -u +%Y-%m-%dT%H:%M:%SZ):" >> loadtest/stage22_hpa_timeline.txt
    kubectl top pods -n go-service -l app=go-service --no-headers 2>/dev/null \
      >> loadtest/stage22_hpa_timeline.txt 2>&1
    echo "" >> loadtest/stage22_hpa_timeline.txt
    sleep 15
done
) &
CPU_PID=$!
```

**Шаг 6.2 — запуск прогона Locust:**

```bash
# 6.2.1. Запустить Locust на 3 минуты
locust -f loadtest/locustfile.py \
    --headless \
    -u 800 \
    -r 50 \
    -H http://localhost:8080 \
    --run-time 3m \
    --csv=loadtest/stage22_ \
    --print-stats \
    2>&1 | tee loadtest/stage22_locust.log
```

**Шаг 6.3 — остановка фоновых циклов и финальная запись:**

```bash
# 6.3.1. Остановить фоновые циклы
kill $TIMELINE_PID $CPU_PID 2>/dev/null
wait $TIMELINE_PID $CPU_PID 2>/dev/null

# 6.3.2. Финальное состояние
echo "=== Final State ===" >> loadtest/stage22_hpa_timeline.txt
echo "End: $(date -u +%Y-%m-%dT%H:%M:%SZ)" >> loadtest/stage22_hpa_timeline.txt
kubectl get hpa go-service-hpa -n go-service >> loadtest/stage22_hpa_timeline.txt 2>&1
kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}' >> loadtest/stage22_hpa_timeline.txt 2>&1
echo " ready replicas" >> loadtest/stage22_hpa_timeline.txt
kubectl get pods -n go-service -l app=go-service -o jsonpath='{range .items[*]}{.metadata.name} Ready={.status.conditions[?(@.type==\"Ready\")].status} ' >> loadtest/stage22_hpa_timeline.txt 2>&1
echo "" >> loadtest/stage22_hpa_timeline.txt

# 6.3.3. Сохранить полное описание HPA
kubectl describe hpa go-service-hpa -n go-service \
  >> loadtest/stage22_hpa_timeline.txt 2>&1
```

**Шаг 6.4 — анализ результатов:**

```bash
# 6.4.1. Извлечь максимальное число реплик из таймлайна
echo "=== Max Replicas Analysis ===" > loadtest/stage22_hpa_analysis.txt
echo "Max desired replicas during run:" >> loadtest/stage22_hpa_analysis.txt
grep "desired" loadtest/stage22_hpa_timeline.txt | grep -oP '\d+(?= ready)' | sort -n | tail -1 >> loadtest/stage22_hpa_analysis.txt 2>&1

echo "Max ready replicas during run:" >> loadtest/stage22_hpa_analysis.txt
grep "ready" loadtest/stage22_hpa_timeline.txt | head -1 >> loadtest/stage22_hpa_analysis.txt 2>&1

# 6.4.2. Извлечь статистику Locust
echo "=== Locust Summary ===" >> loadtest/stage22_hpa_analysis.txt
grep "^Total" loadtest/stage22_locust.log -A 15 >> loadtest/stage22_hpa_analysis.txt 2>&1

# 6.4.3. Проверить события масштабирования
echo "=== HPA Scaling Events ===" >> loadtest/stage22_hpa_analysis.txt
grep -i "scaled\|scale\|cpu" loadtest/stage22_hpa_timeline.txt >> loadtest/stage22_hpa_analysis.txt 2>&1
```

**Ожидаемый результат:**
- Из таймлайна видно, что `desired` реплики выросли минимум до 4.
- `kubectl get pods` показывает минимум 4 готовых Pod'а `go-service-*`.
- HPA `describe` содержит события `ScaledUp`.
- Locust отчитывает ~500 RPS (±20%).

**Критерий PASS Шага 6:** Максимальное число готовых реплик ≥ 4.

---

### Шаг 7: Сохранение результатов и скриншотов

**Цель:** Зафиксировать все результаты проверок для отчёта.

**Действия:**

```bash
# 7.1. Создать итоговый файл результатов
cat > loadtest/stage22_results.txt <<'EOF'
# Результаты проверки мониторинга и масштабирования (Этап 22)

## Условия
- Дата/время: PLACEHOLDER_DATE_TIME
- Кластер: Minikube (driver: docker)
- Namespace: go-service
- Реплики приложения: 2 (базовое число)
- HPA: CPU target 70%, min 2, max 5

## Сводка проверок

| # | Проверка | Результат | Файл-артефакт |
|---|---|---|---|
| 1 | Prometheus: 2 реплики up | PLACEHOLDER | stage22_prometheus_check.txt |
| 2 | Grafana: 2 дашборда найдены | PLACEHOLDER | stage22_grafana_dashboards.txt |
| 3 | Grafana Requests: RPS + p95 панели | PLACEHOLDER | stage22_grafana_requests_panel.txt |
| 4 | Grafana Analytics: anomalies панель | PLACEHOLDER | stage22_grafana_analytics_panel.txt |
| 5 | Alertmanager: HighAnomalyRate firing | PLACEHOLDER | stage22_alert_test.txt |
| 6 | HPA: CPU 70%, min 2, max 5 | PLACEHOLDER | stage22_hpa_validation.txt |
| 7 | HPA: рост до ≥4 реплик | PLACEHOLDER | stage22_hpa_analysis.txt |
EOF

# Заменить дату
sed -i '' "s/PLACEHOLDER_DATE_TIME/$(date -u +%Y-%m-%dT%H:%M:%SZ)/" loadtest/stage22_results.txt

# 7.2. Сохранить порт-форварды для записи в отчёт
echo "Port-forward'ы:" >> loadtest/stage22_results.txt
echo "  Prometheus: kubectl port-forward svc/prometheus-server -n go-service 9090:80" >> loadtest/stage22_results.txt
echo "  Grafana: kubectl port-forward svc/grafana -n go-service 3000:80" >> loadtest/stage22_results.txt
echo "  Ingress: kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80" >> loadtest/stage22_results.txt
```

**Скриншоты (ручные, выполняются оператором):**

| Что скриншотить | Где |
|---|---|
| Prometheus Targets page (обе реплики up) | http://localhost:9090/targets |
| Prometheus Alerts page (HighAnomalyRate firing) | http://localhost:9090/alerts |
| Grafana Requests dashboard | http://localhost:3000 |
| Grafana Analytics dashboard | http://localhost:3000 |
| HPA describe output | `kubectl describe hpa` |

Скриншоты сохранять как `loadtest/stage22_screenshot_<название>.png`.

---

## Критерии приёмки

| # | Критерий | Статус (PASS/FAIL/NOT_RUN) |
|---|---|---|
| AC-1 | Prometheus scrapes ≥2 реплики go-service, все `health=up` | |
| AC-2 | Grafana содержит дашборд `go-service-requests` с панелями RPS и p95 | |
| AC-3 | Grafana содержит дашборд `go-service-analytics` с панелью аномалий/мин | |
| AC-4 | После серии >5 аномалий за минуту Alertmanager показывает активный алерт `HighAnomalyRate` | |
| AC-5 | HPA: `averageUtilization=70`, `minReplicas=2`, `maxReplicas=5`, CPU metric ≠ `<unknown>` | |
| AC-6 | Во время прогона HPA масштабировал реплики минимум до 4 готовых Pod'ов | |
| AC-7 | Результаты сохранены в `loadtest/stage22_*.txt` и `loadtest/stage22_results.txt` | |
| AC-8 | Сохранены скриншоты Prometheus, Grafana, Alertmanager | |

---

## Тест-кейсы

### TC22-1: Prometheus targets (позитивный)

- **Действие:** Запрос `/api/v1/targets`, фильтр `job=go-service`.
- **Ожидаемый результат:** 2 target'а, оба `health=up`.
- **Файл:** `loadtest/stage22_prometheus_check.txt`.

### TC22-2: Prometheus — независимые счётчики (позитивный)

- **Действие:** Запрос `go_service_metrics_accepted_total`, проверка что разные `instance` имеют разные значения.
- **Ожидаемый результат:** ≥2 уникальных `instance`, значения счётчиков различаются.
- **Файл:** `loadtest/stage22_accepted_per_pod.txt`.

### TC22-3: Grafana dashboards найдены (позитивный)

- **Действие:** GET `/api/search?query=go-service`.
- **Ожидаемый результат:** ≥2 дашборда с `uid` `go-service-requests` и `go-service-analytics`.
- **Файл:** `loadtest/stage22_grafana_dashboards.txt`.

### TC22-4: Grafana Queries (позитивный)

- **Действие:** Проверить запросы панелей в JSON дашбордов.
- **Ожидаемый результат:**
  - Requests: `sum(rate(go_service_metrics_accepted_total[1m]))` и `histogram_quantile(0.95, ...)`
  - Analytics: `sum(rate(go_service_anomalies_total[1m])) * 60`
- **Файлы:** `stage22_grafana_requests_panel.txt`, `stage22_grafana_analytics_panel.txt`.

### TC22-5: Алерт HighAnomalyRate (позитивный)

- **Действие:** Отправить 15 POST с RPS=9999, подождать 60с, проверить `/api/v1/alerts`.
- **Ожидаемый результат:** `activeAlerts` содержит `alertname=HighAnomalyRate`, `state=firing`.
- **Файл:** `loadtest/stage22_alert_test.txt`.

### TC22-6: Нет алерта без нагрузки (негативный, предварительный)

- **Действие:** Проверить `/api/v1/alerts` до генерации аномалий.
- **Ожидаемый результат:** `activeAlerts` пуст или не содержит `HighAnomalyRate`.
- **Файл:** `loadtest/stage22_alertmanager_alerts_pre.json`.

### TC22-7: HPA конфигурация (позитивный)

- **Действие:** `kubectl get hpa go-service-hpa -n go-service -o yaml`.
- **Ожидаемый результат:** `averageUtilization: 70`, `minReplicas: 2`, `maxReplicas: 5`.
- **Файл:** `loadtest/stage22_hpa_validation.txt`.

### TC22-8: CPU metric не `<unknown>` (позитивный)

- **Действие:** `kubectl describe hpa go-service-hpa`, проверить поле `Metrics`.
- **Ожидаемый результат:** текущий CPU в процентах, не `<unknown>`.
- **Файл:** `loadtest/stage22_hpa_validation.txt`.

### TC22-9: HPA рост до ≥4 (позитивный)

- **Действие:** Анализ `loadtest/stage22_hpa_timeline.txt` — максимальное `ready`.
- **Ожидаемый результат:** максимальное число ready реплик ≥ 4.
- **Файл:** `loadtest/stage22_hpa_analysis.txt`.

### TC22-10: Скриншоты сохранены (негативный — отсутствие)

- **Действие:** Проверить наличие файлов `loadtest/stage22_screenshot_*.png`.
- **Ожидаемый результат:** ≥4 файла скриншотов.
- **Файл:** список файлов `loadtest/stage22_screenshot_*.png`.

---

## Команды проверки

```bash
# === Полный набор команд для выполнения этапа 22 ===

# 0. Порт-форварды (запустить в отдельных терминалах или в фоне)
kubectl port-forward svc/prometheus-server -n go-service 9090:80 &
kubectl port-forward svc/grafana -n go-service 3000:80 &
kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80 &
sleep 3

# 1. Базовое состояние
kubectl get pods -n go-service -o wide > loadtest/stage22_baseline_pods.txt
kubectl get hpa go-service-hpa -n go-service -o yaml > loadtest/stage22_baseline_hpa.yaml
kubectl top pods -n go-service -l app=go-service --no-headers > loadtest/stage22_baseline_cpu.txt

# 2. Prometheus targets
curl -s http://localhost:9090/api/v1/targets | python3 -c "
import json, sys
data = json.load(sys.stdin)
go_targets = [t for t in data['data']['activeTargets'] if t['labels'].get('job') == 'go-service']
print(f'Total go-service targets: {len(go_targets)}')
for t in go_targets:
    s = 'PASS' if t['health'] == 'up' else 'FAIL'
    print(f'  {s} | {t[\"labels\"][\"instance\"]}: {t[\"health\"]}')
" > loadtest/stage22_prometheus_check.txt

# 3. Grafana dashboards
curl -s http://admin:admin@localhost:3000/api/search?query=go-service | python3 -m json.tool > loadtest/stage22_grafana_dashboards.txt

# 4. Alert test — 15 anomalous POST
for i in $(seq 1 15); do
  curl -s -o /dev/null -X POST http://localhost:8080/metrics \
    -H 'Content-Type: application/json' \
    -d "{\"timestamp\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"cpu\":99.5,\"rps\":9999}" &
done
wait
sleep 60
curl -s http://localhost:9090/api/v1/alerts | python3 -m json.tool > loadtest/stage22_alert_test.txt

# 5. HPA config
kubectl get hpa go-service-hpa -n go-service -o yaml > loadtest/stage22_hpa_config.txt
kubectl describe hpa go-service-hpa -n go-service > loadtest/stage22_hpa_describe.txt

# 6. HPA timeline + load test
# Запустить фоновый сбор (см. Шаг 6.1 выше)
# Запустить locust на 3 минуты (см. Шаг 6.2 выше)
# Остановить сбор и сохранить (см. Шаг 6.3 выше)
```

---

## Риски, ограничения и блокеры

### Риски

| Риск | Влияние | Mitigation |
|---|---|---|
| Port-forward на ingress не выдерживает 500 RPS | RPS ниже ожидаемого, HPA может не сработать | Использовать прямой `port-forward svc/go-service 8081:80` для POST, если Ingress — bottleneck |
| Metrics-server задерживает CPU-метрики | HPA не видит рост CPU, не масштабирует | Проверить `kubectl top pods` до прогона; задержка до 30с нормальна |
| Redis не успевает обрабатывать 15 быстрых POST | Ответы 503, счётчики аномалий не увеличиваются | Увеличить интервал между POST (например, 0.5с); если ошибка — зафиксировать и продолжить |
| Z-score не определяет RPS=9999 как аномалию | Счётчик аномалий не растёт, алерт не срабатывает | Проверить логи Pod'ов: `kubectl logs -l app=go-service --tail=50`; если база нестабильна — подождать стабилизации |
| Minikube недостаточно ресурсов для 800 пользователей | Поды OOMKilled, p95 высокий | Уменьшить `-u` до 500; зафиксировать факт |
| Grafana API возвращает ошибку авторизации | Дашборды не доступны через API | Проверить логин/пароль: `admin/admin` (из `grafana-values.yaml`) |
| Prometheus scrape interval 15s + evaluation 15s | Алерт может сработать через 30-45с, не мгновенно | Увеличить wait до 90с в случае сомнения |

### Блокеры

| Блокер | Статус | Решение |
|---|---|---|
| Minikube не запущен | Проверяется в пререквизитах | `minikube start` |
| Namespace `go-service` не существует | Проверяется в пререквизитах | `kubectl apply -f k8s/namespace.yaml` |
| Prometheus/Grafana не установлены | Проверяется в пререквизитах | `helm install prometheus ...`, `helm install grafana ...` |
| Port 9090/3000/8080 заняты | Проверяется в пререквизитах | Завершить занимающие процессы или использовать другие порты |
| Ingress NGINX не работает | Проверяется в пререквизитах | `minikube addons enable ingress` |

### Альтернативы и принятые решения

| Решение | Обоснование |
|---|---|
| Прямые curl к Prometheus API вместо UI | Автоматизируемо, легко парсится, сохраняется в JSON-файл |
| Port-forward вместо NodePort | Работает на macOS с Docker driver без настройки firewall |
| 15 аномальных POST вместо большего числа | Минимальный объём для проверки; если 15 недостаточно — увеличить |
| 3-минутный прогон вместо 5 минут | Этап 22 — проверка, а не нагрузочное тестирование; 3 минут достаточно для HPA реакции (обычно 2–3 цикла за 5 мин) |
| Сохранение JSON-дампов API | Позволяет верифицировать результаты постфактум без доступа к кластеру |

---

## Изменяемые файлы

| Файл | Действие |
|---|---|
| `loadtest/stage22_*.txt` | **Созданы** — результаты всех проверок |
| `loadtest/stage22_*.json` | **Созданы** — JSON-дампы API Prometheus и Grafana |
| `loadtest/stage22_locust.log` | **Создан** — лог прогона Locust |
| `loadtest/stage22_hpa_timeline.txt` | **Создан** — таймлайн HPA и CPU |
| `loadtest/stage22_hpa_analysis.txt` | **Создан** — анализ масштабирования |
| `loadtest/stage22_results.txt` | **Создан** — итоговый файл результатов |
| `loadtest/stage22_screenshot_*.png` | **Созданы** (ручные) — скриншоты UI |

---

## Зависимости

- Все предыдущие этапы (01–21) должны быть `completed`.
- Ключевые зависимости: этапы 08, 09, 10, 11, 12, 14, 16, 19, 21.

---

## Неизменяемые файлы

- `k8s/` — все YAML-манифесты и Helm-values.
- `internal/` — весь Go-код.
- `loadtest/locustfile.py` — сценарий нагрузочного теста.
- `docs/plan.md`, `docs/state.md` — обновляются **после** выполнения этапа субагентом `stage-tester`.
