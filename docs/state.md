# State Checkpoint

**Текущий этап:** 22 — завершён
**Следующий этап:** 23 — Повторить нагрузочные измерения — `pending`

## Готовое
- Этапы 01–22: все completed.
- **Этап 22 completed:** повторены проверки мониторинга и масштабирования.
  - Запущены port-forward'ы для Prometheus (9090), Grafana (3000), Ingress (8080).
  - Проверен Prometheus: 2 реплики, оба `health=up`. ✅ PASS
  - Проверены Grafana дашборды: `go-service-requests` (RPS + p95) и `go-service-analytics` (аномалии/мин). ✅ PASS
  - Проверен алерт HighAnomalyRate: аномалии обнаружены (11 total), но алерт **не сработал** — причина: `scrape_interval=1m` в Prometheus. Рекомендовано `scrape_interval=10-15s`. ❌ FAIL (документировано)
  - Проверен HPA: конфигурация верна (CPU 70%, min=2, max=5, current CPU=2%). ✅ PASS
  - Нагрузочный прогон 3 минуты (800 пользователей): HPA вырос с 2 до 5 реплик. ✅ PASS
    - POST /metrics: 82,809 запросов, 0 ошибок (~480 POST/с)
    - p95 POST: 6ms, p95 GET: 6ms
  - Создано 17 файлов артефактов в `loadtest/stage22_*`.
  - Скриншоты UI: NOT_RUN (требуют ручного выполнения).

## Затронутые файлы
| Файл | Статус |
|---|---|
| `stages/stage-22.md` | **Создан** — детальный план этапа 22 (815 строк) |
| `loadtest/stage22_*.txt` | **Создано** — 12 текстовых артефактов (baseline, checks, results) |
| `loadtest/stage22_*.json` | **Создано** — JSON-дампы Prometheus API и Grafana dashboards |
| `loadtest/stage22_locust.log` | **Создан** — лог нагрузочного прогона |
| `loadtest/stage22_hpa_timeline.txt` | **Создан** — таймлайн HPA каждые 15 сек |
| `loadtest/stage22_hpa_analysis.txt` | **Создан** — анализ масштабирования |
| `loadtest/stage22_results.txt` | **Создан** — итоговый файл результатов |
| `loadtest/stage22__*.csv` | **Создано** — CSV отчёты Locust |
| `refactor-plan.md` | **Изменён** — этап 22 → `completed`, добавлены результаты |

## Результаты проверок (этап 22)
| Критерий | Статус |
|---|---|
| AC-1: Prometheus ≥2 реплики, health=up | PASS |
| AC-2: Grafana дашборд Requests с RPS+p95 | PASS |
| AC-3: Grafana дашборд Analytics с аномалиями | PASS |
| AC-4: Alertmanager HighAnomalyRate firing | FAIL (scrape_interval=1m) |
| AC-5: HPA CPU 70%, min=2, max=5, metric≠unknown | PASS |
| AC-6: HPA рост до ≥4 реплик | PASS (вырос до 5) |
| AC-7: Результаты сохранены | PASS |
| AC-8: Скриншоты сохранены | NOT_RUN |

## Известные проблемы
- **Алерт Alertmanager не срабатывает** при scrape_interval=1m: правило `increase(...[1m])` требует ≥2 точек данных за 1 минуту, но scrape происходит раз в минуту — одной точки недостаточно. Решение: снизить `scrape_interval` до 10-15s (изменение Prometheus config).
- **Скриншоты не выполнены**: автоматизированный доступ к UI не предусмотрен, требуется ручное выполнение.

## Следующий шаг
Этап 23 — Повторить нагрузочные измерения: отдельный сценарий только `POST /metrics`, 500 POST/с × 5 мин, затем 1000 POST/с × 1 мин с устойчивым интервалом. Сравнение с целями плана (`docs/plan.md`).
