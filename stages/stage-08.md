# Этап 08 — Minikube, Redis и Metrics Server

**Статус:** `completed`

---

## 1. Цель и границы этапа

Подготовить локальный Kubernetes-кластер на базе Minikube, включить необходимые аддоны (ingress, metrics-server) и развернуть одиночный экземпляр Redis (bitnami/redis, standalone-чарт) для использования сервисом на последующих этапах. Образ Go-сервиса `go-service:local` должен быть доступен кластеру.

### Не входит в этап

- Создание Deployment, Service, ConfigMap, Ingress для Go-сервиса (этап 09).
- HPA (этап 10).
- Prometheus, Grafana (этапы 11–12).
- Нагрузочное тестирование (этапы 13–16).
- Изменение Go-кода приложения.
- Изменение `go.mod`, `go.sum`, `Dockerfile`.

---

## 2. Связанные файлы, пакеты и зависимости

### Существующие файлы (читать, не изменять)

| Файл | Назначение |
|---|---|
| `docs/task.md` | Общее задание и критерии оценивания |
| `docs/plan.md` | Этап 08 (строки 69–73) |
| `docs/state.md` | Текущий checkpoint — этап 07 completed |
| `Dockerfile` | Многостадийный Dockerfile: `go-service:local`, `GOARCH=amd64` |
| `cmd/server/main.go` | Точка входа: читает `REDIS_ADDR`, `REDIS_PASSWORD` из env |
| `internal/redisclient/redisclient.go` | Redis-клиент: `NewRedisClient(addr, password, windowName)` |
| `go.mod` | Зависимости: `go-redis/v9`, `prometheus/client_golang` |

### Создаваемые файлы

| Файл | Назначение |
|---|---|
| `k8s/namespace.yaml` | Namespace `go-service` для изоляции ресурсов этапа 08–10 |
| `k8s/redis-secret.yaml` | Secret с паролем Redis (сгенерированным, не закоммиченным в чистом виде) |
| `k8s/minikube-start.sh` | Скрипт запуска Minikube с параметрами (опционально, для воспроизводимости) |
| `k8s/check-redis.sh` | Скрипт проверки готовности Redis |
| `stages/stage-08.md` | Этот план |

### Внешние зависимости (инструменты)

| Инструмент | Версия | Назначение |
|---|---|---|
| Minikube | последняя стабильная | Локальный K8s-кластер |
| kubectl | совместимый с Minikube | Управление кластером |
| Helm 3 | последняя стабильная | Установка Redis (bitnami/redis) |
| Docker | запущенный демон | `minikube image load` для загрузки `go-service:local` |

---

## 3. Контекст архитектуры

### 3.1 Архитектура узла

- **Хост:** macOS (Apple Silicon, arm64).
- **Docker Desktop:** Linux-VM (QEMU/KVM или HyperKit).
- **Бинарник Go:** `GOARCH=amd64`, собран через QEMU-эмуляцию внутри Docker-контейнера.
- **Minikube:** рекомендуется использовать драйвер `docker` (локальный, без отдельной VM), либо `virtualbox`. Драйвер `docker` предпочтительнее — образы из локального Docker-демона загружаются одной командой.

### 3.2 Миникube: параметр `--arch`

Бинарник Go-сервиса собран для `amd64`. Если Minikube создаёт ноду с архитектурой `arm64` (например, через `--arch=arm64` на Apple Silicon), образ `amd64` не запустится. Поэтому:

- **Рекомендация:** запустить Minikube с `--arch=amd64` (принудительно amd64-нода) или оставить значение по умолчанию (Minikube Docker-драйвер на macOS обычно создаёт amd64-ноду).
- **Фиксация:** после запуска проверить `kubectl get nodes -o wide` и зафиксировать ARCH узла в `docs/state.md`.

### 3.3 Образ `go-service:local`

Образ уже собран на этапе 07:
- Тег: `go-service:local`
- Архитектура образа: `arm64` (Docker Desktop на macOS arm64 собрал для Linux arm64 через QEMU).
- Бинарник внутри: `GOARCH=amd64`.

