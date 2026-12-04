# Этап 21 — Сделать развёртывание воспроизводимым

## Статус

`pending`

## Цель и границы

Сделать инструкции по развёртыванию полностью воспроизводимыми: любой разработчик, следуя `README.md`, должен суметь развернуть весь стек (Minikube → Redis → приложение → Prometheus → Grafana → Ingress) с нуля и выполнить пример API-запроса и нагрузочный тест.

**Границы этапа:**
- Обновление `README.md` — последовательность команд и пояснения.
- Минимальные правки k8s-манифестов/скриптов **только** для устранения расхождений с Helm-чартами (маркеры label'ов в `check-redis.sh`).
- Создание вспомогательных файлов для импорта дашбордов (shell-скрипт или curl-команды).
- Не создаём Redis-манифест — Redis ставится через Helm (bitnami/redis), что соответствует этапу 08.
- Не разворачиваем стек на реальном кластере — проверяем корректность команд и манифестов через `--dry-run=server`, `kubectl diff`, проверку путей и портов.
- Не меняем Go-код.

## Связанные файлы

| Файл | Роль |
|---|---|
| `README.md` | Обновление секций развёртывания, мониторинга, нагрузочного тестирования |
| `k8s/deployment.yaml` | Deployment "go-service" — сверить имена Env, порты |
| `k8s/configmap.yaml` | ConfigMap "go-service-config" — сверить REDIS_ADDR, PORT |
| `k8s/service.yaml` | Service "go-service" — ClusterIP, port 80 → 8080 |
| `k8s/ingress.yaml` | Ingress — маршруты /metrics, /analyze, /healthz на go-service:80 |
| `k8s/hpa.yaml` | HPA — target Deployment "go-service", CPU 70% |
| `k8s/redis-secret.yaml` | Secret "redis-secret" — пароль для Redis |
| `k8s/prometheus-values.yaml` | Helm-настройки Prometheus bitnami — alerting rules, alertmanager |
| `k8s/grafana-values.yaml` | Helm-настройки Grafana bitnami — datasource, admin |
| `k8s/prometheus-service.yaml` | Service "prometheus-server" — NodePort 30090 |
| `k8s/grafana-service.yaml` | Service "grafana" — NodePort 30091 |
| `k8s/minikube-start.sh` | Стартовый скрипт Minikube |
| `k8s/check-redis.sh` | Скрипт проверки Redis — требуется исправление label'ов |
| `k8s/grafana-dashboard-requests.json` | Экспорт дашборда RPS/задержка |
| `k8s/grafana-dashboard-analytics.json` | Экспорт дашборда аномалий |
| `Dockerfile` | Многостадийная сборка, порт 8080 |
| `loadtest/locustfile.py` | Сценарий нагрузочного теста |
| `loadtest/requirements.txt` | Зависимости Locust |

## Предварительный анализ расхождений

### 1. Redis — нет манифеста, только Helm

В каталоге `k8s/` **нет манифеста для Redis**. Redis устанавливается через Helm-чарт `bitnami/redis`. Это соответствует этапу 08 (`docs/plan.md`, пункт 08).

Фактический адрес Redis, который ожидает приложение:
- `redis-master.go-service.svc.cluster.local:6379` — как записано в `k8s/configmap.yaml`.

Helm-чарт bitnami/redis создаёт:
- StatefulSet: `redis-master` (если release = `redis`), с label `app.kubernetes.io/component=master`.
- Service (headless): `redis-master` — DNS `redis-master.go-service.svc.cluster.local`.

При использовании команды `helm install redis bitnami/redis -n go-service`, DNS-имя `redis-master.go-service.svc.cluster.local:6379` будет работать корректно. **Конфликта нет.**

### 2. Prometheus bitnami — DNS и datasource

Helm-чарт bitnami/prometheus создаёт:
- StatefulSet с именем `prometheus-server` (по умолчанию).
- Headless service `prometheus-server`.

URL datasource в `k8s/grafana-values.yaml`:
```
url: http://prometheus-server.go-service.svc.cluster.local:9090
```

Это **верно** — bitnami/prometheus использует `prometheus-server` по умолчанию.

### 3. Grafana — sidecar dashboards disabled

В `k8s/grafana-values.yaml`:
```yaml
sidecar:
  dashboards:
    enabled: false
```

Это значит, что дашборды **не монтируются автоматически** — их нужно импортировать через Grafana API или веб-интерфейс. В README нужно описать импорт через curl/Grafana API.

### 4. check-redis.sh — несовместимые label'ы

Скрипт `k8s/check-redis.sh` ищет pod с label `app.kubernetes.io/name=redis`:
```bash
REDIS_POD=$(kubectl get pods -n "$NAMESPACE" -l app.kubernetes.io/name=redis ...)
```

Bitnami/redis по умолчанию использует prefix-based labels:
- `app.kubernetes.io/name=<release>-redis` (например, `redis-redis`)
- `app.kubernetes.io/component=master`

Для release `redis` label будет `app.kubernetes.io/name=redis-redis`, а не `redis`. Скрипт не найдёт pod.

**Решение:** обновить `check-redis.sh` для поиска по label `app.kubernetes.io/component=master`, что работает для любого имени release.

### 5. Ingress — маршрутизация

Текущий `k8s/ingress.yaml` маршрутизирует:
- `/metrics` (Prefix) → go-service:80
- `/analyze` (Prefix) → go-service:80
- `/healthz` (Exact) → go-service:80

Сервис go-service принимает POST `/metrics` и GET `/metrics` (Prometheus) на одном порту. Ingress не различает методы — это обрабатывается на уровне Go-сервера. **Всё корректно.**

Сервер также exposes `/debug/pprof` на порту 8080, но он не включён в Ingress. Это допустимо для учебного проекта — задокументировать как ограничение.

### 6. Port-forward для Ingress

Для доступа к приложению через Ingress на macOS через Docker-драйвер Minikube нужен port-forward на ingress-nginx controller. В `k8s/minikube-start.sh` addon ingress включён, но нет инструкции по пробросу порта.

## Действия по этапам

### Действие 21.1 — Обновить `k8s/check-redis.sh`

Заменить label-фильтр в `check-redis.sh` с `app.kubernetes.io/name=redis` на `app.kubernetes.io/component=master`.

**Было:**
```bash
REDIS_POD=$(kubectl get pods -n "$NAMESPACE" -l app.kubernetes.io/name=redis \
    -o jsonpath='{.items[0].metadata.name}')
```

**Станет:**
```bash
REDIS_POD=$(kubectl get pods -n "$NAMESPACE" -l app.kubernetes.io/component=master \
    -o jsonpath='{.items[0].metadata.name}')
```

**Проверка:**
- `gofmt` не применим (bash), проверить синтаксис через `bash -n k8s/check-redis.sh`.

---

### Действие 21.2 — Сверить все манифесты (dry-run)

Выполнить dry-run всех манифестов для проверки на отсутствие ошибок синтаксиса и согласованности:

```bash
kubectl apply --dry-run=server -f k8s/namespace.yaml
kubectl apply --dry-run=server -f k8s/configmap.yaml
kubectl apply --dry-run=server -f k8s/redis-secret.yaml
kubectl apply --dry-run=server -f k8s/deployment.yaml
kubectl apply --dry-run=server -f k8s/service.yaml
kubectl apply --dry-run=server -f k8s/hpa.yaml
kubectl apply --dry-run=server -f k8s/ingress.yaml
kubectl apply --dry-run=server -f k8s/prometheus-service.yaml
kubectl apply --dry-run=server -f k8s/grafana-service.yaml
```

Результат всех команд должен быть: `namespace/go-service configured` (или `created`). Любая ошибка — блок.

**Проверка согласованности:**
- ConfigMap "go-service-config" существует до Deployment.
- Secret "redis-secret" существует до Deployment.
- Deployment references correct ConfigMap key: `REDIS_ADDR`, `PORT`, `CACHE_ENABLED`.
- Deployment references correct Secret key: `redis-password`.
- Service "go-service" selector `app: go-service` совпадает с Deployment template labels.
- HPA target "go-service" совпадает с Deployment name.
- Ingress backend "go-service" port 80 совпадает с Service port.

---

### Действие 21.3 — Сверить Helm-чарты

Проверить, что bitnami-чарты имеют совместимые default-имена и что `prometheus-values.yaml` и `grafana-values.yaml` не переопределяют имена на конфликтующие.

**Prometheus (bitnami/prometheus):**
- Default StatefulSet name: `prometheus-server`.
- Default service port name: `http`, port 9090.
- `prometheus-values.yaml` не переопределяет name — **совпадает** с `prometheus-service.yaml` (`targetPort: http`).

**Grafana (bitnami/grafana):**
- Default service port: 3000.
- `grafana-values.yaml` не переопределяет name — **совпадает** с `grafana-service.yaml` (`targetPort: 3000`).

**Redis (bitnami/redis):**
- Default master service name: `redis-master`.
- DNS: `redis-master.<namespace>.svc.cluster.local:6379`.
- `k8s/configmap.yaml` REDIS_ADDR: `redis-master.go-service.svc.cluster.local:6379` — **совпадает**.

---

### Действие 21.4 — Подготовить curl-команды для импорта дашбордов

Создать в `k8s/` вспомогательный файл `k8s/import-grafana-dashboards.sh` (или описать команды в README) для автоматического импорта JSON-дашбордов через Grafana API.

Команды (должны быть описаны в README):
```bash
# Port-forward на Grafana
kubectl port-forward svc/grafana -n go-service 3000:80 &

# Импорт дашборда RPS/задержка
curl -X POST http://admin:admin@localhost:3000/api/dashboards/db \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-requests.json

# Импорт дашборда аномалий
curl -X POST http://admin:admin@localhost:3000/api/dashboards/db \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-analytics.json
```

Примечание: Grafana API для импорта дашборда через `/api/dashboards/db` ожидает JSON-структуру с полем `dashboard`. Экспортированные дашборды из Grafana обычно имеют эту структуру. Если экспортированный JSON не содержит обёртки `dashboard`, нужно использовать `/api/dashboards/import` endpoint. В README описать оба варианта.

---

### Действие 21.5 — Обновить `README.md`

Переписать секции README.md. Ниже описано содержимое каждой обновлённой секции.

#### Новая секция "Развёртывание в Minikube" (заменяет текущую)

```markdown
## Развёртывание в Minikube

Полная последовательность от чистого кластера до работающего сервиса.

### 1. Старт Minikube

```bash
./k8s/minikube-start.sh
```

Скрипт запускает Minikube с 2 CPU, 4 ГБ RAM, драйвером docker и аддонами `ingress` и `metrics-server`.

### 2. Namespace

```bash
kubectl apply -f k8s/namespace.yaml
```

### 3. Установка Redis (Helm)

```bash
# Добавить репозиторий bitnami (если ещё не добавлен)
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

# Установить Redis в standalone-режиме
helm install redis bitnami/redis \
  --set auth.password=Rck806dYj1/eRThnoo6OXugZunNQVE1 \
  -n go-service --create-namespace

# Проверить готовность
kubectl get pods -n go-service -l app.kubernetes.io/component=master
./k8s/check-redis.sh Rck806dYj1/eRThnoo6OXugZunNQVE1 go-service
```

> Примечание: пароль в `k8s/redis-secret.yaml` — заглушка для учебного проекта. В продакшене используйте секретный менеджер.

### 4. Сборка и загрузка Docker-образа

```bash
docker build -t go-service:local .
docker image inspect go-service:local --format '{{.Size}}'  # должно быть < 300 МБ
minikube image load go-service:local
```

### 5. Развёртывание приложения

```bash
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/redis-secret.yaml
kubectl apply -f k8s/deployment.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/hpa.yaml
kubectl apply -f k8s/ingress.yaml
```

### 6. Проверка Pods

```bash
kubectl get pods -n go-service
kubectl wait --for=condition=ready pod -l app=go-service -n go-service --timeout=120s
```

Должно быть 2 готовых реплики.

### 7. Установка Prometheus и Grafana (Helm)

```bash
# Prometheus
helm install prometheus bitnami/prometheus \
  --values k8s/prometheus-values.yaml \
  -n go-service

# Grafana
helm install grafana bitnami/grafana \
  --values k8s/grafana-values.yaml \
  -n go-service
```

### 8. Импорт дашбордов Grafana

```bash
# Порт-форвард на Grafana
kubectl port-forward svc/grafana -n go-service 3000:80 &

# Дождаться готовности Grafana
kubectl wait --for=condition=ready pod -l app.kubernetes.io/name=grafana -n go-service --timeout=120s

# Импорт дашборда RPS и задержки
curl -X POST http://admin:admin@localhost:3000/api/dashboards/import \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-requests.json

# Импорт дашборда аномалий
curl -X POST http://admin:admin@localhost:3000/api/dashboards/import \
  -H "Content-Type: application/json" \
  -d @k8s/grafana-dashboard-analytics.json
```

### 9. Доступ через Ingress

NGINX Ingress-controller слушает порт 80. На macOS с драйвером docker:

```bash
# Найти IP minikube
MINIKUBE_IP=$(minikube ip)

# Port-forward на ingress-nginx controller (для localhost)
kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80
```

Теперь приложение доступно на `http://localhost:8080` (через Ingress):

```bash
# Health check
curl -s http://localhost:8080/healthz

# POST метрики
curl -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2026-12-04T10:00:00Z","cpu":45.2,"rps":500}'

# GET аналитика
curl -s http://localhost:8080/analyze

# GET Prometheus metrics
curl -s http://localhost:8080/metrics
```

### 10. Нагрузочное тестирование

```bash
cd loadtest
pip install -r requirements.txt
locust -f locustfile.py \
  --host http://localhost:8080 \
  --users 1700 --spawn-rate 100 --run-time 4m
```

Результаты сохраняются в CSV в каталоге `loadtest/`.
```

#### Обновлённая секция "Мониторинг"

```markdown
## Мониторинг

Доступ к мониторингу из кластера Minikube:

| Сервис | Порт-форвард | URL |
|---|---|---|
| Prometheus | `kubectl port-forward svc/prometheus-server -n go-service 9090:80` | http://localhost:9090 |
| Grafana | `kubectl port-forward svc/grafana -n go-service 3000:80` | http://localhost:3000 |
| Ingress | `kubectl port-forward -n ingress-nginx service/ingress-nginx-controller 8080:80` | http://localhost:8080 |
| Alertmanager | `kubectl port-forward svc/prometheus-alertmanager -n go-service 9093:9093` | http://localhost:9093 |

Пароль Grafana: `admin/admin` (указан в `k8s/grafana-values.yaml`).

Алерт Alertmanager: `HighAnomalyRate` — более 5 аномалий за минуту.

Дашборды Grafana:
- `k8s/grafana-dashboard-requests.json` — RPS и задержка
- `k8s/grafana-dashboard-analytics.json` — аномалии в минуту
```

#### Обновлённая секция "Нагрузочное тестирование"

Текущая команда в README использует `<ingress-address>` — заменить на `http://localhost:8080` с пояснением, что это адрес через Ingress port-forward. Добавить параметры для 500 RPS и 1000 RPS.

#### Обновлённая секция "Локальный запуск"

Уточнить, что локальный запуск работает без Minikube, но Redis всё ещё нужен. Добавить команду для Docker-Redis:

```bash
docker run --rm -d --name redis-local -p 6379:6379 redis:7-alpine
```

#### Обновлённая секция "Проверки воспроизводимемости" (новая)

```markdown
## Проверки воспроизводимости

Перед развёртыванием убедиться:
- `kubectl version --client` — клиентkubectl установлен и доступен.
- `minikube version` — Minikube установлен.
- `helm version` — Helm v3 установлен.
- `docker version` — Docker запущен.
- `go version` — Go 1.27+.
- `python3 --version` — Python 3 для Locust.

После `minikube start` проверить:
```bash
kubectl get nodes
kubectl get pods -n kube-system | grep -E 'ingress|metrics'
```

После `helm install` проверить:
```bash
kubectl get pods -n go-service
```
```

---

### Действие 21.6 — Добавить секцию "Проверка образа"

Добавить в README или отдельный раздел проверку сборки и размера образа:

```bash
# Проверка сборки
docker build -t go-service:local .

# Проверка размера (должно быть < 300 МБ)
docker images go-service:local --format "{{.Size}}"

# Проверка входного образа
docker run --rm go-service:local /go-service --help 2>/dev/null || true
```

---

### Действие 21.7 — Добавить раздел "Ограничения"

Задокументировать известные ограничения текущих инструкций:
- Ingress не маршрутизирует `/debug/pprof` — доступен только через прямой port-forward на Pod.
- Redis в Helm-чарт bitnami использует StatefulSet, а не Deployment — это корректно, но если нужен именно Deployment, требуется кастомный manifest.
- Пароль Redis в `redis-secret.yaml` — заглушка; в продакшене использовать Kubernetes Secrets или external secret manager.
- Дашборды импортируются вручную через Grafana API — автоматизация через sidecar dashboards отключена в `grafana-values.yaml`.

## Критерии приёмки

| № | Критерий | Статус |
|---|---|---|
| AC-1 | `k8s/check-redis.sh` обновлён: label `app.kubernetes.io/component=master` вместо `app.kubernetes.io/name=redis`; `bash -n k8s/check-redis.sh` проходит | PASS / FAIL / NOT_RUN |
| AC-2 | Все манифесты `k8s/*.yaml` проходят `kubectl apply --dry-run=server` без ошибок | PASS / FAIL / NOT_RUN |
| AC-3 | Helm-чарты (bitnami/redis, bitnami/prometheus, bitnami/grafana) совместимы с именами сервисов и портами в манифестах — проверено через `helm template` или документальное сверение | PASS / FAIL / NOT_RUN |
| AC-4 | README.md содержит полную последовательность: Minikube → Redis (Helm) → образ → приложение (manifests) → Prometheus/Grafana (Helm) → импорт дашбордов → Ingress access → нагрузочный тест | PASS / FAIL / NOT_RUN |
| AC-5 | В README описаны команды проверки образа (`docker build`, `docker image inspect`) и его размера (< 300 МБ) | PASS / FAIL / NOT_RUN |
| AC-6 | В README описан доступ к приложению через Ingress (port-forward на ingress-nginx-controller, curl-примеры к /healthz, /metrics POST, /analyze) | PASS / FAIL / NOT_RUN |
| AC-7 | В README описан запуск нагрузочного теста с указанием `--host http://localhost:8080` (через Ingress port-forward) | PASS / FAIL / NOT_RUN |
| AC-8 | В README задокументированы ограничения (pprof не в Ingress, пароль-заглушка, manual dashboard import) | PASS / FAIL / NOT_RUN |
| AC-9 | `go build ./...` без ошибок | PASS / FAIL / NOT_RUN |
| AC-10 | `go test ./...` без ошибок | PASS / FAIL / NOT_RUN |
| AC-11 | `go test -race ./...` без race-детектора | PASS / FAIL / NOT_RUN |

## Команды проверки

```bash
# 1. Проверка синтаксиса check-redis.sh
bash -n k8s/check-redis.sh

# 2. Dry-run всех манифестов
for f in k8s/namespace.yaml k8s/configmap.yaml k8s/redis-secret.yaml k8s/deployment.yaml k8s/service.yaml k8s/hpa.yaml k8s/ingress.yaml k8s/prometheus-service.yaml k8s/grafana-service.yaml; do
  echo "=== $f ==="
  kubectl apply --dry-run=server -f "$f"
done

# 3. Проверка сборки Go
go build ./...

# 4. Unit-тесты
go test ./...

# 5. Race-детектор
go test -race ./...

# 6. Проверка форматирования
gofmt -l .

# 7. Сверка Helm-чартов (требует helm)
helm repo add bitnami https://charts.bitnami.com/bitnami 2>/dev/null || true
helm template redis bitnami/redis -n go-service 2>/dev/null | grep -E 'name:|component:'
helm template prometheus bitnami/prometheus -f k8s/prometheus-values.yaml -n go-service 2>/dev/null | grep 'name: prometheus'
helm template grafana bitnami/grafana -f k8s/grafana-values.yaml -n go-service 2>/dev/null | grep 'name: grafana'

# 8. Проверка Docker-образа (требует Docker)
docker build -t go-service:local . 2>/dev/null
docker images go-service:local --format "{{.Size}}" 2>/dev/null
```

## Риски и блокеры

### Риски

1. **Minikube не запущен:** dry-run `kubectl apply` потребует работающего кластера. Альтернатива: использовать `--dry-run=client` для локальной проверки синтаксиса YAML.
2. **Helm не установлен:** проверка `helm template` потребует Helm. Без Helm — документальное сверение по документации bitnami-чартов.
3. **Docker не запущен:** сборка образа потребует Docker. Без Docker — проверка только Dockerfile (структура стадий, порт, COPY).
4. **Port-forward ingress на macOS:** с драйвером `docker` port-forward на ingress-nginx-controller работает, но может быть нестабильным при высокой нагрузке. В README указать это как известное ограничение.
5. **Grafana API для импорта дашбордов:** формат экспортированного JSON может требовать обёртки `{"dashboard": {...}}` или использовать endpoint `/api/dashboards/import`. В README описать оба варианта.

### Блокеры

1. **Отсутствие кластера:** полноценная проверка на "чистом стенде" невозможна без запуска Minikube. Это требует согласования с пользователем (риск уничтожения существующего кластера). В рамках этапа достаточно dry-run и статической проверки.
2. **Пароль Redis:** текущий пароль в `redis-secret.yaml` и в `check-redis.sh` одинаковый (`Rck806dYj1/eRThnoo6OXugZunNQVE1` — это base64-decoded значение из secret). Helm-чарт требует тот же пароль через `--set auth.password`. Если в новой установке пароль будет другим, манифест secret и скрипт должны быть согласованы.

## Зависимости

- Этап 20 должен быть завершён (проверено — статус `completed`).
- Helm v3+ для установки bitnami-чартов.
- Docker для сборки образа.
- Minikube (опционально для dry-run проверки).

## Изменённые файлы (ожидаемые)

| Файл | Изменение |
|---|---|
| `k8s/check-redis.sh` | Заменить label `app.kubernetes.io/name=redis` → `app.kubernetes.io/component=master` |
| `README.md` | Полная переписанная секция развёртывания, мониторинга, нагрузочного тестирования; добавлены секции проверок воспроизводимости и ограничений |

## Вопросы

1. **Требуется ли создание Redis-манифеста** вместо Helm-установки, или Helm-подход (как в этапе 08) является предпочтительным? Helm-подход согласован с этапом 08.
2. **Нужно ли включать `/debug/pprof` в Ingress?** Сейчас он исключён — это безопаснее для учебного проекта. Если нужен, следует добавить отдельный ingress-rule с path `/debug/pprof`.
3. **Согласование пароля Redis:** в `redis-secret.yaml` base64-заглушка, в `check-redis.sh` —明文-пароль, в `helm install` — тот же пароль через `--set auth.password`. Нужно ли вынести пароль в отдельный файл или документ?
