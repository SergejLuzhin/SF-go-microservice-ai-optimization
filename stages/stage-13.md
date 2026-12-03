# Этап 13: Сценарий Locust и короткая проверка

## 1. Цель и границы этапа

Написать сценарий нагрузочного тестирования на **Locust** и выполнить короткий прогон (10–30 пользователей, 5–10 секунд) через Ingress в Minikube. Проверить, что трафик проходит, POST-запросы фиксируются в аналитике сервиса и Prometheus, а результаты Locust содержат фактический RPS, количество ошибок и p95.

**Границы:**
- Создание директории `loadtest/` с двумя файлами: `locustfile.py` и `requirements.txt`.
- Запуск короткого прогона Locust в headless-режиме.
- Проверка данных в Prometheus и доступности GET /analyze.
- Не менять Go-код, YAML-манифесты, конфигурацию кластера.

## 2. Связанные файлы и зависимости

### Создаваемые файлы
| Файл | Назначение |
|---|---|
| `loadtest/locustfile.py` | Сценарий Locust: класс `MetricsUser`, задачи `post_metric` и `get_analyze` |
| `loadtest/requirements.txt` | Зависимость: `locust>=2.0.0` |

### Существующие зависимости (не изменяются)
| Компонент | Роль |
|---|---|
| Ingress `go-service-ingress` (класс nginx) | Точка входа в кластер; перенаправляет `/` → `go-service:80` |
| Service `go-service` (ClusterIP, port 80 → targetPort 8080) | Балансировка между двумя репликами Pod |
| POST `GET /metrics` (Prometheus-эндпоинт) | `go_service_metrics_accepted_total`, `go_service_anomalies_total`, `go_service_post_duration_seconds` |
| GET `/analyze` | Аналитика (rolling average + z-score) |
| GET `/healthz` | Проверка работоспособности сервиса |

### API-контракт (из `internal/http/server.go`, `internal/http/metrics_request.go`)
- **POST `/metrics`** — тело JSON:
  ```json
  {"timestamp": "2026-01-15T10:30:00Z", "cpu": 50.0, "rps": 100.0}
  ```
  Возврат: `{"accepted":true,"anomaly":false}` (код 200) или `{"error":"..."}` (код 400/503).
- **GET `/analyze`** — возврат JSON: `{"prediction":<float>,"isAnomaly":<bool>,"windowSize":<int>,"isWarmup":<bool>}` (код 200) или `{"error":"no data"}` (код 404).
- **GET `/metrics`** — Prometheus text-format (counter + histogram).
- **GET `/healthz`** — `{"status":"ok"}` (код 200).

## 3. Пошаговый план реализации

### Шаг 1: Проверить доступность Minikube и Ingress

1. Убедиться, что кластер и сервисы работают:
   ```bash
   kubectl get pods -n go-service
   ```
   Должны быть готовы: `go-service` (2 реплики), `redis-master`, `prometheus-server`, `grafana`.

2. Получить URL Ingress-контроллера:
   ```bash
   minikube service go-service-ingress --url -n go-service
   ```
   Или через ingress:
   ```bash
   kubectl get ingress -n go-service -o jsonpath='{.items[0].status.loadBalancer.ingress[0].ip}'
   ```
   Результат — IP или hostname, который будет передан в Locust через флаг `-H` (или переменную окружения).

3. Протестировать базовую доступность через Ingress (curl):
   ```bash
   curl -s <INGRESS_URL>/healthz
   # Ожидаемый ответ: {"status":"ok"}
   ```

### Шаг 2: Создать директорию `loadtest/`

```bash
mkdir -p loadtest
```

### Шаг 3: Создать `loadtest/requirements.txt`

Содержимое файла:
```
locust>=2.0.0
```

Установить зависимости (если ещё не установлено):
```bash
pip install -r loadtest/requirements.txt
```

### Шаг 4: Создать `loadtest/locustfile.py`

Файл содержит один класс пользователя `MetricsUser`, наследующий `User` из пакета `locust`.

**Структура файла:**

```python
import json
import os
import time
from locust import HttpUser, task, between
```

#### 4a. Класс `MetricsUser(HttpUser)`

- **`host`** — берётся из переменной окружения `LOCUST_HOST` (обязательная), либо из аргумента командной строки `-H`.
- **`wait_time`** — `between(0.5, 2.0)` — пауза между задачами для умеренной нагрузки.

#### 4b. Задача `post_metric` (decorated with `@task`)

- Метод: `def post_metric(self):`
- Генерирует валидный JSON-пакет:
  - `timestamp` — текущее время в формате RFC 3339 (`time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())`).
  - `cpu` — константа `50.0`.
  - `rps` — значение из переменной окружения `LOCUST_RPS` (по умолчанию `50.0`).
- Выполняет:
  ```python
  response = self.client.post("/metrics", json={"timestamp": ts, "cpu": cpu, "rps": rps})
  ```
