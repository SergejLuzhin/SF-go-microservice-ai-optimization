# Этап 23: Повторить нагрузочные измерения

**Статус:** `pending`
**Источник этапа:** `refactor-plan.md`, раздел 23
**Предшествующие этапы:** 18–22 — `completed`
**Следующий этап:** 24 — Повторить сравнение кэша и профилирование

---

## 1. Цель и границы этапа

Повторить нагрузочные измерения так, чтобы измеряемая операция — **только `POST /metrics`**, без смешивания GET-запросов. Выполнить два прогона через Ingress и зафиксировать результат по каждой цели из `docs/plan.md` с честным статусом `PASS` / `FAIL` / `NOT_RUN`.

### Прогоны

| Прогон | Цель | Длительность | Интервал замера |
|---|---|---|---|
| Run A | ~500 успешных POST/с | 5 минут измерения | все 5 минут после разгона |
| Run B | ≥1 000 успешных POST/с | ~3 минуты | заранее выбранный устойчивый интервал ≥60 секунд |

### Цели из `docs/plan.md`, по которым выносятся статусы

1. Около 500 успешных POST/с в течение 5 минут (Run A).
2. p95 задержки POST < 50 мс.
3. Доля успешных запросов ≥ 99% (под нагрузкой).
4. Рост до 4+ готовых реплик через HPA (на этапах 14/22 уже подтверждён `PASS`; на этом этапе — зафиксировать фактическое поведение под текущей нагрузкой, не подменять результатами прошлых этапов).
5. Отдельный устойчивый прогон ≥ 1 000 успешных POST/с за интервал ≥ 60 секунд (Run B).

### Определение нагрузки (обязательное, из `docs/plan.md`)

Нагрузка — **фактические успешные `POST /metrics` в секунду за интервал измерения**. Не допускается:
- поле `RPS` из тела JSON-запроса Locust;
- пиковая секунда (одна строка `stats_history`);
- сумма POST + GET;
- число сгенерированных запросов;
- среднее за весь прогон вместо устойчивого интервала (для Run A — наоборот, среднее за весь прогон после разгона и есть требуемый метrik; пиковые значения фиксируются отдельно и не подменяют среднее).

### Границы этапа

- Единственный новый файл сценария — `loadtest/locustfile_post_only.py`. Существующий `loadtest/locustfile.py` **не менять** (он используется для смешанного сценария и этапа 24).
- Изменений Go-кода, манифестов `k8s/`, `go.mod`, `Dockerfile` — нет.
- GET `/analyze` в измеряемые прогоны **не включать**. Кэш-сравнение — этап 24. При необходимости — один короткий отдельный GET-прогон вне замера (опционально, для контроля доступности маршрута), его результаты не участвуют в расчёте POST-скорости.
- Рабочее дерево: есть пользовательское изменение `loadtest/stage22_hpa_timeline.txt` — **не перезаписывать и не трогать** файлы `stage22_*`. Все артефакты этапа — с префиксом `stage23_*`.
- Git-команды, изменяющие состояние, запрещены.

### Не входит в этап

- Сравнение кэша с включённым/выключенным Redis и повторное профилирование (этап 24).
- Изменение конфигурации Prometheus (`scrape_interval`) — известная проблема этапа 22, этот этап её не исправляет.
- Скриншоты UI (ручная работа; при невыполнении — `NOT_RUN`).

---

## 2. Связанные файлы, пакеты и зависимости

### Существующие (не изменяются)

