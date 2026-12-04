# Этап 14: Пятиминутный прогон 500 RPS через Minikube

## 1. Цель и границы этапа

Запустить пятиминутный нагрузочный прогон через Ingress в Minikube с целью ~500 успешных POST /metrics в секунду после разгона. Проверить работу HPA (рост до ≥4 реплик), метрики задержки (p95 < 50 мс) и долю успешных запросов (≥ 99%). Сохранить результаты Locust и вывод HPA/Deployment для последующего отчёта.

**Границы:**
- Использовать существующие YAML-манифесты, Go-код, сценарий Locust без изменений.
- Единственное изменение — параметры запуска Locust (число пользователей, rate спавна).
- Не менять CPU target HPA, min/max реплики, запросы/лимиты CPU в Deployment.
- Не использовать `kubectl scale` для ручного масштабирования.
- Не модифицировать `locustfile.py` — только параметры командной строки `locust`.

**Не входит в этап:** профилирование (этап 15), итоговый прогон 1000 RPS (этап 16), оформление README (этап 17).

---

## 2. Связанные файлы и зависимости

### Существующие (не изменяются)
| Файл / Ресурс | Роль |
|---|---|
| `loadtest/locustfile.py` | Сценарий: `MetricsUser` с `post_metric` (вес 3) и `get_analyze` (вес 1), `wait_time = between(0.5, 2.0)` |
| `loadtest/requirements.txt` | `locust>=2.0.0` |
| `k8s/deployment.yaml` | Deployment `go-service`, 2 реплики, readiness `/healthz`, `resources.requests.cpu: 50m` |
| `k8s/hpa.yaml` | HPA `go-service-hpa`, CPU target 70%, minReplicas 2, maxReplicas 5 |
| `k8s/service.yaml` | ClusterIP: port 80 → targetPort 8080 |
| `k8s/ingress.yaml` | Ingress NGINX, rewrite-target `/`, все пути → `go-service:80` |
| `k8s/configmap.yaml` | `REDIS_ADDR`, `PORT: 8080`, `CACHE_ENABLED: true` |
| `k8s/redis-secret.yaml` | Секрет пароля Redis |

### Зависимости от предыдущих этапов (обязательны)
- Этап 08: Minikube запущен, ingress и metrics-server включены.
- Этап 09: Deployment + Service + Ingress применены, 2 реплики готовы.
- Этап 10: HPA создан, CPU metrics-server доступен (`kubectl top pods` не `<unknown>`).
- Этап 13: Locust установлен, сценарий проверен, Ingress доступен через `kubectl port-forward`.

---

## 3. Пошаговый план реализации

### Шаг 1: Предварительная проверка кластера

1. Проверить готовность всех компонентов:
   ```bash
   kubectl get pods -n go-service
   ```
   **Ожидаемый результат:**
   - `go-service` — 2/2 Ready
   - `redis-master` — 1/1 Ready
   - `prometheus-server` — 1/1 Ready (если установлен Helm-чарт)
   - `grafana` — 1/1 Ready

2. Проверить HPA:
   ```bash
   kubectl get hpa go-service-hpa -n go-service
   ```
   **Ожидаемый результат:** колонка `CPU` показывает фактический процент (не `<unknown>`), `Target` = `70%`.

3. Проверить доступность Ingress:
   ```bash
   # На macOS с Minikube driver=docker:
   kubectl port-forward svc/ingress-nginx-controller -n ingress-nginx 8080:80 &
   sleep 3
   curl -s http://127.0.0.1:8080/healthz
   ```
   **Ожидаемый результат:** `{"status":"ok"}` (код 200).
   Зафиксировать порт форварда (в примере 8080).

4. Получить текущее число реплик и CPU:
   ```bash
   kubectl get deploy go-service -n go-service -o jsonpath='{.spec.replicas}'
   kubectl top pods -n go-service -l app=go-service
   ```
   Зафиксировать базовые значения до старта нагрузки.

**Критерий PASS Шага 1:** Все Pod'ы Ready, HPA показывает CPU, `/healthz` отвечает 200.

---

### Шаг 2: Запуск port-forward для Prometheus (параллельно)

