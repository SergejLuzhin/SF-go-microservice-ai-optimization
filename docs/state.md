# State Checkpoint

**Текущий этап:** 22 — Повторить проверки мониторинга и масштабирования — `pending`
**Следующий этап:** 22 — Повторить проверки мониторинга и масштабирования

## Готовое
- Этапы 01–19 задачи: все completed.
- **Этап 20 completed:** проверен реальный Redis — добавлены интеграционные тесты.
  - Создан `internal/redisclient/integration_test.go` (build-тег `redis`) — 9 тестов.
  - Создан `internal/http/integration_test.go` (build-тег `redis`) — 2 HTTP-теста.
  - Обновлён `README.md` — добавлена секция "Интеграционные тесты Redis".
  - Все тесты прошли на реальном Redis (Docker redis:7-alpine), включая race-детектор.
- **Этап 21 completed:** сделано развёртывание воспроизводимым.
  - Обновлён `k8s/check-redis.sh` — label `app.kubernetes.io/name=redis` → `app.kubernetes.io/component=master` (совместимость с bitnami/redis).
  - Полностью переписан `README.md` — 10-шаговое развёртывание (Minikube → Redis Helm → образ → манифесты → Prometheus/Grafana Helm → импорт дашбордов → Ingress → нагрузочный тест).
  - Добавлены секции: "Проверки воспроизводимости", "Ограничения".
  - Все 11 критериев приёмки (AC-1…AC-11) подтверждены субагентом `stage-tester`.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `k8s/check-redis.sh` | **Изменён** — 1 строка: исправлен label для bitnami/redis |
| `README.md` | **Изменён** — полная переборка секций развёртывания, мониторинга, нагрузочного тестирования; добавлены "Проверки воспроизводимости" и "Ограничения" |
| `refactor-plan.md` | **Изменён** — этап 21 → `completed` |
| `stages/stage-21.md` | **Создан** — детальный план этапа 21 |

## Результаты проверок (этап 21)
| Проверка | Статус |
|---|---|
| `bash -n k8s/check-redis.sh` | PASS |
| `kubectl apply --dry-run=server` (9 манифестов) | PASS |
| Документальное сверение Helm-чартов (AC-3) | PASS |
| README — 10-шаговое развёртывание (AC-4) | PASS |
| README — проверка образа (AC-5) | PASS |
| README — доступ через Ingress (AC-6) | PASS |
| README — нагрузочный тест (AC-7) | PASS |
| README — секция "Ограничения" (AC-8) | PASS |
| `go build ./...` | PASS |
| `go test ./...` (6 пакетов) | PASS |
| `go test -race ./...` | PASS |
| `gofmt -l .` | PASS |
| Независимая проверка `stage-tester` | STATUS: PASS |

## Следующий шаг
Этап 22 — Повторить проверки мониторинга и масштабирования: Prometheus (up=1 на каждую реплику), Grafana дашборды, алерт Alertmanager, HPA (CPU 70%, рост до 4 реплик), сохранение таймлайна HPA.