- **Не должно** проверять статус-код на 200 (Locust сам считает 4xx/5xx как ошибки).

#### 4c. Задача `get_analyze` (decorated with `@task`)

- Метод: `def get_analyze(self):`
- Выполняет:
  ```python
  self.client.get("/analyze")
  ```
- Служит для проверки доступности GET /analyze и замера кэша.

#### 4d. Расстановка весов задач

- `post_metric` — вес 3 (`@task(3)`)
- `get_analyze` — вес 1 (`@task(1)`)

Это означает, что на каждые 4 вызова 3 будут POST и 1 GET.

#### 4e. Полный файл `loadtest/locustfile.py`

```python
import json
import os
import time
from locust import HttpUser, task, between


class MetricsUser(HttpUser):
    wait_time = between(0.5, 2.0)

    def post_metric(self):
        ts = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        body = {
            "timestamp": ts,
            "cpu": 50.0,
            "rps": float(os.environ.get("LOCUST_RPS", "50.0")),
        }
        self.client.post("/metrics", json=body)

    def get_analyze(self):
        self.client.get("/analyze")
```

### Шаг 5: Выполнить короткий прогон Locust

**Команда запуска:**
```bash
locust -f loadtest/locustfile.py \
    --headless \
    -u <число_пользователей> \
    -r <rate_спавна> \
    -H <INGRESS_URL> \
    --run-time <секунды> \
    --csv=loadtest/result \
    --expect-workers=0
```

**Рекомендуемые параметры для короткого прогона:**
- `-u 10` — 10 виртуальных пользователей
- `-r 2` — спавн 2 пользователей в секунду
- `-H <INGRESS_URL>` — URL Ingress (из Шага 1)
- `--run-time 15s` — 15 секунд работы

Пример:
```bash
locust -f loadtest/locustfile.py --headless -u 10 -r 2 -H http://<IP> --run-time 15s --csv=loadtest/result
```

**Вывод Locust содержит (необходимо зафиксировать):**
- Total RPS (фактический, не число пользователей)
- Number of requests (общее число)
- Number of failures (количество ошибок)
- Avg response time, Min, Max
- Median и 95-й процентиль (p95)
- Текущие числа успешных запросов

### Шаг 6: Проверить результаты в Prometheus

После прогона Locust проверить, что счётчик `go_service_metrics_accepted_total` увеличился:

```bash
kubectl port-forward svc/prometheus-server 9090:80 -n go-service &
```

Затем в отдельной оболочке:
```bash
curl -s http://localhost:9090/api/v1/query?query=go_service_metrics_accepted_total | python3 -m json.tool
```

Или через Grafana Proxy API (если доступен):
```bash
curl -s http://localhost:30091/api/datasources/proxy/1/api/v1/query?query=go_service_metrics_accepted_total
```

**Ожидаемый результат:** значение `go_service_metrics_accepted_total` увеличилось примерно на число успешных POST-запросов от Locust (10 пользователей × ~15 секунд × частота задач ≈ 40–60 POST-запросов).

### Шаг 7: Проверить GET /analyze

```bash
curl -s <INGRESS_URL>/analyze
```

**Ожидаемый результат:** JSON с полями `prediction`, `isAnomaly`, `windowSize`, `isWarmup`. `windowSize` должен быть больше 0 (после прогона Locust данные появились).

### Шаг 8: Проверить p95 гистограмму в Prometheus

```bash
curl -s 'http://localhost:9090/api/v1/query?query=histogram_quantile(0.95,sum(rate(go_service_post_duration_seconds_bucket[1m]))by(le))' | python3 -m json.tool
```

**Ожидаемый результат:** значение задержки в секундах (порядка миллисекунд — доля секунды).

## 4. Критерии приёмки

### Обязательные
1. **Файлы созданы:** `loadtest/locustfile.py` и `loadtest/requirements.txt` существуют и корректны.
2. **Локальный запуск сценария:** `locust -f loadtest/locustfile.py` (не headless) запускается без ошибок импорта.
3. **Короткий прогон завершается:** Прогон `-u 10 -r 2 --run-time 15s` через Ingress завершается без аварийных падений Locust.
4. **Locust-статистика:** В выводе (и CSV) есть: фактический RPS (Success/s), общее число requests, число ошибок, p95.
5. **Prometheus-счётчик увеличился:** `go_service_metrics_accepted_total` после прогона больше, чем до прогона (на число успешных POST).
6. **GET /analyze возвращает данные:** Ответ содержит поля `prediction`, `isAnomaly`, `windowSize`, `isWarmup`.

### Что НЕ считается приёмкой (нарушения из docs/plan.md)
- Число пользователей Locust (10) перепутано с RPS.
- К успешным POST прибавлены GET-запросы или ошибки.
- RPS из JSON-тела (`LOCUST_RPS=50.0`) выдан за фактический трафик.

