# State Checkpoint

**Текущий этап:** 10 — CPU HPA — `completed`
**Следующий этап:** 11 — Prometheus и Alertmanager — `pending`

## Готовое
- Minikube v1.39.0 запущен (`--driver=docker`, `--cpus=2`, `--memory=4096`).
- Аддоны `ingress` и `metrics-server` включены.
- Namespace `go-service` создан.
- Secret `redis-secret` с паролем Redis создан.
- Redis (bitnami/redis 28.3.17, app version 8.10.3) развёрнут как StatefulSet `redis-master` в standalone-режиме.
- Redis отвечает на PING (`PONG`).
- Docker-образ `go-service:local` загружен в Minikube.
- `kubectl top nodes` работает (metrics-server активен).
- Deployment `go-service` с 2 репликами развёрнут, оба Ready/Running.
- Service `go-service` ClusterIP порт 80 → targetPort 8080.
- ConfigMap `go-service-config` с ENV переменными применён.
- Ingress `go-service-ingress` с классом nginx настроен.
- HPA `go-service-hpa` создан, `ScalingActive: True`, метрики CPU доступны.

### Этап 09 — Deployment, Service, ConfigMap и Ingress приложения
- Образ загружен: `minikube image load go-service:local`.
- `imagePullPolicy: Never` (локальный образ).
- readinessProbe: `httpGet /healthz:8080`, `initialDelaySeconds: 5`, `periodSeconds: 5`, `failureThreshold: 3`.
- CPU request: `50m` (для HPA этапа 10).
- ENV: `REDIS_ADDR` (ConfigMap), `REDIS_PASSWORD` (Secret), `PORT` (ConfigMap), `CACHE_ENABLED` (ConfigMap).
- Ingress: path `/` (Prefix), rewrite-target `/`, backend `go-service:80`.

### Этап 10 — CPU HPA
- HPA `go-service-hpa` (autoscaling/v2) для Deployment `go-service`.
- `minReplicas: 2`, `maxReplicas: 5`.
- CPU target utilization: `70%`.
- `kubectl get hpa` — `TargetCPU: 2%/70%`, без `<unknown>`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/configmap.yaml` | **Создан** (этап 09) — ConfigMap `go-service-config` |
| `k8s/deployment.yaml` | **Создан** (этап 09) — Deployment `go-service`, 2 реплики |
| `k8s/service.yaml` | **Создан** (этап 09) — Service `go-service`, ClusterIP 80→8080 |
| `k8s/ingress.yaml` | **Создан** (этап 09) — Ingress `go-service-ingress`, nginx |
| `stages/stage-09.md` | **Создан** (планировщик) — детальный план этапа |
| `docs/plan.md` | **Изменён** (этап 09) — статус `completed` |
| `k8s/hpa.yaml` | **Создан** (этап 10) — HPA `go-service-hpa`, autoscaling/v2 |
| `stages/stage-10.md` | **Создан** (планировщик) — детальный план этапа |

## Ключевые решения
- `imagePullPolicy: Never` — локальный образ в Minikube, `Always` вызвал бы ImagePullError.
- `path: /` с `pathType: Prefix` — покрывает все эндпоинты одним правилом.
- `rewrite-target: /` — прозрачное перенаправление префиксных путей.
- CPU request 50m — минимальное значение, достаточное для HPA.
- Service порт 80 → targetPort 8080 — инкапсулирует порт контейнера.
- HPA `autoscaling/v2`: target 70% CPU, min 2, max 5 реплик.

## Результаты проверок
| Проверка | Статус |
|---|---|
| `kubectl apply --dry-run=server` без ошибок | PASS |
| 2 реплики Deployment Ready/Running | PASS |
| `go build ./...` — сборка успешна | PASS |
| GET /healthz → 200 | PASS |
| POST /metrics → 200 `{"accepted":true}` | PASS |
| GET /analyze → 200 с аналитикой | PASS |
| GET /metrics → Prometheus-формат | PASS |
| readinessProbe: Pod Ready=True | PASS |
| Service ClusterIP:80 активен | PASS |
| Ingress с классом nginx создан | PASS |
| Go-код не изменён | PASS |
| `docs/plan.md` статус | PASS |
| HPA манифест валиден (dry-run) | PASS |
| HPA создан в кластере | PASS |
| `kubectl get hpa` — нет `<unknown>` | PASS |
| `kubectl describe hpa` — ScalingActive True | PASS |
| deployment.yaml не изменён | PASS |
| `docs/plan.md` статус | PASS |

## Minor-замечания
1. curl через Ingress IP (192.168.49.2:80) недоступен с хоста на macOS — используется `kubectl port-forward` для проверок.
2. JSON-поля в POST /metrics — строчные: `timestamp`, `cpu`, `rps` (не `CPU`/`RPS`).
3. Bitnami Redis использует rolling-теги — для production заменить на фиксированные версии.
4. `k8s/` директория создана, но не закоммичена в Git.

## Следующий шаг
Этап 11: установить Prometheus и Alertmanager (helm chart `prometheus-community/prometheus`, правило алерта на аномалии).