| Файл / Ресурс | Роль |
|---|---|
| `loadtest/locustfile.py` | Существующий смешанный сценарий (`post_metric` вес 3 + `get_analyze` вес 1). Только как образец формата тела POST. |
| `loadtest/requirements.txt` | `locust>=2.0.0` |
| `k8s/ingress.yaml` | NGINX Ingress, исправлен на этапе 19: приложение получает исходные пути (`/metrics` → POST-обработчик). |
| `k8s/deployment.yaml` | Deployment `go-service`, readiness `/healthz`, `resources.requests.cpu: 50m` |
| `k8s/hpa.yaml` | HPA `go-service-hpa`: CPU 70%, min 2, max 5 |
| `k8s/configmap.yaml` | `REDIS_ADDR`, `PORT: 8080`, `CACHE_ENABLED: true` |
| `loadtest/stage22__stats_history.csv` | Образец формата `stats_history` Locust (1-секундные строки, колонки `Timestamp,User Count,Type,Name,Requests/s,...,Total Request Count,...`) — используется для расчёта устойчивого интервала. |
| `loadtest/stage22_results.txt` | Образец итогового отчёта и источник фактических параметров прогона этапа 22. |
| `loadtest/locust_stage16.log`, `loadtest/_report_stage16.txt` | Подход этапа 16 к расчёту устойчивого интервала и baseline-метрикам Prometheus. |

### Имена метрик Prometheus (проверены на этапе 22, уточнить перед прогоном)

- `go_service_metrics_accepted_total` — счётчик успешных POST.
- `go_service_anomalies_detected_total` — счётчик аномалий (имя уточнить через `curl 'http://127.0.0.1:9090/api/v1/label/__name__/values' | grep anomaly`, если запрос вернул пусто).

### Окружение стенда (факт по `docs/state.md`, `README.md`)

- Minikube (driver: docker), namespace `go-service`, Redis (bitnami, standalone), Prometheus + Alertmanager, Grafana, HPA.
- Доступ к приложению: `kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80` → `http://localhost:8080` (Ingress).
- Prometheus API: `kubectl port-forward svc/prometheus-server -n go-service 9090:80`.

### Предположения (проверить перед прогоном, не факты)

- Кластер поднят, реплики приложения и Redis готовы; HPA в базовом состоянии (2 реплики, CPU не `<unknown>`). Если нет — поднять стенд по `README.md` без пересоздания кластера.
- Locust установлен (`pip install -r loadtest/requirements.txt`), Python 3 доступен.

---

## 3. Подготовка отдельного сценария (шаг 1 refactor-plan)

Создать **новый** файл `loadtest/locustfile_post_only.py`. Требования к сценарию:

- Только одна задача: `POST /metrics` с валидным телом.
- Тело запроса — тот же формат, что в существующем `locustfile.py`: `timestamp` (RFC 3339, UTC), `cpu` (float, [0,100]), `rps` (float, из `LOCUST_RPS`, по умолчанию `50.0`).
- `wait_time = between(0.5, 2.0)` — как в существующем сценарии, чтобы расчёты числа пользователей были сопоставимы с этапами 14/16.
- Никаких GET-задач.
- Идентификаторы только на английском, без комментариев (правило `AGENTS.md`).

Эталонное содержимое (реализация может отличаться деталями, но семантика — эта):

```python
import os
import time

from locust import HttpUser, between, task


class MetricsOnlyUser(HttpUser):
    wait_time = between(0.5, 2.0)

    @task
    def post_metric(self):
        ts = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        body = {
            "timestamp": ts,
            "cpu": 50.0,
            "rps": float(os.environ.get("LOCUST_RPS", "50.0")),
        }
        self.client.post("/metrics", json=body)
```

### Расчёт числа пользователей (POST-only)

Средний цикл пользователя: `wait ≈ 1.25 с` + время ответа (по данным этапов 14/16/22 — единицы мс под нагрузкой). Эффективная частота ≈ `1 / 1.27 ≈ 0.79 POST/с` на пользователя.

| Прогон | Целевая скорость | Расчёт | Пользователи | С запасом |
|---|---|---|---|---|
| Run A | ~500 POST/с | 500 / 0.79 ≈ 633 | 650 | 650 |
| Run B | ≥1 000 POST/с | 1 000 / 0.79 ≈ 1 266 | 1 300 | 1 400 |

Расчёт стартовый: фактическая скорость определяется прогоном и корректируется **не более одного раза** по данным первого прогона (увеличением числа пользователей, а не «подгонкой» метрик). Итоговые параметры обоих прогонов зафиксировать в `loadtest/stage23_results.txt`.

