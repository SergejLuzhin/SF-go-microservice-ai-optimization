# State Checkpoint

**Текущий этап:** 08 — Minikube, Redis и Metrics Server — `completed`
**Следующий этап:** 09 — Deployment, Service, ConfigMap и Ingress приложения — `pending`

## Готовое
- Minikube v1.39.0 запущен (`--driver=docker`, `--cpus=2`, `--memory=4096`).
- Аддоны `ingress` и `metrics-server` включены.
- Namespace `go-service` создан.
- Secret `redis-secret` с паролем Redis создан.
- Redis (bitnami/redis 28.3.17, app version 8.10.3) развёрнут как StatefulSet `redis-master` в standalone-режиме.
- Redis отвечает на PING (`PONG`).
- Docker-образ `go-service:local` загружен в Minikube.
- `kubectl top nodes` работает (metrics-server активен).

### Этап 08 — Minikube, Redis и Metrics Server
- Миниклад: `minikube start --driver=docker --cpus=2 --memory=4096 --addons=ingress --addons=metrics-server`.
- Узел: `minikube`, STATUS=Ready, arch=arm64, OS=Debian 12, K8s v1.37.0.
- Redis-пароль: сохранён в `k8s/.redis-password` (не в Git).
- Helm-чарт: `bitnami/redis` standalone, `persistence.enabled=false`, `replica.replicaCount=0`.
- Чарт создаёт `StatefulSet` (не Deployment) — это стандартное поведение bitnami-чарта.
- Архитектура Go-бинарника: `amd64` (из Dockerfile `GOARCH=amd64`), контейнер `arm64/linux`. Запускается на arm64-узле (возможно, через QEMU binfmt в Minikube Docker-драйвере).
- Созданы файлы: `k8s/namespace.yaml`, `k8s/redis-secret.yaml` (не в Git), `k8s/check-redis.sh`, `k8s/minikube-start.sh`, `.gitignore`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/namespace.yaml` | **Создан** (этап 08) — манифест namespace |
| `k8s/redis-secret.yaml` | **Создан** (этап 08) — Secret с паролем Redis (не в Git) |
| `k8s/.redis-password` | **Создан** (этап 08) — пароль Redis (не в Git) |
| `k8s/check-redis.sh` | **Создан** (этап 08) — скрипт проверки Redis |
| `k8s/minikube-start.sh` | **Создан** (этап 08) — скрипт запуска Minikube |
| `.gitignore` | **Создан** (этап 08) — исключения Git |
| `stages/stage-08.md` | **Создан** (планировщик) — детальный план этапа |
| `docs/plan.md` | **Изменён** (этап 08) — статус `completed` |

## Ключевые решения
- Драйвер Minikube: `docker` (минимальный overhead на macOS, образы из локального Docker-демона).
- Redis StatefulSet vs Deployment: чарт bitnami/redis создаёт StatefulSet по умолчанию. В README (этап 17) зафиксировать как факт.
- Пароль генерируется через `openssl rand -base64 24`, хранится в `k8s/.redis-password` и `k8s/redis-secret.yaml`.
- `.gitignore` создан с исключением `k8s/redis-secret.yaml` и `k8s/.redis-password`.

## Результаты проверок
| Проверка | Статус |
|---|---|
| `kubectl get nodes` — узел Ready | PASS (автор этапа) |
| Архитектура узла проверена | PASS (arm64, QEMU для amd64 бинарника) |
| Аддон ingress — enabled | PASS (автор этапа) |
| Аддон metrics-server — enabled | PASS (автор этапа) |
| Namespace `go-service` создан | PASS (автор этапа) |
| Secret `redis-secret` существует | PASS (автор этапа) |
| Redis pod — Running/Ready | PASS (1/1, автор этапа) |
| Redis PING → PONG | PASS (автор этапа) |
| `kubectl top nodes` — метрики есть | PASS (автор этапа) |
| Образ `go-service:local` в Minikube | PASS (автор этапа) |
| YAML-манифесты (namespace, secret) | PASS (независимая проверка) |
| `.gitignore` защищает секреты | PASS (независимая проверка) |
| Go-код не изменён | PASS (независимая проверка) |
| `docs/plan.md` статус | PASS (независимая проверка) |
| `docs/state.md` checkpoint | PASS (независимая проверка) |
| Независимая проверка `stage-tester` | PASS (12/12 проверок; инфраструктурные NOT_RUN) |

## Minor-замечания
1. Архитектура узла: `arm64`, Go-бинарник: `amd64`. Тестовый контейнер с Go-бинарником успешно запустился (QEMU binfmt в Minikube Docker-драйвере). Если запуск Go-сервиса (этап 09) падает — перезапустить Minikube с `--arch=amd64` или пересобрать образ для `linux/arm64`.
2. `helm` v4.3.1 — нестандартная версия (возможно, fork или кастомная сборка).
3. Bitnami Redis 28.3.17 использует rolling-теги — для production заменить на фиксированные версии.
4. `k8s/` директория создана, но не закоммичена в Git (нет коммитов от агента).

## Следующий шаг
Этап 09: создать Deployment Go-сервиса с 2 репликами, Service, ConfigMap, HTTP readiness probe на `/healthz`, NGINX Ingress для `/metrics` и `/analyze`. Загрузить образ в Minikube (уже загружен).
