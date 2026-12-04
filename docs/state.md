# State Checkpoint

**Текущий этап:** 19 — Исправить маршрутизацию Ingress — `completed`
**Следующий этап:** 20 — Проверить реальный Redis — `pending`

## Готовое
- Этапы 01–18 задачи: все completed.
- **Этап 18 completed:** исправлена обработка ошибок Redis в `HandlePostMetrics`.
  - Добавлено поле `Err error` в `engine.Result`.
  - `engine.Run()` заполняет `Err` при ошибке `UpdateAndRead`.
  - `HandlePostMetrics` проверяет `result.Err != nil` → отвечает `503`, не инкрементирует счётчики.
  - Добавлены регрессионные тесты.
- **Этап 19 completed:** исправлена маршрутизация NGINX Ingress.
  - Удалена аннотация `rewrite-target: /` из `k8s/ingress.yaml`.
  - Добавлены три явных правила маршрутизации: `/metrics` (Prefix), `/analyze` (Prefix), `/healthz` (Exact).
  - Все три маршрута прошли проверку через Ingress (порт 8080 → port-forward к ingress-nginx-controller).
  - `POST /metrics` → 200, `{"accepted":true,"anomaly":true}`.
  - `GET /analyze` → 200, JSON с `prediction`, `isAnomaly`, `windowSize`, `isWarmup`.
  - `GET /metrics` → 200, Prometheus exposition format.
  - `GET /healthz` → 200, `{"status":"ok"}`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/ingress.yaml` | **Изменён** — удалён `annotations` с `rewrite-target: /`, добавлены 3 явных правила маршрутизации |
| `refactor-plan.md` | **Изменён** — этап 19 → `completed` |
| `stages/stage-19.md` | **Изменён** — статус → `completed` |

## Результаты проверок (этап 19)
| Проверка | Статус |
|---|---|
| `gofmt -l` — без изменений | PASS |
| `go build ./...` без ошибок | PASS |
| `go test ./...` без ошибок | PASS (5 пакетов) |
| `go test -race ./...` без race | PASS |
| `kubectl apply --dry-run=client` валидация | PASS |
| `kubectl apply` — применение манифеста | PASS |
| Ingress имеет ADDRESS | PASS (192.168.49.2) |
| AC-1: rewrite-target удалён | PASS |
| AC-2: правило `/metrics` (Prefix) | PASS |
| AC-3: правило `/analyze` (Prefix) | PASS |
| AC-4: правило `/healthz` (Exact) | PASS |
| AC-5: бэкенд go-service:80 | PASS |
| AC-6: dry-run проходит | PASS |
| AC-7: POST /metrics → 200 | PASS (проверено реализатором) |
| AC-8: GET /analyze → 200 | PASS (проверено реализатором) |
| AC-9: GET /metrics → 200 Prometheus | PASS (проверено реализатором) |
| AC-10: GET /healthz → 200 | PASS (проверено реализатором) |
| `git diff --check` — без проблем | PASS |

## Следующий шаг
Этап 20 — Проверить реальный Redis: добавить/уточнить интеграционные тесты для настоящего Redis, проверить атомарное обновление окна, кэш, TTL и ошибку записи.
