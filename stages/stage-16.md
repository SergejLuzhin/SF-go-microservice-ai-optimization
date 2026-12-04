# Этап 16: Итоговый прогон не менее 1 000 RPS

**Статус:** `pending`
**Предшествующие этапы:** 01–15 — `completed`
**Зависимые этапы:** 17 — README (использует результаты этапа)

---

## 1. Цель и границы этапа

Запустить итоговый нагрузочный прогон через `port-forward` с целью ≥ 1 000 успешных `POST /metrics` в секунду на устойчивом интервале (1 минута после разгона). Сохранить полную статистику Locust, данные HPA и счётчик аномалий Prometheus для итогового отчёта.

**Целевые метрики:**
- ≥ 1 000 успешных `POST /metrics` в секунду (за выбранный 60-секундный интервал, не пиковая секунда).
- p95 задержки POST, доля ошибок, количество обнаруженных аномалий.
- Состояние HPA (текущие реплики, события масштабирования).

**Границы:**
- Использовать существующие YAML-манифесты, Go-код, сценарий Locust без изменений кода.
- Единственное изменение — параметры запуска `locust` (число пользователей, rate спавна).
- Не менять HPA, Deployment, Service, Ingress, ConfigMap, Redis.
- Не модифицировать `locustfile.py`.
- Использовать тот же подход, что в этапе 14: `port-forward` на Ingress-контроллер (не прямой порт-forward на Pod).

**Не входит в этап:**
- Создание или модификация Go-кода.
- Создание или модификация Kubernetes-манифестов.
- Настройка Grafana/Alertmanager (только чтение метрик из Prometheus API).
- Оформление README (этап 17).
- Тесты на отказ или chaos-тестирование.

---

## 2. Связанные файлы, пакеты и зависимости

### Существующие (не изменяются)

| Файл / Ресурс | Роль |
|---|---|
| `loadtest/locustfile.py` | Сценарий: `MetricsUser` с `post_metric` (вес 3) и `get_analyze` (вес 1), `wait_time = between(0.5, 2.0)` |
| `loadtest/requirements.txt` | `locust>=2.0.0` |
| `k8s/deployment.yaml` | Deployment `go-service`, readiness `/healthz`, `resources.requests.cpu: 50m` |
| `k8s/hpa.yaml` | HPA `go-service-hpa`, CPU target 70%, minReplicas 2, maxReplicas 5 |
| `k8s/service.yaml` | ClusterIP: port 80 → targetPort 8080 |
| `k8s/ingress.yaml` | Ingress NGINX, rewrite-target `/`, все пути → `go-service:80` |
| `k8s/configmap.yaml` | `REDIS_ADDR`, `PORT: 8080`, `CACHE_ENABLED: true` |
| `k8s/redis-secret.yaml` | Секрет пароля Redis |

### Зависимости от предыдущих этапов (обязательны)

- Этап 08: Minikube запущен, ingress и metrics-server включены.
- Этап 09: Deployment + Service + Ingress применены, реплики готовы.
- Этап 10: HPA создан, CPU metrics-server доступен.
- Этап 11: Prometheus установлен, скрейп метрик Go-сервиса настроен.
- Этап 13: Locust установлен, сценарий проверен.
- Этап 14: Опыт прогона через `port-forward` — 800 пользователей, 467 POST/с, 0 ошибок.
- Этап 15: Redis настроен (`maxmemory 64mb`, `volatile-lru`), `pprof` подключён.

---

## 3. Расчёт параметров прогона

### Расчёт числа пользователей

Исходные данные (из этапа 14):
- 800 пользователей → 467 успешных POST/с.
- Один пользователь: `wait_time = between(0.5, 2.0)`, средний wait ≈ 1.25 с.
- Вес задач: 3 POST : 1 GET → доля POST = 0.75.
- Частота POST на пользователя = `1 / 1.25 × 0.75 = 0.6 POST/с`.
- Коэффициент реального throughput: `467 / (800 × 0.6) = 0.973` (port-forward практически не теряет).

Для целевых 1 000 POST/с:
```
Пользователи = 1 000 / 0.6 = ~1 667 → округляем до 1 700
```