> **Важно:** `docker inspect go-service:local` покажет `Architecture: linux/arm64` (это архитектура контейнера для Linux-системы, которую запускает Docker Desktop VM). Миникube с Docker-драйвером использует ту же Linux-VM, поэтому образ совместим. Если Minikube использует драйвер `virtualbox` или `docker-machine`, может потребоваться пересборка. План предусматривает проверку.

---

## 4. Детальные шаги реализации

### Шаг 1. Проверить доступность инструментов

Убедиться, что `minikube`, `kubectl`, `helm`, `docker` установлены и доступны в `$PATH`.

```bash
# Проверка версий
minikube version
kubectl version --client
helm version
docker version
```

**Критерий:** все четыре команды возвращают версию без ошибки. Если какой-то инструмент отсутствует — записать в `docs/state.md` как блокировку и установить перед продолжением.

---

### Шаг 2. Запустить Minikube

```bash
# Запуск Minikube с параметрами для macOS
minikube start \
  --driver=docker \
  --cpus=2 \
  --memory=4096 \
  --container-runtime=docker \
  --addons=registry

# Проверка
kubectl get nodes
kubectl cluster-info
```

**Пояснения:**
- `--driver=docker` — использует Docker Desktop VM (минимум overhead).
- `--cpus=2 --memory=4096` — 2 CPU, 4 ГБ RAM (достаточно для Redis + Go-сервис + мониторинг на следующих этапах).
- `--addons=registry` — встроенный registry (может пригодиться позже).
- Аддоны `ingress` и `metrics-server` включаются отдельно на Шаге 3.

**Если Minikube уже запущен:**
```bash
minikube status
# Если запущен с другими параметрами — остановить и перезапустить:
minikube stop
minikube delete
# затем выполнить команду запуска выше
```

**Критерий:** `kubectl get nodes` возвращает узел со статусом `Ready`.

---

### Шаг 3. Включить аддоны ingress и metrics-server

```bash
# Включить ingress
minikube addons enable ingress

# Включить metrics-server
minikube addons enable metrics-server

# Проверить статус аддонов
minikube addons list

# Дождаться готовности (metrics-server может запускаться дольше)
sleep 15

# Проверить
kubectl get pods -n kube-system | grep -E 'ingress|metrics'
```

**Ожидаемый вывод:**
- `ingress` — pod `nginx-ingress-controller` в namespace `ingress-nginx` в статусе `Running`.
- `metrics-server` — pod `metrics-server` в namespace `kube-system` в статусе `Running`.

**Если metrics-server не запускается:**
```bash
# Перезапустить аддон
minikube addons disable metrics-server
minikube addons enable metrics-server
```

**Критерий:** оба аддона показывают `enabled: true` в `minikube addons list`, pods готовы.

---

### Шаг 4. Проверить контекст kubectl и архитектуру узла

```bash
# Проверить текущий контекст
kubectl config current-context

# Проверить архитектуру узла
kubectl get nodes -o wide

# Проверить доступность ресурсов
kubectl top nodes  # должно работать после запуска metrics-server
```

**Критерий:**
- Текущий контекст указывает на `minikube`.
- ARCH узла — `amd64` (совпадает с GOARCH бинарника Go-сервиса).
- `kubectl top nodes` возвращает метрики CPU/Memory (не `<unknown>`).

---

### Шаг 5. Создать namespace и Secret для Redis

#### 5a. Создать namespace

```bash
kubectl create namespace go-service --dry-run=client -o yaml | kubectl apply -f -
```

#### 5b. Сгенерировать пароль и создать Secret

```bash
# Сгенерировать случайный пароль (не коммитить в репо!)
REDIS_PASSWORD=$(openssl rand -base64 24)

# Создать Secret-манифест в k8s/redis-secret.yaml
cat > k8s/redis-secret.yaml <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: redis-secret
  namespace: go-service
type: Opaque
data:
  redis-password: $(echo -n "$REDIS_PASSWORD" | base64 -w 0)
EOF

# Применить Secret
kubectl apply -f k8s/redis-secret.yaml

# Проверить
kubectl get secret redis-secret -n go-service -o jsonpath='{.data.redis-password}' | base64 -d
echo
```