---

## 4. Пошаговый план

### Шаг 0. Проверка рабочего дерева и стенда

```bash
git status --short
```

Убедиться, что пользовательское изменение `loadtest/stage22_hpa_timeline.txt` не затронуто. Все дальнейшие записи — только в файлы `stage23_*` и новый `loadtest/locustfile_post_only.py`.

```bash
kubectl config current-context
minikube status
kubectl get pods -n go-service
kubectl get hpa go-service-hpa -n go-service
kubectl get pods -n ingress-nginx
```

Ожидание: все поды Ready; HPA показывает CPU-метрику (не `<unknown>`); базовое число реплик `go-service` — 2 (если HPA оставил 5 после этапа 22 — зафиксировать и решить: дождаться масштабирования вниз по stabilization window либо начать с текущего состояния, зафиксировав его в baseline).

### Шаг 1. Port-forward'ы и проверка маршрутов через Ingress

```bash
kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80 &
kubectl port-forward svc/prometheus-server -n go-service 9090:80 &
sleep 3
curl -s http://127.0.0.1:8080/healthz
curl -s -X POST http://127.0.0.1:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-12-04T10:00:00Z","cpu":45.0,"rps":10.0}'
curl -s http://127.0.0.1:8080/analyze
```

Ожидание: `/healthz` — 200; POST — 200 (маршрутизация после этапа 19); GET `/analyze` — 200. Записать вывод в `loadtest/stage23_prelights.txt`.

Уточнить имя счётчика аномалий:

```bash
curl -s 'http://127.0.0.1:9090/api/v1/label/__name__/values' | python3 -m json.tool | grep -i 'go_service' > loadtest/stage23_metric_names.txt
```

### Шаг 2. Smoke-прогон нового сценария (короткий)

```bash
cd loadtest
locust -f locustfile_post_only.py \
    --headless \
    -u 20 -r 10 \
    -H http://127.0.0.1:8080 \
    --run-time 30s \
    --csv=stage23_smoke_ \
    --print-stats 2>&1 | tee stage23_smoke.log
```

Ожидание: только строка `POST /metrics`, 0 ошибок, разумная задержка. Это проверка сценария, не замер. Файлы `stage23_smoke_*` оставить как артефакт.

### Шаг 3. Baseline перед Run A

```bash
cat > loadtest/stage23_baseline_runA.txt <<EOF
=== Этап 23 Run A baseline ===
Timestamp: $(date -u +%Y-%m-%dT%H:%M:%SZ)
EOF
kubectl get deploy go-service -n go-service -o wide >> loadtest/stage23_baseline_runA.txt
kubectl get pods -n go-service -l app=go-service --no-headers >> loadtest/stage23_baseline_runA.txt
kubectl top pods -n go-service -l app=go-service --no-headers >> loadtest/stage23_baseline_runA.txt
kubectl get hpa go-service-hpa -n go-service >> loadtest/stage23_baseline_runA.txt
BASELINE_ACCEPTED_A=$(curl -s 'http://127.0.0.1:9090/api/v1/query?query=go_service_metrics_accepted_total' \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['data']['result'][0]['value'][1])")
echo "BASELINE_ACCEPTED_A=$BASELINE_ACCEPTED_A" >> loadtest/stage23_baseline_runA.txt
```

### Шаг 4. Run A — ~500 POST/с × 5 минут

Запуск Locust (терминал 1):

```bash
cd loadtest
locust -f locustfile_post_only.py \
    --headless \
    -u 650 -r 50 \
    -H http://127.0.0.1:8080 \
    --run-time 6m \
    --csv=stage23_runA_ \
    --print-stats 2>&1 | tee stage23_runA_locust.log
```

Пояснение: `--run-time 6m` при spawn-rate 50 даёт ~13 с разгона и ~5 м 45 с устойчивой фазы; интервал замера — первые полные 5 минут после выхода User Count на 650 (границы зафиксировать по `Timestamp` в `stage23_runA_stats_history.csv`).