## 5. Команды проверки

### 5.1 Проверка синтаксиса Python
```bash
python3 -c "import py_compile; py_compile.compile('loadtest/locustfile.py', doraise=True)"
```

### 5.2 Проверка установки зависимостей
```bash
pip install -r loadtest/requirements.txt --dry-run 2>&1 | grep -i locust
```

### 5.3 Проверка доступности Ingress
```bash
curl -s -o /dev/null -w "%{http_code}" <INGRESS_URL>/healthz
# Ожидаемый ответ: 200
```

### 5.4 Короткий прогон Locust (основная проверка)
```bash
locust -f loadtest/locustfile.py --headless -u 10 -r 2 -H <INGRESS_URL> --run-time 15s
```

Фиксировать из вывода:
- `Total requests` — общее число HTTP-запросов
- `Success/s` — фактический RPS по успешным запросам
- `Failure/s` — RPS по ошибкам
- `Average Response Time`, `Median Response Time`, `Min`, `Max`
- `50%`, `66%`, `75%`, `80%`, `90%`, `95%`, `99%`, `99.1%`, `99.9%` (процентили)

### 5.5 Проверка Prometheus
```bash
kubectl port-forward svc/prometheus-server 9090:80 -n go-service &
sleep 5
curl -s 'http://localhost:9090/api/v1/query?query=go_service_metrics_accepted_total' | python3 -m json.tool
```

### 5.6 Проверка GET /analyze
```bash
curl -s <INGRESS_URL>/analyze | python3 -m json.tool
```

### 5.7 Проверка p95 гистограммы
```bash
curl -s 'http://localhost:9090/api/v1/query?query=histogram_quantile(0.95,sum(rate(go_service_post_duration_seconds_bucket[1m]))by(le))' | python3 -m json.tool
```

## 6. Риски, ограничения и блокеры

| Риск | Вероятность | Mitigation |
|---|---|---|
| Ingress-IP недоступен из хост-машины (Minikube driver=docker) | Средняя | Использовать `minikube service go-service-ingress --url -n go-service` для получения URL, или `kubectl port-forward` на ingress-контроллер. |
| Redis не отвечает под нагрузкой → 503 ошибки | Низкая | Короткий прогон (10 пользователей) не создаст нагрузку на Redis; Redis standalone в одном Pod. |
| Prometheus scrape lag → метрики ещё не появились | Низкая | Подождать 1 scrape-цикл (обычно 15 секунд) после прогона. |
| Locust не установлен локально | Высокая | Установить через `pip install -r loadtest/requirements.txt`. Если Python/pip недоступен — использовать `minikube ssh` или Docker-контейнер с Locust. |
| HPA не успевает отреагировать на нагрузку за 15 секунд | Информативно | Этап 13 — короткая проверка, HPA не проверяется на масштабирование (это этап 14). |
| p95 из гистограммы Prometheus может быть 0, если данных мало | Низкая | Прогон в 15 секунд создаст достаточное число запросов для гистограммы. |

### Блокеры (не обнаружено)
- Все компоненты кластера (Go-service, Redis, Prometheus, Ingress) работают (этапы 01–12 completed).
- API-контракт POST /metrics и GET /analyze стабилен, без изменений с этапа 01.
- Блокировочных решений не требуется.

## 7. Формат вывода CSV Locust (для последующих этапов)

При запуске с `--csv=loadtest/result` Locust создаст три файла:
- `loadtest/result_<timestamp>.csv` — результаты каждого запроса (fields: `timestamp`, `request_type`, `name`, `response_time`, `status_code`, `response_length`)
- `loadtest/requests_total_*.csv` — агрегированные totals
- `loadtest/stats_history_*.csv` — статистика по интервалам

Эти данные могут быть использованы на этапах 14, 16 и 17 для сравнительного анализа.

## 8. Важные замечания по сценарию

### Почему `wait_time = between(0.5, 2.0)`
- Равномерное распределение между 0.5 и 2.0 секундами обеспечивает умеренную нагрузку.
- При 10 пользователях и 3:1 вес POST:GET каждый пользователь отправляет примерно 1 POST каждые 2–8 секунд (с учётом веса 3 и wait_time).
- За 15 секунд один пользователь сделает примерно 2–6 POST-запросов.
- Общее число POST за прогон: ~10 × (15/4) × (3/4) ≈ 40–50 (с учётом веса задач).

### Почему `LOCUST_RPS=50.0` в теле
- Значение `rps` в JSON-теле — это **симуляция** показателя IoT-устройства, а не реальный трафик.
- Фактический RPS определяется числом пользователей Locust и `wait_time`, а не этим полем.
- Это различие важно для корректной интерпретации результатов (см. критерии приёмки).

### Безопасность
- Сценарий не содержит секретов (пароли Redis не нужны — запросы идут через Ingress).
- CSV-файл с результатами содержит только метрики задержек и статус-кодов.