**Важно:** пароль генерируется один раз, хранится в файле `k8s/redis-secret.yaml`. Файл НЕ коммитится в Git (должен быть в `.gitignore` для `k8s/`, либо секрет должен быть исключён при коммите). В `README.md` указать, что пароль нужно сгенерировать.

**Критерий:** Secret `redis-secret` существует в namespace `go-service`, содержит ключ `redis-password`.

---

### Шаг 6. Добавить репозиторий Helm bitnami

```bash
# Добавить репозиторий (если ещё не добавлен)
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

# Проверить
helm search repo bitnami/redis
```

**Критерий:** `helm search repo bitnami/redis` возвращает чарт с актуальной версией.

---

### Шаг 7. Установить Redis через Helm (bitnami/redis, standalone)

```bash
# Установить Redis в namespace go-service
helm install redis \
  bitnami/redis \
  --namespace go-service \
  --set architecture=standalone \
  --set auth.enabled=true \
  --set auth.password=$REDIS_PASSWORD \
  --set master.persistence.enabled=false \
  --set replica.replicaCount=0 \
  --set metrics.enabled=false \
  --set resources.requests.memory=64Mi \
  --set resources.requests.cpu=50m \
  --set resources.limits.memory=128Mi \
  --set resources.limits.cpu=100m
```

**Пояснения:**
- `architecture=standalone` — одиночный экземпляр, без репликации/кластера.
- `auth.enabled=true` + `auth.password` — авторизация по паролю.
- `master.persistence.enabled=false` — без PersistentVolumeClaim (данные временные, как в задании).
- `replica.replicaCount=0` — без реплик.
- `metrics.enabled=false` — без Prometheus exporter (не нужен на этом этапе).
- Ресурсы минимальные: 50m CPU, 64Mi RAM (Redis лёгкий).

> **Примечание о типе ресурса:** bitnami/redis standalone-чарт по умолчанию создаёт `StatefulSet` для мастера, даже в standalone-режиме. В README (этап 17) указать: «Чарт bitnami/redis создаёт StatefulSet, хотя в задании упомянут Deployment. Это стандартное поведение чарта — StatefulSet обеспечивает стабильное имя пода для списка Redis. Если нужен именно kind: Deployment, потребуется custom-values или переопределение, что выходит за границы текущего этапа».

**Проверить установку:**
```bash
helm list -n go-service
kubectl get pods -n go-service
kubectl get svc -n go-service
```

**Критерий:** pod `redis-master-0` (или `redis-master-<hash>`) в статусе `Running`, Service `redis` (port 6379) создана.

---

### Шаг 8. Проверить доступность Redis изнутри кластера

```bash
# Проверить пинг Redis изнутри кластера
kubectl exec -n go-service $(kubectl get pods -n go-service -l app.kubernetes.io/name=redis -o jsonpath='{.items[0].metadata.name}') -- redis-cli -a "$REDIS_PASSWORD" ping
```

**Ожидаемый ответ:** `PONG`

**Альтернатива через port-forward (если exec не работает):**
```bash
kubectl port-forward -n go-service svc/redis 6379:6379 &
sleep 2
redis-cli -h 127.0.0.1 -p 6379 -a "$REDIS_PASSWORD" ping
# Остановить порт-форвард
kill %1
```

**Критерий:** Redis отвечает `PONG`.

---

### Шаг 9. Загрузить Docker-образ `go-service:local` в Minikube

```bash
# Загрузить образ в локальный реестр Minikube
minikube image load go-service:local

# Проверить доступность образа
minikube image ls | grep go-service
```

**Если образ не загружается (несовместимость архитектуры):**
```bash
# Вариант A: пересобрать образ для amd64
docker buildx create --name amd64-builder --driver docker-container --use
docker buildx build --platform linux/amd64 -t go-service:local-amd64 .
minikube image load go-service:local-amd64
# Переименовать в go-service:local
docker tag go-service:local-amd64 go-service:local
minikube image load go-service:local

# Вариант B: если Minikube создан с --arch=arm64
# Пересобрать для arm64 и перезапустить Minikube с --arch=arm64
```