Параллельный мониторинг HPA (терминал 2), по образцу этапа 22:

```bash
while true; do
  echo "=== $(date -u +%Y-%m-%dT%H:%M:%SZ) ==="
  kubectl get hpa go-service-hpa -n go-service --no-headers
  kubectl get deploy go-service -n go-service -o jsonpath='{.status.readyReplicas}{" ready / "}{.status.replicas}{" desired\n"}'
  sleep 15
done 2>&1 | tee loadtest/stage23_runA_hpa_timeline.txt
```

Сразу после прогона:

```bash
kubectl describe hpa go-service-hpa -n go-service > loadtest/stage23_runA_hpa_describe.txt
kubectl get pods -n go-service -l app=go-service -o wide > loadtest/stage23_runA_pods.txt
kubectl top pods -n go-service -l app=go-service --no-headers >> loadtest/stage23_runA_pods.txt
```

### Шаг 5. Расчёт метрик Run A

Данные — из `loadtest/stage23_runA_stats_history.csv` (строки `POST,/metrics`) и `loadtest/stage23_runA_stats.csv`:

1. **Скорость за 5 минут:** взять 300 подряд идущих секунд после выхода User Count на целевое значение; среднее `Total Request Count` (POST) между первой и последней секундой интервала, делить на 300. Записать формулу и числа.
2. **Среднее за весь прогон после разгона** — отдельно (не смешивать с пиковыми значениями).
3. **Пик** — максимальное значение `Requests/s` в строке POST — зафиксировать отдельно как справочное.
4. **p95:** из `stage23_runA_stats.csv`, строка `POST /metrics`, колонка `95%` (итоговый перцентиль за весь прогон). Дополнительно — p95 по строкам `stats_history` в интервале замера (по колонке `95%`), записать оба значения с пояснением, какое является основным (итоговый из `stats.csv`).
5. **Доля успехов:** `1 - Failure Count / Request Count` из `stage23_runA_stats.csv` (строка POST).
6. **Контроль по Prometheus:** `DELTA_ACCEPTED_A = POST_AFTER_A - BASELINE_ACCEPTED_A`; средняя скорость по счётчику = `DELTA_ACCEPTED_A / длительность`. Сравнить со скоростью Locust (расхождение — зафиксировать).
7. **Готовые реплики:** из `stage23_runA_hpa_timeline.txt` — минимум/максимум `ready` за прогон и события `SuccessfulRescale` из `stage23_runA_hpa_describe.txt`.

Сохранить расчёты в `loadtest/stage23_runA_report.txt`.

### Шаг 6. Пауза и стабилизация перед Run B

Дождаться снижения CPU и (по возможности) возврата HPA к базовому числу реплик; зафиксировать `kubectl get hpa` и `kubectl top pods` в `loadtest/stage23_baseline_runB.txt` с тем же baseline-запросом счётчика `go_service_metrics_accepted_total` (`BASELINE_ACCEPTED_B`). Пауза не менее 2–3 минут, чтобы интервал Run B не наследовал нагрузку Run A.

### Шаг 7. Run B — ≥1 000 POST/с, устойчивый интервал ≥60 с

```bash
cd loadtest
locust -f locustfile_post_only.py \
    --headless \
    -u 1400 -r 100 \
    -H http://127.0.0.1:8080 \
    --run-time 3m30s \
    --csv=stage23_runB_ \
    --print-stats 2>&1 | tee stage23_runB_locust.log
```

Параллельный мониторинг HPA:

```bash
while true; do
  echo "=== $(date -u +%Y-%m-%dT%H:%M:%SZ) ==="
  kubectl get hpa go-service-hpa -n go-service --no-headers
  kubectl get deploy go-service -n go-service -o jsonpath='{.status.readyReplicas}{" ready / "}{.status.replicas}{" desired\n"}'
  sleep 15
done 2>&1 | tee loadtest/stage23_runB_hpa_timeline.txt
kubectl describe hpa go-service-hpa -n go-service > loadtest/stage23_runB_hpa_describe.txt
kubectl get pods -n go-service -l app=go-service -o wide > loadtest/stage23_runB_pods.txt
kubectl top pods -n go-service -l app=go-service --no-headers >> loadtest/stage23_runB_pods.txt
```

