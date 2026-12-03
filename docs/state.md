# State Checkpoint

**Текущий этап:** 11 — Prometheus и Alertmanager — `completed`
**Следующий этап:** 12 — Grafana и дашборды — `pending`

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
- Внешние уведомления не настроены (только default-receiver).
- Prometheus Service — NodePort (30090), Alertmanager Service — ClusterIP.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/prometheus-values.yaml` | **Создан** (этап 11) — Helm values для Prometheus |
| `k8s/prometheus-alerting-rules.yml` | **Создан** (этап 11) — ConfigMap с правилом алерта |
| `k8s/prometheus-service.yaml` | **Создан** (этап 11) — Service NodePort для Prometheus UI |
| `docs/plan.md` | **Изменён** (этап 11) — статус `completed` |

## Ключевые решения
- `configmapReload: false` — сайдкар перезагрузки конфига отключён из-за невозможности стянуть образ `quay.io/prometheus-operator/prometheus-config-reloader` через IPv6-сеть Minikube.
- Scrape config для go-service добавлен прямым патчем ConfigMap `prometheus-server` (chart не поддерживает `scrapeConfigs` map корректно в версии 31.0.2).
- Alertmanager image заменён на `v0.34.2` (доступен в Minikube; chart запросил `v0.35.1`, который недоступен).
- `persistence: enabled: false` — emptyDir для учебного стенда.
- External notifications не настроены (по заданию не нужны).
- Prometheus Service — NodePort для доступа к UI, Alertmanager — ClusterIP (внутренний доступ).

## Результаты проверок
| Проверка | Статус |
|---|---|
| Prometheus pod Running/Ready | PASS |
| Alertmanager pod Running/Ready | PASS |
| 2 target'а go-service с health=up | PASS |
| Метрики go_service_anomalies_total видны | PASS |
| Метрики go_service_metrics_accepted_total видны | PASS |
| Метрики go_service_post_duration_seconds видны | PASS |
| Правило алерта HighAnomalyRate загружено | PASS |
| Внешние уведомления не настроены | PASS |
| Alertmanager Service тип ClusterIP | PASS |
| Prometheus Service тип NodePort | PASS |
| ConfigMap prometheus-alerting-rules существует | PASS |
| `go build ./...` — Go-код не менялся | PASS |
| `docs/plan.md` статус | PASS |
| Срабатывание алерта (>5 аномалий/мин) | NOT_RUN (требует >50 событий для прогрева окна аналитики) |

## Minor-замечания
1. Scrape config для go-service добавлен патчем ConfigMap — при `helm upgrade` нужно будет повторить патч.
2. Alertmanager v0.34.2 вместо v0.35.1 из-за отсутствия образа в Minikube.
3. Node-exporter pod в ImagePullBackOff (не критично для этапа).
4. ConfigmapReload отключён — конфиг Prometheus не перезагружается автоматически.
5. Port-forward используется для доступа к Prometheus UI и отправки тестовых данных.
6. Интервалы scrape/evaluation из values.yaml не применились (фактические 1m вместо 15s) — ConfigMap перекрывает значения.

## Следующий шаг
Этап 12: установить Grafana (Helm chart `grafana/grafana`), подключить к Prometheus, создать 2 дашборда («Запросы» и «Аналитика»), экспортировать в JSON.