**Параметры запуска:**

| Параметр | Значение | Обоснование |
|---|---|---|
| `-u` (число пользователей) | 1 700 | `1 000 / 0.6 ≈ 1 667` |
| `-r` (spawn rate) | 100 | Разгон за ~17 секунд |
| `--run-time` | 4m | 4 минуты: 1 мин разгон + 1 мин устойчивый интервал + запас на завершение |
| `-H` (URL) | `http://127.0.0.1:8080` | Port-forward на Ingress-контроллер (тот же, что в этапе 14) |

### Выбор интерфейса доступа

**Решение: `port-forward` на Ingress-контроллер** (тот же подход, что в этапе 14).

Обоснование:
- В этапе 14 port-forward использовался напрямую на `svc/ingress-nginx-controller` (порт 8080:80) и выдержал 800 пользователей, 186 915 запросов, 0 ошибок.
- На macOS с docker driver Ingress не работает напрямую; port-forward — единственный доступный путь.
- Прямой port-forward на `svc/go-service` (как указано в state.md) тоже возможен, но порт-forward на Ingress-контроллер даёт более точную симуляцию production-доступа через Ingress.
- Если на практике port-forward становится bottleneck (p95 резко растёт), использовать прямой порт-forward на `svc/go-service` как fallback — зафиксировать в отчёте.

---

## 4. Пошаговый план реализации

### Шаг 1: Предварительная проверка кластера

1. **Проверить готовность Pod'ов:**

```bash
kubectl get pods -n go-service
```

**Ожидаемый результат:**
- `go-service` — минимум 2/2 Ready (базовый уровень после HPA).
- `redis-master` — 1/1 Ready.
- Ingress-контроллер: `pod` в `ingress-nginx` — Ready.

2. **Проверить HPA:**

```bash
kubectl get hpa go-service-hpa -n go-service
```

**Ожидаемый результат:** колонка `CPU` показывает фактический процент (не `<unknown>`), `Target` = `70%`.

3. **Проверить доступность Ingress:**

```bash
kubectl port-forward svc/ingress-nginx-controller -n ingress-nginx 8080:80 &
INGRESS_PF_PID=$!
sleep 3
curl -s http://127.0.0.1:8080/healthz
```

**Ожидаемый результат:** `{"status":"ok"}` (HTTP 200).

4. **Получить базовые значения:**

```bash
kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'
kubectl top pods -n go-service -l app=go-service --no-headers
```

Зафиксировать текущее число реплик и CPU.

**Критерий PASS Шага 1:** Все Pod'ы Ready, HPA показывает CPU, `/healthz` отвечает 200.

---

### Шаг 2: Запуск port-forward для Prometheus

```bash
kubectl port-forward svc/prometheus-server 9090:80 -n go-service &
PROM_PID=$!
```

Этот форвард нужен для проверки счётчиков Prometheus до, во время и после прогона.

---

### Шаг 3: Фиксация начальных метрик (pre-run baseline)

1. **Число реплик:**

```bash
REPLICAS_BEFORE=$(kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}')
echo "REPLICAS_BEFORE=$REPLICAS_BEFORE"
```

2. **CPU каждого Pod:**

```bash
kubectl top pods -n go-service -l app=go-service --no-headers
```

Сохранить в `loadtest/_baseline_stage16.txt`.

3. **Счётчик Prometheus — принятые метрики:**

```bash
BASELINE_ACCEPTED=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
echo "BASELINE_ACCEPTED=$BASELINE_ACCEPTED"
```

4. **Счётчик Prometheus — аномалии:**

```bash
BASELINE_ANOMALIES=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_anomalies_detected_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
echo "BASELINE_ANOMALIES=$BASELINE_ANOMALIES"
```

5. **Записать baseline-файл:**

```bash
cat > loadtest/_baseline_stage16.txt <<EOF
=== Этап 16: Baseline ===
Timestamp: $(date -u +%Y-%m-%dT%H:%M:%SZ)
REPLICAS_BEFORE=$REPLICAS_BEFORE
BASELINE_ACCEPTED=$BASELINE_ACCEPTED
BASELINE_ANOMALIES=$BASELINE_ANOMALIES
EOF

kubectl top pods -n go-service -l app=go-service --no-headers >> loadtest/_baseline_stage16.txt
```