### Шаг 8. Выбор устойчивого интервала Run B (до расчёта — заранее по данным, зафиксировать выбор)

Интервал выбирается **до** вынесения вердикта, по правилам:

1. В `stage23_runB_stats_history.csv` строки `POST,/metrics`.
2. Отбросить разгон: строки, где `User Count` < 1400.
3. Выбрать **не менее 60 подряд идущих секунд** с наивысшим стабильным уровнем `Requests/s` (стабильность — разброс соседних секунд без одиночных выбросов; не брать интервалы, включающие провалы долей секунд с 0 запросов).
4. Сохранить выбранные строки интервала как отдельный артефакт: `loadtest/stage23_runB_stable_window.csv`.
5. Скорость = среднее `Requests/s` (или разность `Total Request Count` на границах, делённая на длительность) по выбранным строкам. Формулу и числа записать в `loadtest/stage23_runB_report.txt`.

Пример awk-проверки (границы подставить фактические):

```bash
awk -F',' '$4 == "/metrics" && $3 == "POST" && $1 >= START_TS && $1 <= END_TS {sum += $5; n++} END {print "stable POST/s:", sum/n, "samples:", n}' \
  loadtest/stage23_runB_stats_history.csv
```

### Шаг 9. Итоговый отчёт и статусы целей

Создать `loadtest/stage23_results.txt` по образцу `stage22_results.txt`:

- условия стенда (кластер, реплики baseline, HPA, версия сценария);
- точные команды запуска обоих прогонов (дословно);
- таблица целей со статусами:

| # | Цель | Метрика | Статус | Артефакты |
|---|---|---|---|---|
| 1 | ~500 успешных POST/с × 5 мин | среднее за 5-мин интервал (Run A) | PASS/FAIL/NOT_RUN | stage23_runA_* |
| 2 | p95 < 50 мс | p95 POST (Run A и Run B отдельно) | PASS/FAIL/NOT_RUN | stage23_runA_stats.csv, stage23_runB_stats.csv |
| 3 | доля успехов ≥ 99% | 1 - fails/requests (каждый прогон) | PASS/FAIL/NOT_RUN | stage23_runA_stats.csv, stage23_runB_stats.csv |
| 4 | рост до 4+ готовых реплик через HPA | max readyReplicas под нагрузкой | PASS/FAIL/NOT_RUN | stage23_runA/B_hpa_timeline.txt, *_hpa_describe.txt |
| 5 | ≥ 1 000 успешных POST/с за интервал ≥ 60 с | среднее за устойчивый интервал (Run B) | PASS/FAIL/NOT_RUN | stage23_runB_stable_window.csv |

- раздельные блоки: «среднее за весь прогон», «устойчивый интервал», «пиковые значения» — без смешивания;
- при недостижении цели — фактический результат и причина (см. раздел 6);
- контрольная скорость по Prometheus-счётчику для обоих прогонов.

Завершающая уборка: `kill` port-forward'ов; зафиксировать в отчёте.

---

## 5. Критерии приёмки этапа

Из `refactor-plan.md`, раздел 23:

1. **Опубликованы исходные данные и расчёты:** логи Locust обоих прогонов, CSV (`stats`, `stats_history`, `failures`, `exceptions`), сохранённые строки устойчивого интервала Run B, таймлайны HPA, baseline- и post-run-состояния, контрольные счётчики Prometheus, отчёты `stage23_runA_report.txt` и `stage23_runB_report.txt`.
2. **Каждая из 5 целей имеет обоснованный статус** `PASS`, `FAIL` или `NOT_RUN` с указанием файла-артефакта и числа.
3. Скорость везде посчитана как успешные POST/с; ни один статус не опирается на поле `rps` из JSON, пиковую секунду или POST+GET.
4. Изменённые/созданные файлы: `loadtest/locustfile_post_only.py` + артефакты `loadtest/stage23_*` (+ обновлённые `refactor-plan.md`, `docs/state.md` после прогона). Файлы `stage22_*`, особенно `stage22_hpa_timeline.txt`, не изменены.