```bash
kubectl port-forward svc/prometheus-server 9090:80 -n go-service &
PROM_PID=$!
```

Этот форвард нужен для проверки счётчиков Prometheus до, во время и после прогона.

---

### Шаг 3: Фиксация начальных метрик (pre-run baseline)

1. Зафиксировать число реплик:
   ```bash
   REPLICAS_BEFORE=$(kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}')
   ```

2. Зафиксировать CPU каждого Pod:
   ```bash
   kubectl top pods -n go-service -l app=go-service --no-headers
   ```

3. Зафиксировать счётчик Prometheus:
   ```bash
   curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' | python3 -m json.tool
   ```
   Записать значение `value[1]` как `BASELINE_ACCEPTED`.

---

### Шаг 4: Настройка параметров прогона Locust

Цель — ~500 успешных POST /metrics в секунду.

**Расчёт:**
- `wait_time = between(0.5, 2.0)` → средний wait ≈ 1.25 с.
- Вес задач: 3 POST : 1 GET → доля POST на пользователя ≈ 3/4 = 0.75.
- Частота POST на одного пользователя ≈ 1 / 1.25 × 0.75 ≈ 0.6 POST/с.
- Для ~500 POST/с необходимо ≈ 500 / 0.6 ≈ **830 пользователей**.

**Параметры запуска:**
```bash
NUM_USERS=800
SPAWN_RATE=50          # спавн 50 пользователей/с (разгон за ~16 секунд)
RUN_TIME="5m"          # 5 минут
```

Если на практике 800 пользователей не достигают 500 POST/с (из-за задержек Ingress, Redis и т.д.), увеличить до 1000.

**Переменная окружения в теле POST:**
- `LOCUST_RPS=50.0` (по умолчанию) — просто значение-симуляция, не влияет на фактический трафик.

---

### Шаг 5: Выполнить прогон Locust

```bash
locust -f loadtest/locustfile.py \
    --headless \
    -u $NUM_USERS \
    -r $SPAWN_RATE \
    -H http://127.0.0.1:8080 \
    --run-time $RUN_TIME \
    --csv=loadtest/ \
    --print-stats \
    2>&1 | tee loadtest/locust_stage14.log
```

**Параметры:**
- `--headless` — без веб-интерфейса.
- `-u 800` — 800 виртуальных пользователей.
- `-r 50` — спавн 50 пользователей/с (разгон занимает ~16 секунд).
- `-H http://127.0.0.1:8080` — URL Ingress (через port-forward).
- `--run-time 5m` — 5 минут.
- `--csv=loadtest/` — сохранить результаты в CSV.
- `--print-stats` — выводить статистику в stdout.
- Вывод перенаправляется в `loadtest/locust_stage14.log`.

**Во время прогона (параллельно, в отдельном терминале или tmux):**

Мониторинг HPA каждые 15 секунд:
```bash
while true; do
    echo "=== $(date) ==="
    kubectl get hpa go-service-hpa -n go-service
    kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'
    kubectl top pods -n go-service -l app=go-service --no-headers 2>/dev/null
    echo ""
    sleep 15
done
```

**Критерий PASS Шага 5:** Прогон завершается без аварийного падения Locust, лог сохраняется.

---

### Шаг 6: Сбор результатов после прогона

1. **Результаты Locust** — прочитать из лога или CSV:
   ```bash
   grep "^Total$" loadtest/locust_stage14.log -A 20
   # или из CSV:
   cat loadtest/requests_total_*.csv
   ```
   Зафиксировать:
   - `Total req/s` — общий RPS
   - `Success req/s` — успешные POST/с (целевая метрика)
   - `Failure req/s` — ошибки/с
   - `Response Time (Avg)`, `Median`, `Min`, `Max`
   - `50%`, `95%` (p95), `99%` — процентили задержки

2. **Число реплик после прогона:**
   ```bash
   REPLICAS_AFTER=$(kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}')
   kubectl get hpa go-service-hpa -n go-service
   kubectl get pods -n go-service -l app=go-service -o wide
   ```