---

### Шаг 4: Настройка параметров прогона Locust

**Целевые параметры (расчёт из раздела 3):**

```bash
NUM_USERS=1700
SPAWN_RATE=100
RUN_TIME="4m"
```

Если port-forward не справляется (p95 > 500 мс или много ошибок на этапе разгона):
- Fallback: `NUM_USERS=1200`, `SPAWN_RATE=80`.
- Ещё один fallback (прямой port-forward на сервис):
  ```bash
  # Убить предыдущий port-forward
  kill $INGRESS_PF_PID 2>/dev/null
  kubectl port-forward svc/go-service -n go-service 8082:80 &
  # Изменить -H на http://127.0.0.1:8082
  ```

**Переменная окружения в теле POST:** `LOCUST_RPS=50.0` (по умолчанию из `locustfile.py`, не менять).

---

### Шаг 5: Выполнить прогон Locust

```bash
NUM_USERS=1700
SPAWN_RATE=100
RUN_TIME="4m"

locust -f loadtest/locustfile.py \
    --headless \
    -u $NUM_USERS \
    -r $SPAWN_RATE \
    -H http://127.0.0.1:8080 \
    --run-time $RUN_TIME \
    --csv=loadtest/ \
    --print-stats \
    2>&1 | tee loadtest/locust_stage16.log
```

**Параметры:**
- `--headless` — без веб-интерфейса.
- `-u 1700` — виртуальных пользователей.
- `-r 100` — спавн 100 пользователей/с.
- `-H http://127.0.0.1:8080` — Ingress через port-forward.
- `--run-time 4m` — 4 минуты (разгон + 1+ мин устойчивый интервал).
- `--csv=loadtest/` — сохранить CSV-результаты.
- `--print-stats` — вывод статистики в консоль.
- Вывод в `loadtest/locust_stage16.log`.

**Параллельный мониторинг (в отдельном терминале или tmux-сессии):**

```bash
while true; do
    echo "=== $(date -u +%H:%M:%S) ==="
    kubectl get hpa go-service-hpa -n go-service
    kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'
    kubectl top pods -n go-service -l app=go-service --no-headers 2>/dev/null
    echo ""
    sleep 15
done 2>&1 | tee loadtest/_hpa_monitor_stage16.log
```

**Критерий PASS Шага 5:** Прогон завершается без аварийного падения Locust (exit code 0), лог сохраняется.

---

### Шаг 6: Сбор результатов после прогона

1. **Статистика из лога Locust:**

```bash
# Итоговая таблица — найти строки после "-- run time limit reached"
grep -A 30 "limit reached\|Shutting down\|Response time percentiles" loadtest/locust_stage16.log
```

Записать из итоговой таблицы (после завершения прогона):
- POST `/metrics`: `# reqs`, `# fails`, `Avg`, `Med`, `Min`, `Max`, `req/s`.
- POST `/metrics`: процентили `50%`, `90%`, `95%`, `99%`.
- GET `/analyze`: аналогично.

2. **Число реплик после прогона:**

```bash
REPLICAS_AFTER=$(kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}')
echo "REPLICAS_AFTER=$REPLICAS_AFTER"
```

3. **HPA описание (события масштабирования):**

```bash
kubectl describe hpa go-service-hpa -n go-service > loadtest/hpa_describe_stage16.txt
```

4. **Текущие поды:**

```bash
kubectl get pods -n go-service -l app=go-service -o wide > loadtest/pods_stage16.txt
```

5. **CPU после прогона:**

```bash
kubectl top pods -n go-service -l app=go-service --no-headers > loadtest/_cpu_after_stage16.txt
```

6. **Счётчики Prometheus после прогона:**

```bash
POST_AFTER=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
echo "POST_AFTER=$POST_AFTER"

ANOMALIES_AFTER=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_anomalies_detected_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
echo "ANOMALIES_AFTER=$ANOMALIES_AFTER"
```

7. **Прирост счётчиков:**

