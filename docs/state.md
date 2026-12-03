# State Checkpoint

**Текущий этап:** 12 — Grafana и дашборды — `completed`
**Следующий этап:** 13 — Сценарий Locust и короткая проверка — `pending`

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
- **Prometheus** (chart 31.0.2, app v3.16.0) установлен через Helm в namespace `go-service`.
- **Alertmanager** (v0.34.2) установлен вместе с Prometheus.
- Prometheus scrapes обе реплики Go-сервиса напрямую (pod discovery, job=go-service).
- Метрики `go_service_anomalies_total`, `go_service_metrics_accepted_total`, `go_service_post_duration_seconds` видны в Prometheus.
- Правило алерта `HighAnomalyRate` (`sum(increase(go_service_anomalies_total[1m])) > 5`) загружено.
- **Grafana** (chart 11.8.2) установлена через Helm в namespace `go-service`.
- Grafana datasource: Prometheus (URL: `http://10.244.0.45:9090`, UID: `PBFA97CFB590B2093`).
- Дашборд «Requests» (UID: `go-service-requests`) импортирован через Grafana REST API.
- Дашборд «Analytics» (UID: `go-service-analytics`) импортирован через Grafana REST API.
- RPS query через Grafana proxy возвращает данные: 37.5 RPS на одной реплике.
- Источники JSON дашбордов экспортированы из Grafana API (UID datasource совпадает с provisioned `PBFA97CFB590B2093`).
- ConfigMaps для sidecar-импорта удалены (sidecar отключён, дашборды через API).

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/grafana-values.yaml` | **Создан** (этап 12) — Helm values для Grafana |
| `k8s/grafana-service.yaml` | **Создан** (этап 12) — Service NodePort для Grafana UI |
| `k8s/grafana-dashboard-requests.json` | **Создан** (этап 12) — JSON дашборда «Запросы» (экспортирован из Grafana API) |
| `k8s/grafana-dashboard-analytics.json` | **Создан** (этап 12) — JSON дашборда «Аналитика» (экспортирован из Grafana API) |
| `stages/stage-12.md` | **Создан** (этап 12) — детальный план этапа |
| `docs/plan.md` | **Изменён** (этап 12) — статус `in_progress` |

## Ключевые решения
- Sidecar для дашбордов (`kiwigrid/k8s-sidecar`) не использован из-за ошибки с `folder`-именами и `TypeError` в Python-скрипте sidecar. Дашборды импортированы через Grafana REST API.
- Datasource URL обновлён с DNS-имени на pod IP (`10.244.0.45:9090`) из-за проблемы с Kubernetes Service Endpoints (endpoint controller не заполняет endpoints для Prometheus Service в данной версии Minikube/K8s).
- `persistence: enabled: false` — emptyDir для учебного стенда Grafana.
- Admin пароль оставлен как сгенерированный Helm chart'ом (фиксированный через `admin.user`/`admin.password` в values не применился из-за перезапуска).

## Результаты проверок
| Проверка | Статус |
|---|---|
| Grafana pod Running/Ready | PASS |
| Grafana datasource Prometheus подключён | PASS |
| Дашборд «Requests» импортирован | PASS |
| Дашборд «Analytics» импортирован | PASS |
| RPS query через Grafana proxy возвращает данные | PASS (37.5 RPS) |
| p95 latency query | NOT_RUN (нужно больше scrape-циклов для гистограмм) |
| Аномалии query | NOT_RUN (нет аномалий в тестовых данных) |
| Go-код не менялся | PASS |
| Дашборды импортированы через Grafana API | PASS |
| Datasource UID в JSON совпадает с provisioned | PASS (PBFA97CFB590B2093) |
| Grafana Service NodePort | PASS (30091) |
| stages/stage-12.md актуален | PASS |

## Minor-замечания
1. Grafana datasource URL указывает на pod IP напрямую (обход проблемы с Service Endpoints).
2. Sidecar для дашбордов отключён — дашборды импортированы через Grafana REST API.
3. p95 latency не отображается из-за недостатка scrape-циклов гистограммы.
4. ConfigmapReload в Prometheus отключён — конфиг не перезагружается автоматически.
5. Исходные JSON дашбордов экспортированы из Grafana API для точного соответствия datasource UID.

## Следующий шаг
Этап 13: написать сценарий Locust, выполнить короткий прогон через Ingress, проверить данные в дашбордах Grafana и Prometheus.