3. **CPU каждого Pod после прогона:**
   ```bash
   kubectl top pods -n go-service -l app=go-service --no-headers
   ```

4. **Счётчик Prometheus:**
   ```bash
   curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' | python3 -m json.tool
   ```
   Сравнить с `BASELINE_ACCEPTED` — прирост должен быть ≈ 500 × 300 = ~150 000.

5. **Сохранить полный вывод HPA:**
   ```bash
   kubectl describe hpa go-service-hpa -n go-service > loadtest/hpa_describe_stage14.txt
   ```

6. **Сохранить состояние Deployment:**
   ```bash
   kubectl get deploy go-service -n go-service -o yaml > loadtest/deployment_stage14.txt
   ```

**Критерий PASS Шага 6:** Все данные собраны, файлы сохранены в `loadtest/`.

---

## 4. Критерии приёмки

### 4.1 Основной прогон

| # | Проверка | Порог | PASS / FAIL |
|---|---|---|---|
| 1 | Фактические успешные POST /metrics | ≈ 500 /с (допуск ±20%, т.е. 400–600) | |
| 2 | p95 задержки POST | < 50 мс | |
| 3 | Число готовых реплик (max за прогон) | ≥ 4 | |
| 4 | Доля успешных запросов | ≥ 99% | |

### 4.2 Детализация каждой проверки

**Проверка 1: ~500 успешных POST/с**
- Источник: столбец `Success req/s` из вывода Locust (за период после полного разгона, не считая первые 20 секунд).
- Допуск ±20%: от 400 до 600 POST/с. Если фактический RPS ниже 400 — FAIL, но зафиксировать результат.

**Проверка 2: p95 < 50 мс**
- Источник: колонка `95%` из вывода Locust (секция POST `/metrics`).
- Если p95 > 50 мс — FAIL, но записать фактическое значение для отчёта.

**Проверка 3: Рост до ≥ 4 реплик**
- Источник: `kubectl get deploy go-service` — максимальное значение `.status.replicas` за время прогона.
- Важно: считать только **готовые** (Ready) реплики, не `desired` из HPA.
- HPA должен был отреагировать на нагрузку: проверить `kubectl describe hpa` — наличие событий `AbleToScale` и `ScaledUp`.
- **Не засчитывать** ручное масштабирование (`kubectl scale`) или желаемое число реплик без фактического Ready-статуса.

**Проверка 4: Доля успешных ≥ 99%**
- Источник: `Success req/s` и `Failure req/s` из Locust.
- Формула: `success / (success + failure) × 100%`.
- Если < 99% — FAIL, записать фактический процент и тип ошибок.

### 4.3 Негативные сценарии

| Сценарий | Действие |
|---|---|
| HPA не масштабирует (реплики = 2 весь прогон) | Зафиксировать CPU каждого Pod. Если средний CPU < 70% × request — HPA работает корректно, нагрузка недостаточна для CPU-триггера. Если CPU > 70% — возможная задержка реакции HPA (до 30 секунд на проверку + до 2 минут на rollout). Зафиксировать таймлайн и перейти к Шагу 7. |
| p95 > 50 мс | Зафиксировать фактический p95. Проверить, нет ли ошибок 5xx в логах Pod'ов (`kubectl logs`). Если ошибки — проверить Redis (`kubectl logs redis-master`). Зафиксировать и продолжить. |
| Доля успешных < 99% | Проанализировать код ошибки из `Failure/s`. 502/503 — проблема Ingress или Pod'а. 4xx — проблема приложения. Зафиксировать. |
| Locust падает с ошибкой | Записать ошибку, проверить доступность Ingress (`curl http://127.0.0.1:8080/healthz`), проверить нагрузку на Minikube (`minikube status`). |

---

## 5. План действий при проблемах

### Ситуация A: HPA не реагирует (реплики не растут)

1. **Сверить CPU с request:**
   ```bash
   # CPU request = 50m из deployment.yaml
   # Проверить фактический CPU:
   kubectl top pods -n go-service -l app=go-service --no-headers
   ```