### Тест-кейсы (проверки качества самого этапа)

| № | Проверка | Ожидание |
|---|---|---|
| TC-1 | `locustfile_post_only.py` содержит только POST-задачу | В файле нет `client.get` |
| TC-2 | Smoke-прогон: только один тип запроса в `stage23_smoke_stats.csv` | Строки только `POST /metrics` |
| TC-3 | Число успешных POST по Locust ≈ дельте счётчика Prometheus за тот же период | Расхождение объяснимо (scrape_interval=1m, округление) и зафиксировано |
| TC-4 | Устойчивый интервал Run B ≥ 60 секунд | Число секунд в `stage23_runB_stable_window.csv` ≥ 60 |
| TC-5 | Итоговый отчёт: все 5 целей имеют статус и артефакт | Таблица заполнена полностью |
| TC-6 | Негатив: если скорость ниже цели — в отчёте есть фактическое число и причина | Раздел «причина» заполнен, статус не PASS |

---

## 6. Негативные сценарии и обработка

| Сценарий | Действие |
|---|---|
| Port-forward на ingress-nginx-controller нестабилен (известное ограничение macOS/docker из README) | Зафиксировать в логе и отчёте; единственный допустимый fallback — повторить прогон и задокументировать разрывы как ограничение стенда. Прямой port-forward на `svc/go-service` **не использовать**: цель этапа — трафик через Ingress. Если Ingress принципиально недоступен — этап `blocked` с описанием. |
| Run A: скорость стабильно < ~450 POST/с при 650 пользователях | Один корридирующий шаг: поднять пользователей до ~750 и повторить; зафиксировать обе попытки. Если p95 низкий, а скорость не растёт — искать ограничение (CPU узла Minikube, Redis, канал обработки в сервисе) и записать причину; статус цели — по факту. |
| Run B: < 1 000 POST/с даже на пике устойчивого интервала | Поднять пользователей до ~1 700 (расчёт этапа 16) и повторить один раз. Если упёрлись в лимит (max 5 реплик, CPU узла, port-forward) — зафиксировать фактический результат, причину и `FAIL` для цели 5 без подмены цифрами этапа 16. |
| Доля ошибок > 1% | Разобрать `stage23_*_failures.csv` по кодам; 502/503 — Ingress/поды, connection refused — port-forward. Зафиксировать тип ошибки, статус цели 3 — по факту. |
| p95 > 50 мс | Проверить `kubectl top pods` (насыщение CPU), логи подов. Зафиксировать факт и вероятную причину; статус — по факту. |
| HPA не растёт выше 2 реплик | Зафиксировать `kubectl top pods` и сравнение CPU с request 50m; проверить `kubectl get hpa` на `<unknown>`. Ручное масштабирование запрещено. Статус цели 4 — по факту текущего прогона; прошлые результаты 14/22 не подставлять. |
| Locust падает / стенд недоступен | Проверить `minikube status`, `curl /healthz`; при невозобновлении стенда в рамках сессии — `blocked` с описанием в `docs/state.md`. |
| Redis недоступен (POST → 503) | Зафиксировать; проверить `kubectl get pods -n go-service | grep redis`. Не чинить конфигурацию приложения — это вне границ этапа. |

---

## 7. Команды проверки

Этап **не изменяет Go-код**, поэтому `gofmt`, `go build ./...`, `go test ./...`, `go test -race ./...` к нему **не применимы** (отметить как `NOT_RUN (не применимо)` в отчёте этапа). Обязательные проверки этапа:

```bash
# 1. Сценарий: только POST, синтаксис корректен
grep -c "client.get" loadtest/locustfile_post_only.py   # ожидаемый вывод: 0
python3 -m py_compile loadtest/locustfile_post_only.py

# 2. Целостность артефактов
ls -la loadtest/stage23_*

# 3. Число строк устойчивого интервала Run B
python3 -c "
import csv
rows = [r for r in csv.DictReader(open('loadtest/stage23_runB_stable_window.csv'))]
print('stable window seconds:', len(rows))
"

# 4. Ничего из stage22_* не изменено
git status --short
```

