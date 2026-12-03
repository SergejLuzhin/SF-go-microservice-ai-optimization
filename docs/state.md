# State Checkpoint

**Текущий этап:** 13 — Сценарий Locust и короткая проверка — `completed`
**Следующий этап:** 14 — Пятиминутный прогон 500 RPS через Minikube — `pending`

## Готовое
- Этапы 01–12: все completed (сервис, Redis, K8s, Prometheus, Grafana).
- **Этап 13 completed:** сценарий Locust создан и проверен.
  - `loadtest/locustfile.py` — класс `MetricsUser` с @task(3) `post_metric` и @task(1) `get_analyze`.
  - `loadtest/requirements.txt` — `locust>=2.0.0`.
  - Короткий прогон: 10 пользователей, 2/с, 20 секунд → 146 запросов (116 POST + 30 GET), 0 ошибок, p95 = 14ms.
  - Prometheus-счётчик: `go_service_metrics_accepted_total 133` (подтверждено через pod exec).
  - `GET /analyze` возвращает `{prediction, isAnomaly, windowSize, isWarmup}`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `loadtest/locustfile.py` | **Создан** (этап 13) — сценарий Locust |
| `loadtest/requirements.txt` | **Создан** (этап 13) — зависимости |
| `loadtest/locust_output.txt` | **Создан** (этап 13) — вывод прогона |
| `stages/stage-13.md` | **Создан** (этап 13) — детальный план |
| `docs/plan.md` | **Изменён** (этап 13) — статус `completed` |
| `docs/state.md` | **Изменён** (этап 13) — checkpoint |

## Результаты проверок (этап 13)
| Проверка | Статус |
|---|---|
| Файлы созданы и корректны | PASS |
| Локальный запуск без ошибок импорта | PASS |
| Короткий прогон завершается | PASS (146 req, 0 fail, p95=14ms) |
| Locust-статистика: RPS, errors, p95 | PASS |
| Prometheus-счётчик увеличился | PASS (133 через pod exec) |
| GET /analyze возвращает данные | PASS |
| p95 гистограмма Prometheus | NOT_RUN (port-forward Prometheus не доступен с хоста) |
| Go-код и YAML не изменены | PASS |
| stages/stage-13.md актуален | PASS |

## Minor-замечания
1. `--expect-workers=0` в `stages/stage-13.md` невалиден для Locust 2.48.0 (исправлено в реализации).
2. Ingress недоступен по IP напрямую (Minikube driver=docker на macOS) — используется `kubectl port-forward` на `svc/ingress-nginx-controller`.
3. Prometheus port-forward с хоста даёт ошибку парсинга; метрики проверены через `kubectl exec`.

## Следующий шаг
Этап 14: пятиминутный прогон 500 RPS через Ingress с проверкой HPA-масштабирования (рост до ≥4 реплик).