2. **Оценить:**
   - CPU target = 70% от 50m = **35m на Pod**.
   - Если средний CPU на Pod < 35m — HPA не должен масштабировать. Это нормально, но значит, что 800 пользователей не создают достаточную CPU-нагрузку.
   - Если средний CPU > 35m и реплики не растут — задержка реакции HPA (нормально для 1–2 циклов проверки).

3. **Если CPU слишком низкий для HPA-триггера (но целевой RPS достигнут):**
   - Не менять HPA-цель.
   - Зафиксировать: RPS достигнут, но CPU недостаточно для масштабирования.
   - Это информативный результат, а не ошибка.

4. **Если CPU request слишком высокий и HPA никогда не сработает:**
   - Вариант: снизить CPU request до 25m (70% от 25m = 17.5m — легче достичь).
   - Но это **выходит за рамки этапа** — зафиксировать как рекомендацию для последующих этапов.
   - В рамках этапа — просто зафиксировать факт и продолжить приёмку по остальным критериям.

### Ситуация B: p95 > 50 мс

1. Проверить, не является ли причина единичными slow-запросами (Redis latency, GC pauses).
2. Проверить логи Pod'ов:
   ```bash
   kubectl logs -n go-service deployment/go-service --tail=100
   ```
3. Если Redis не отвечает (503), проверить Redis:
   ```bash
   kubectl exec -n go-service deploy/redis-master -- redis-cli ping
   ```
4. Зафиксировать фактическое p95 — это результат, а не блок.

### Ситуация C: Доля успешных < 99%

1. Проанализировать статус-коды ошибок из CSV Locust:
   ```bash
   grep ",5" loadtest/response_time_*.csv | cut -d',' -f5 | sort | uniq -c
   ```
2. 502 Bad Gateway — проблема Ingress (backend не отвечает, Pod не готов).
3. 503 Service Unavailable — сервис сам возвращает 503 (Redis недоступен).
4. 4xx — проблема валидации данных.
5. Зафиксировать тип ошибок и продолжить приёмку.

---

## 6. Команды проверки

### 6.1 Перед прогоном

```bash
# 1. Состояние кластера
kubectl get pods -n go-service

# 2. HPA статус
kubectl get hpa go-service-hpa -n go-service

# 3. Доступность Ingress
curl -s -o /dev/null -w "HTTP %{http_code}\n" http://127.0.0.1:8080/healthz

# 4. Базовые реплики и CPU
kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'
kubectl top pods -n go-service -l app=go-service --no-headers

# 5. Базовый Prometheus-счётчик
curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])"
```

### 6.2 Основной прогон

```bash
locust -f loadtest/locustfile.py \
    --headless \
    -u 800 \
    -r 50 \
    -H http://127.0.0.1:8080 \
    --run-time 5m \
    --csv=loadtest/ \
    --print-stats \
    2>&1 | tee loadtest/locust_stage14.log
```

### 6.3 После прогона

```bash
# 1. Итоговая статистика из лога
grep -A 25 "^Name\|^Total\|^Aggregated" loadtest/locust_stage14.log

# 2. Максимальное число реплик
kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'

# 3. HPA описание (события масштабирования)
kubectl describe hpa go-service-hpa -n go-service

# 4. Текущие реплики и поды
kubectl get pods -n go-service -l app=go-service -o wide

# 5. CPU после прогона
kubectl top pods -n go-service -l app=go-service --no-headers

# 6. Prometheus счётчик
curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total'

# 7. Сохранение артефактов
kubectl describe hpa go-service-hpa -n go-service > loadtest/hpa_describe_stage14.txt
kubectl get deploy go-service -n go-service -o yaml > loadtest/deployment_stage14.txt
```

### 6.4 Проверка Go-кода (не требуется)

Этап не меняет Go-код, YAML-манифесты или конфигурацию. Команды `gofmt`, `go build ./...`, `go test ./...` **не применяются**.

---

## 7. Артефакты, сохраняемые после этапа