```bash
DELTA_ACCEPTED=$(echo "$POST_AFTER - $BASELINE_ACCEPTED" | bc)
DELTA_ANOMALIES=$(echo "$ANOMALIES_AFTER - $BASELINE_ANOMALIES" | bc)
echo "DELTA_ACCEPTED=$DELTA_ACCEPTED"
echo "DELTA_ANOMALIES=$DELTA_ANOMALIES"
```

8. **Агрегированный отчёт:**

```bash
cat > loadtest/_report_stage16.txt <<EOF
=== Этап 16: Итоговый прогон ≥ 1 000 RPS ===
Timestamp: $(date -u +%Y-%m-%dT%H:%M:%SZ)

--- Baseline ---
REPLICAS_BEFORE=$REPLICAS_BEFORE
BASELINE_ACCEPTED=$BASELINE_ACCEPTED
BASELINE_ANOMALIES=$BASELINE_ANOMALIES

--- Результаты Locust ---
[вставить из grep выше]

--- После прогона ---
REPLICAS_AFTER=$REPLICAS_AFTER
POST_AFTER=$POST_AFTER
ANOMALIES_AFTER=$ANOMALIES_AFTER
DELTA_ACCEPTED=$DELTA_ACCEPTED
DELTA_ANOMALIES=$DELTA_ANOMALIES

--- HPA Events ---
[первая часть kubectl describe hpa]
EOF
```

**Критерий PASS Шага 6:** Все данные собраны, файлы сохранены в `loadtest/`.

---

## 5. Критерии приёмки

### 5.1 Основные критерии

| № | Критерий | Порог | Источник |
|---|---|---|---|
| 1 | Успешные POST /metrics за устойчивый интервал | ≥ 1 000 /с | Locust stats_history (секция Aggregated, POST) |
| 2 | p95 задержки POST | < 500 мс | Locust итогова таблица, колонка 95% |
| 3 | Доля успешных запросов | ≥ 99% | Locust: success / (success + failure) |
| 4 | Счётчик аномалий | Зафиксирован фактический | Prometheus: `go_service_anomalies_detected_total` |
| 5 | Состояние HPA | Зафиксировано: реплики, события | `kubectl describe hpa` |

### 5.2 Определение устойчивого интервала

**Интервал:** последние 60 секунд стабильного состояния (после того как все 1 700 пользователей достигли целевой скорости).

**Как определить:**
- Открыть `loadtest/stats_history_*.csv`.
- Найти первые 3-5 строк, где `User Count` стабилен на уровне ≥ 1 600 (все пользователи разогнаны).
- Взять **среднее** `Requests/s` для POST `/metrics` из этих строк.
- Если среднее ≥ 1 000 — критерий 1 выполнен.

**Альтернативный способ (из лога Locust):**
- В логе `locust_stage16.log` после фразы `All users spawned` смотреть строки `req/s` для POST `/metrics`.
- Взять среднее за последние 60 секунд до `Run time limit reached`.

### 5.3 Негативные сценарии

| Сценарий | Действие |
|---|---|
| Скорость < 1 000 POST/с | Зафиксировать фактический. Проверить, не уперлись ли в port-forward (p95 > 1000 мс). Если p95 маленький (≤ 50 мс) —瓶颈 в другом месте (Redis, Go-сервис). Попробовать fallback с 2 000 пользователей. |
| p95 > 500 мс | Проверить логи Pod'ов: `kubectl logs -n go-service deployment/go-service --tail=200`. Если Redis 503 — проверить Redis. Если GC-паузы — это Go-сервис (после этапа 15 pprof уже подключён, но не через Ingress). |
| Доля успешных < 99% | Проанализировать код ошибок из `loadtest/result_failures.csv`. 502/503 — проблема Ingress или Pod. 4xx — проблема приложения. Зафиксировать тип ошибок. |
| HPA не масштабирует (реплики = 2) | Зафиксировать CPU. Если CPU < 35m (70% от 50m request) — HPA работает корректно, нагрузка не достигла CPU-порога. Зафиксировать и продолжить приёмку по остальным критериям. |
| Port-forward разрывает соединения | Fallback: использовать прямой порт-forward на `svc/go-service`: `kubectl port-forward svc/go-service -n go-service 8082:80`, изменить `-H` на `http://127.0.0.1:8082`. |
| Locust падает с ошибкой | Записать ошибку, проверить доступность Ingress (`curl http://127.0.0.1:8080/healthz`), проверить нагрузку на Minikube (`minikube status`). |