После прогона — обновление `refactor-plan.md` (статус этапа 23 и результаты) и `docs/state.md` выполняет исполняющий агент по протоколу `AGENTS.md`.

---

## 8. Риски и ограничения

| Риск | Вероятность | Митигация |
|---|---|---|
| Port-forward ingress-nginx — узкое место на macOS/docker | Высокая | Ожидаемо для стенда; зафиксировать как ограничение; не подменять Ingress прямым доступом |
| Целевые 1 000 POST/с могут не достигаться (на этапе 16 достигались в смешанном сценарии при 1 700 пользователях; POST-only при том же числе пользователей даст больше POST/с, но узкое место может сместиться) | Средняя | Один корридирующий повтор с 1 700 пользователями; честный `FAIL` с причиной допустим приёмкой этапа |
| HPA max=5 реплик может оказаться потолком | Средняя | Зафиксировать CPU/реплики; не менять `maxReplicas` в рамках этапа |
| `scrape_interval=1m` у Prometheus снижает точность контрольного расчёта по счётчику | Известно (этап 22) | Контрольная скорость — справочная; основной расчёт по Locust stats_history |
| Пользовательское изменение `stage22_hpa_timeline.txt` | — | Не трогать `stage22_*`; проверять `git status` до и после |
| Остаточная нагрузка HPA после Run A искажает Run B | Низкая | Пауза 2–3 минуты + baseline-снимок перед Run B |
| Кластер не поднят / окружение недоступно в сессии | Низкая | Поднять по README без пересоздания; иначе `blocked` |

---

## 9. Предположения, зафиксированные в плане

1. Кластер и стек мониторинга развёрнуты в том же виде, что на этапе 22 (Minikube/docker, namespace `go-service`, HPA min2/max5, Prometheus scrape_interval=1m).
2. POST-only сценарий при ~0.79 POST/с на пользователя — оценочный коэффициент; уточняется по smoke- и первому прогону.
3. Итоговые p95-статусы выносятся отдельно для Run A и Run B; цель «p95 < 50 мс» из `docs/plan.md` привязана к нагрузочным прогонам этапа 14, повторяется на Run A как основном.
4. Цель «рост до 4+ реплик» на этом этапе фиксируется как наблюдение текущего прогона; формальное подтверждение уже есть в этапах 14/22 (указать ссылки на артефакты в отчёте).
5. Изменений Go-кода этап не требует. Если по итогам прогонов выяснится, что для достижения целей нужны изменения кода (например, узкое место в обработке канала) — это **отдельный пункт вне границ этапа**: зафиксировать наблюдение в отчёте и согласовать с пользователем, не включая правки в этап 23.

---

## STATUS: READY

**Путь файла:** `stages/stage-23.md`

**Краткая сводка:**
- Новый сценарий `loadtest/locustfile_post_only.py` (только POST /metrics), существующие сценарии и Go-код не меняются.
- Run A: 650 пользователей, 6 минут, замер 5-минутного интервала (~500 POST/с); Run B: 1 400 пользователей, замер устойчивого интервала ≥60 с (≥1 000 POST/с), интервал выбирается заранее по `stats_history` и сохраняется в `stage23_runB_stable_window.csv`.
- Трафик через Ingress (port-forward ingress-nginx-controller 8080:80); fallback на прямой доступ к сервису запрещён.
- 5 целей из `docs/plan.md` получают статусы PASS/FAIL/NOT_RUN с артефактами `loadtest/stage23_*`; контрольная скорость — по дельте `go_service_metrics_accepted_total`.
- Go-проверки (`gofmt`, `go build`, `go test`, `-race`) не применимы — этап без изменений кода.
- Файлы `stage22_*` (включая изменённый пользователем `stage22_hpa_timeline.txt`) не затрагиваются.