**Критерий:** `minikube image ls | grep go-service` показывает образ `go-service:local`.

---

### Шаг 10. Проверить общую доступность ресурсов

```bash
# Все ресурсы в namespace go-service
kubectl get all -n go-service

# Redis Service
kubectl get svc -n go-service

# Проверить DNS-имя Redis внутри кластера
kubectl run -n go-service --rm --restart=Never -it debug --image=busybox --restart=Never --rm -- \
  sh -c "nc -zv redis-go-service 6379 || nc -zv redis 6379 || echo 'DNS check failed'" 2>&1 || true

# Проверить что Redis готов (readiness probe от чарта)
kubectl get pods -n go-service -l app.kubernetes.io/name=redis -o jsonpath='{.items[0].status.conditions[?(@.type=="Ready")].status}'
```

**Ожидаемый вывод:**
- Pod Redis готов.
- Service `redis` доступна.

---

### Шаг 11. Проверить kubectl top (metrics-server)

```bash
# Проверить метрики узлов
kubectl top nodes

# Проверить метрики подов
kubectl top pods -n go-service
```

**Ожидаемый вывод:** узел и поды Redis показывают значения CPU (в millicores) и Memory (в MiB). Если `<unknown>` — подождать ещё 30 секунд и повторить (metrics-server может запускаться с задержкой).

---

## 5. Критерии приёмки

| # | Критерий | Команда проверки | Статус |
|---|---|---|---|
| 1 | Minikube запущен, узел в статусе `Ready` | `kubectl get nodes` | ☐ |
| 2 | Архитектура узла — `amd64` | `kubectl get nodes -o wide \| grep ARCH` | ☐ |
| 3 | Аддон `ingress` включён и работает | `minikube addons list \| grep ingress` | ☐ |
| 4 | Аддон `metrics-server` включён и работает | `minikube addons list \| grep metrics-server` | ☐ |
| 5 | Namespace `go-service` создан | `kubectl get namespace go-service` | ☐ |
| 6 | Secret `redis-secret` создан в `go-service` | `kubectl get secret redis-secret -n go-service` | ☐ |
| 7 | Redis (bitnami/redis standalone) развёрнут и готов | `kubectl get pods -n go-service -l app.kubernetes.io/name=redis` | ☐ |
| 8 | Redis отвечает на PING | `kubectl exec ... redis-cli ping` → `PONG` | ☐ |
| 9 | `kubectl top nodes` возвращает метрики CPU/Memory | `kubectl top nodes` | ☐ |
| 10 | Образ `go-service:local` доступен в Minikube | `minikube image ls \| grep go-service` | ☐ |

---

## 6. Тест-кейсы

### Позитивные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T1 | `kubectl get nodes` | Один узел, STATUS = Ready |
| T2 | `minikube addons list` | ingress — enabled/true, metrics-server — enabled/true |
| T3 | `kubectl top nodes` | Возвращаются значения CPU и Memory, не `<unknown>` |
| T4 | `kubectl get pods -n go-service` | Pod Redis в статусе Running/Ready |
| T5 | `redis-cli ping` изнутри кластера | Ответ `PONG` |
| T6 | `minikube image ls \| grep go-service` | Образ `go-service:local` найден |
| T7 | `kubectl get secret redis-secret -n go-service` | Secret существует, содержит `redis-password` |
| T8 | `helm list -n go-service` | Release `redis` в статусе `deployed` |

### Негативные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T9 | Minikube запущен без нужного драйвера | Предупреждение или ошибка при загрузке образа |
| T10 | Пароль Redis не передан в Secret | `redis-cli ping` возвращает `NOAUTH Authentication required` |
| T11 | metrics-server не запущен | `kubectl top nodes` возвращает `<unknown>` — зафиксировать, повторить через 30 сек |
| T12 | Redis не отвечает на PING | Ошибка подключения — проверить логи `kubectl logs` |
| T13 | Образ не найден в Minikube | `minikube image ls` не показывает `go-service:local` — перезагрузить |
| T14 | Helm-чарт не устанавливается (порт занят) | Ошибка — проверить что Redis не запущен локально на порту, конфликт не влияет на K8s |