---

## 6. Команды проверки

### 6.1 Полный набор команд

```bash
# === ПРОВЕРКА КЛАСТЕРА ===
kubectl get pods -n go-service
kubectl get hpa go-service-hpa -n go-service
curl -s http://127.0.0.1:8080/healthz

# === BASELINE ===
REPLICAS_BEFORE=$(kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}')
BASELINE_ACCEPTED=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")

# === ПРОГОН LOCUST (запустить в терминале 1) ===
locust -f loadtest/locustfile.py \
    --headless \
    -u 1700 \
    -r 100 \
    -H http://127.0.0.1:8080 \
    --run-time 4m \
    --csv=loadtest/ \
    --print-stats \
    2>&1 | tee loadtest/locust_stage16.log

# === МОНИТОРИНГ (запустить в терминале 2) ===
while true; do
    echo "=== $(date) ==="
    kubectl get hpa go-service-hpa -n go-service
    kubectl get deploy go-service -n go-service -o jsonpath='{.status.replicas}'
    kubectl top pods -n go-service -l app=go-service --no-headers 2>/dev/null
    echo ""
    sleep 15
done

# === ПОСЛЕ ПРОГОНА ===
# HPA описание
kubectl describe hpa go-service-hpa -n go-service > loadtest/hpa_describe_stage16.txt

# Поды
kubectl get pods -n go-service -l app=go-service -o wide > loadtest/pods_stage16.txt

# CPU
kubectl top pods -n go-service -l app=go-service --no-headers > loadtest/_cpu_after_stage16.txt

# Prometheus счётчики
POST_AFTER=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
ANOMALIES_AFTER=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_anomalies_detected_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")

# Итоговая статистика Locust
grep -A 30 "Response time percentiles" loadtest/locust_stage16.log
```

### 6.2 Парсинг stats_history для устойчивого интервала

```bash
# Найти строки stats_history где User Count стабилен
tail -n 100 loadtest/stats_history_1*.csv | \
  awk -F',' '$2 >= 1600 && $3 == "Aggregated" && $5 > 0 {sum += $5; count++} END {print "Avg req/s over stable interval:", sum/count}'
```

---

## 7. Возможные проблемы и решения

| Проблема | Вероятность | Решение |
|---|---|---|
| Port-forward не выдерживает 1 700 одновременных соединений | Высокая | Fallback: использовать прямой `kubectl port-forward svc/go-service -n go-service 8082:80` и изменить `-H` на `http://127.0.0.1:8082`. Или: `kubectl port-forward` на Ingress-контроллер, но с уменьшенным числом пользователей (1 200–1 500) и документировать это как ограничение. |
| Minikube исчерпывает CPU/RAM (OOM, медленные поды) | Средняя | `minikube start --cpus=4 --memory=8g` (пересоздать кластер). Запустить прогон повторно. |
| HPA не успевает масштабироваться за 4 минуты | Низкая | HPA проверяет каждые 15 секунд, rollout ~30 секунд на реплику. За 4 минуты возможно 2–3 цикла (2→3→4→5). Если не успевает — зафиксировать. |
| Redis становится bottleneck | Низкая | Redis в одном Pod, один клиент на реплику Go. Проверить логи: `kubectl logs redis-master -n go-service --tail=100`. |
| Metrics-server задерживает CPU-метрики | Низкая | `kubectl top pods` показывает `<unknown>` — HPA не видит рост CPU. Проверить: `minikube addons enable metrics-server`. |
| Счётчик `go_service_anomalies_detected_total` не найден в Prometheus | Средняя | Имя метрики может отличаться. Проверить доступные метрики: `curl 'http://127.0.0.1:9090/api/v1/label/__name__/values' | grep anomaly`. Использовать фактическое имя. |

---