| Файл | Содержание |
|---|---|
| `loadtest/locust_stage14.log` | Полный stdout/stderr прогона Locust |
| `loadtest/requests_total_*.csv` | Агрегированная статистика Locust |
| `loadtest/stats_history_*.csv` | Статистика по интервалам (таймлайн RPS/задержек) |
| `loadtest/hpa_describe_stage14.txt` | Вывод `kubectl describe hpa` с событиями масштабирования |
| `loadtest/deployment_stage14.txt` | YAML Deployment после прогона |

---

## 8. Риски, ограничения и блокеры

| Риск | Вероятность | Mitigation / Последствия |
|---|---|---|
| 800 пользователей создают слишком много нагрузки на Minikube (OOM, медленные поды) | Средняя | Minikube по умолчанию имеет 2 CPU и 4 ГБ RAM (этап 08). Нагрузка 800 пользователей может исчерпать ресурсы. Mitigation: если поды начинают OOMKilled — снизить пользователей до 500 и зафиксировать. |
| Port-forward на ingress-nginx-controller не выдерживает 500 RPS | Средняя | `kubectl port-forward` — односоединение, может стать bottleneck. Если p95 аномально высокий только через port-forward, а прямой доступ к Ingress недоступен (macOS docker driver), зафиксировать как ограничение окружения. |
| HPA не успевает масштабироваться за 5 минут | Низкая | HPA проверяет каждые 15 секунд, rollout занимает ~30 секунд на реплику. За 5 минут возможно 2–3 цикла масштабирования (2→3→4→5). Если не успевает — зафиксировать. |
| Redis становится bottleneck под нагрузкой | Низкая | Redis в одном Pod, один клиент на реплику Go. Если Redis не успевает, Pod возвращает 503. Проверить логи Redis: `kubectl logs redis-master`. |
| Metrics-server задерживает CPU-метрики | Низкая | HPA опирается на metrics-server. Если метрики задерживаются, HPA не видит рост CPU. Проверить `kubectl top pods` до и после прогона. |
| `wait_time = between(0.5, 2.0)` создаёт меньше RPS, чем ожидалось | Средняя | Каждый пользователь генерирует ~0.6 POST/с. 800 пользователей ≈ 480 POST/с в идеале. Фактический RPS может быть ниже из-за задержек сети, Ingress и Redis. Зафиксировать фактический. |

### Блокеры

| Блокер | Статус | Решение |
|---|---|---|
| Minikube не запущен | Проверяется на Шаге 1 | Запустить `minikube start` с достаточными ресурсами |
| Ingress не отвечает на `/healthz` | Проверяется на Шаге 1 | Проверить `kubectl get pods -n ingress-nginx`, перезапустить контроллер |
| HPA не показывает CPU (<unknown>) | Проверяется на Шаге 1 | Убедиться, что metrics-server включён: `minikube addons enable metrics-server` |
| Locust не установлен | Низкая | `pip install -r loadtest/requirements.txt` |
| Namespace `go-service` не существует | Низкая | `kubectl create namespace go-service` и `kubectl apply -f k8s/` |

---

## 9. Формулы и расчёты

### Расчёт пользователей для целевого RPS

```
Средний wait_time = (0.5 + 2.0) / 2 = 1.25 с
Доля POST = 3 / (3 + 1) = 0.75
Частота POST на пользователя = 1 / 1.25 × 0.75 = 0.6 POST/с
Пользователи для 500 POST/с = 500 / 0.6 = ~833 → берём 800 (ближайшее круглое число)
```

### Расчёт CPU-триггера HPA

```
CPU request на Pod = 50m (из deployment.yaml)
CPU target = 70% × 50m = 35m
HPA масштабирует, когда средний CPU на Pod > 35m
```

### Расчёт доли успешных запросов

```
success_rate = success_count / (success_count + failure_count) × 100%
Цель: ≥ 99%
```

---

## 10. Итоговый отчёт

По завершении этапа записать в `docs/plan.md` статус `completed` и в `docs/state.md`:
- Фактический RPS (успешные POST/с за устойчивый интервал).
- p95 задержки POST.
- Максимальное число готовых реплик.
- Доля успешных запросов.
- События HPA (число масштабирований, таймлайн).
- Любые аномалии и принятые решения.
- Ссылки на сохранённые артефакты в `loadtest/`.