---

## 7. Команды проверки

```bash
# ============================================
# Этап 08 — полный набор команд проверки
# ============================================

# 1. Проверка инструментов
minikube version
kubectl version --client
helm version

# 2. Запуск Minikube (если ещё не запущен)
# minikube start --driver=docker --cpus=2 --memory=4096

# 3. Проверка узлов
kubectl get nodes
kubectl get nodes -o wide

# 4. Проверка контекста
kubectl config current-context

# 5. Включение аддонов (если ещё не включены)
minikube addons enable ingress
minikube addons enable metrics-server
sleep 15

# 6. Проверка аддонов
minikube addons list

# 7. Проверка метрик
kubectl top nodes
kubectl top pods -n kube-system

# 8. Создание namespace
kubectl create namespace go-service --dry-run=client -o yaml | kubectl apply -f -

# 9. Генерация пароля и создание Secret
REDIS_PASSWORD=$(openssl rand -base64 24)
cat > k8s/redis-secret.yaml <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: redis-secret
  namespace: go-service
type: Opaque
data:
  redis-password: $(echo -n "$REDIS_PASSWORD" | base64 -w 0)
EOF
kubectl apply -f k8s/redis-secret.yaml
kubectl get secret redis-secret -n go-service

# 10. Установка Redis через Helm
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update
helm install redis bitnami/redis \
  --namespace go-service \
  --set architecture=standalone \
  --set auth.enabled=true \
  --set auth.password="$REDIS_PASSWORD" \
  --set master.persistence.enabled=false \
  --set replica.replicaCount=0 \
  --set metrics.enabled=false \
  --set resources.requests.memory=64Mi \
  --set resources.requests.cpu=50m \
  --set resources.limits.memory=128Mi \
  --set resources.limits.cpu=100m

# 11. Проверка установки Helm
helm list -n go-service
kubectl get pods -n go-service
kubectl get svc -n go-service

# 12. Проверка Redis (PING)
REDIS_POD=$(kubectl get pods -n go-service -l app.kubernetes.io/name=redis -o jsonpath='{.items[0].metadata.name}')
kubectl exec -n go-service "$REDIS_POD" -- redis-cli -a "$REDIS_PASSWORD" ping

# 13. Загрузка образа Go-сервиса
minikube image load go-service:local
minikube image ls | grep go-service

# 14. Итоговая проверка всех ресурсов
kubectl get all -n go-service

# 15. Проверка метрик (metrics-server)
kubectl top nodes
kubectl top pods -n go-service
```

---

## 8. Ограничения и риски

### 8.1 Архитектура узла Minikube

| Риск | Вероятность | Митигация |
|---|---|---|
| Minikube создаёт arm64-ноду на Apple Silicon, а образ `go-service:local` собран для linux/amd64 | Средняя | Явно указать `--arch=amd64` при запуске Minikube или проверить `kubectl get nodes -o wide` и при необходимости перезапустить с нужной архитектурой. |
| `minikube image load` не находит образ | Низкая | Убедиться что `docker image ls | grep go-service` показывает образ. Если Minikube использует отдельный Docker-демон, может потребоваться `docker save | minikube load`. |

### 8.2 Redis: StatefulSet vs Deployment

Чарт `bitnami/redis` в standalone-режиме создаёт `StatefulSet` (под `redis-master-0`). Задание упоминает `Deployment`, но standalone-чарт Bitnami не поддерживает переключение на `Deployment` без существенных кастомизаций.

**Решение:** использовать чарт как есть. В README (этап 17) зафиксировать факт: «Чарт bitnami/redis создаёт StatefulSet — это стандартное поведение, обеспечивающее стабильное имя пода для Redis-списка».

### 8.3 PersistentVolume

Чарт Redis по умолчанию включает PersistentVolumeClaim. Параметр `master.persistence.enabled=false` отключает это, делая данные временными. Это соответствует заданию («без постоянного тома»).