## 8. Артефакты, сохраняемые после этапа

| Файл | Содержание |
|---|---|
| `loadtest/locust_stage16.log` | Полный stdout/stderr прогона Locust |
| `loadtest/requests_total_*.csv` | Агрегированная статистика Locust |
| `loadtest/stats_history_*.csv` | Статистика по интервалам (таймлайн RPS/задержек) |
| `loadtest/result_stats.csv` | Итоговые статистики всех типов запросов |
| `loadtest/result_failures.csv` | Детали отказов (статус-коды) |
| `loadtest/hpa_describe_stage16.txt` | Вывод `kubectl describe hpa` с событиями масштабирования |
| `loadtest/pods_stage16.txt` | Состояние Pod'ов после прогона |
| `loadtest/_cpu_after_stage16.txt` | CPU Pod'ов после прогона |
| `loadtest/_baseline_stage16.txt` | Baseline-метрики до прогона |
| `loadtest/_report_stage16.txt` | Агрегированный отчёт по этапy |
| `loadtest/_hpa_monitor_stage16.log` | Лог мониторинга HPA во время прогона |

---

## 9. Не делать

- ❌ Не изменять `locustfile.py` — только параметры командной строки `locust`.
- ❌ Не изменять Go-код (`cmd/server/main.go`, `internal/...`).
- ❌ Не изменять Kubernetes-манифесты (`k8s/*.yaml`).
- ❌ Не изменять `go.mod`, `go.sum`, `Dockerfile`.
- ❌ Не пересоздавать Minikube-кластер без критической необходимости.
- ❌ Не запускать параллельные тесты с другими параметрами — один прогон.
- ❌ Не использовать `kubectl scale` для ручного масштабирования.
- ❌ Не считать GET-запросы в метрику POST RPS.
- ❌ Не считать пиковую секунду (одну строку из `stats_history`) как результат — только среднее за ≥ 60 секунд.
- ❌ Не добавлять комментарии в Go-код.
- ❌ Не запускать `go test`, `go build`, `gofmt` — этап не изменяет код (проверки Go-кода не применяются).

---

## 10. Вопросы и нерешённые детали

**Вопрос 1: Порт-forward vs Ingress**
- Контекст: В этапе 14 port-forward использовался напрямую на `svc/go-service` (8081:80) без Ingress, потому что docker driver macOS не поддерживает Ingress корректно.
- Альтернатива A: `port-forward svc/ingress-nginx-controller -n ingress-nginx 8080:80` — ближе к production, но может быть bottleneck.
- Альтернатива B: `port-forward svc/go-service -n go-service 8081:80` — проверено в этапе 14, 186 915 запросов, 0 ошибок.
- **Решение:** Использовать альтернативу A (Ingress) как основной путь, как в этапе 14. Если порт-forward не справляется — fallback на альтернативу B. Зафиксировать в отчёте.

**Вопрос 2: Имя метрики аномалий в Prometheus**
- Контекст: Имя счётчика аномалий определяется в `internal/metrics/prometheus_collector.go` и может отличаться от `go_service_anomalies_detected_total`.
- Действие: Перед прогоном выполнить `curl 'http://127.0.0.1:9090/api/v1/label/__name__/values' | grep anomaly` для точного имени. Если имя отличается — использовать фактическое.

---

## STATUS: READY

**Путь файла:** `stages/stage-16.md`

**Краткая сводка:**
- Цель: прогон ≥ 1 000 успешных POST /metrics в секунду через `port-forward` на Ingress.
- Параметры: 1 700 пользователей, spawn rate 100/с, 4 минуты.
- Подход: тот же `port-forward`, что в этапе 14 (на Ingress-контроллер, порт 8080:80).
- Сохраняемые артефакты: 11 файлов в `loadtest/` (лог Locust, CSV, HPA, baseline, CPU, отчёт).
- Не требует изменений кода или манифестов.
- Критерий приёмки: ≥ 1 000 POST/с за устойчивый 60-секундный интервал (среднее, не пик).
- Fallback-план: при bottleneck port-forward — использовать прямой порт-forward на `svc/go-service` с уменьшенным числом пользователей.