**Риск:** если узел Minikube перезапускается, данные Redis теряются. Для учебного стенда это допустимо.

### 8.4 Metrics Server запуск с задержкой

Metrics-server иногда запускается дольше 15 секунд. Команды `kubectl top` могут сначала вернуть `<unknown>`.

**Митигация:** повторить через 30 секунд. Зафиксировать фактическое время запуска.

### 8.5 Пароль Redis

Пароль генерируется случайно и хранится в `k8s/redis-secret.yaml`. Файл должен быть исключён из Git.

**Митигация:** добавить `k8s/redis-secret.yaml` в `.gitignore`. В `README.md` (этап 17) указать, что пароль нужно сгенерировать перед каждым развёртыванием.

---

## 9. Блокеры

### Блокер 1: Minikube недоступен

**Контекст:** Minikube, kubectl или helm должны быть установлены и доступны в `$PATH`.

**Альтернативы:**
| # | Вариант | Плюсы | Минусы |
|---|---|---|---|
| A | Установить через Homebrew: `brew install minikube kubectl helm` | Стандартный путь на macOS | Требует доп. время на установку |
| B | Использовать Kind вместо Minikube | Легче на macOS | Не соответствует заданию (требуется Minikube) |

**Рекомендация:** Вариант A. Зафиксировать в `docs/state.md` и продолжить после установки.

### Блокер 2: Невозможно установить Helm-чарт bitnami/redis

**Контекст:** Чарт может не устанавливаться если занят порт 6379 на хосте, или если Helm-репозиторий недоступен.

**Митигация:**
- Убедиться что локальный Redis не запущен (не конфликтует с K8s).
- Проверить доступ репозитория: `curl -s https://charts.bitnami.com/bitnami/index.yaml | head -5`.
- Если репозиторий недоступен — скачать чарт вручную: `helm pull bitnami/redis --untar --untardir /tmp && helm install /tmp/redis/...`.

**Статус:** `NOT_BLOCKED` — репозиторий Bitnami публичен и надёжен.

### Блокер 3: Пароль не сохраняется между сессиями

**Контекст:** Пароль генерируется случайно через `openssl rand`. При перезапуске терминала/сессии пароль теряется, и нельзя будет подключиться к существующему Redis в кластере.

**Митигация:** После создания Secret записать пароль в `docs/state.md` для сохранения между сессиями. В продакшене использовать Kubernetes Secrets с external secret manager, но для локального стенда достаточно сохранения в state.md.

---

## 10. Итоговый чеклист изменений

- [ ] Minikube запущен с `--driver=docker`, `--cpus=2`, `--memory=4096`
- [ ] Аддоны `ingress` и `metrics-server` включены
- [ ] Namespace `go-service` создан
- [ ] Secret `redis-secret` с паролем Redis создан
- [ ] Redis (bitnami/redis, standalone) установлен через Helm
- [ ] Redis отвечает на PING
- [ ] Образ `go-service:local` загружен в Minikube
- [ ] `kubectl top nodes` возвращает метрики
- [ ] Все проверки из раздела 5 выполнены и отмечены
- [ ] `k8s/redis-secret.yaml` сохранён (но не закоммичен в Git)
- [ ] `k8s/` директория создана
- [ ] `docs/state.md` обновлён
- [ ] `docs/plan.md` обновлён: этап 08 → `completed`

---

## Сводка

- **Создаётся:** `k8s/namespace.yaml`, `k8s/redis-secret.yaml`, `k8s/minikube-start.sh`, `k8s/check-redis.sh` (скрипты для воспроизводимости).
- **Меняется:** `docs/state.md` (checkpoint), `docs/plan.md` (статус этапа 08).
- **Не меняется:** Go-код, `go.mod`, `go.sum`, `Dockerfile`, `.dockerignore`.
- **Зависит от:** этапа 07 (образ `go-service:local` собран).
- **Блокирует:** этапы 09–10 (Deployment, Service, HPA требуют работающий Redis).
- **Риск:** архитектура узла Minikube должна совпадать с архитектурой бинарника Go-сервиса (amd64).
