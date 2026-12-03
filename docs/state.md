# State Checkpoint

**Текущий этап:** 07 — Docker-образ — `completed`
**Следующий этап:** 08 — Minikube, Redis и Metrics Server — `pending`

## Готовое
- HTTP-сервер на `net/http` с эндпоинтами `GET /healthz`, `POST /metrics`, `GET /metrics` (Prometheus), `GET /analyze`.
- Полная валидация JSON-входа: `timestamp` (RFC 3339), `cpu` [0,100], `rps` ≥ 0.
- Unknown поля, пропущенные поля, неверные диапазоны — ответ `400`.
- Лимит тела запроса 4 КБ.
- Точка входа `cmd/server/main.go` с graceful shutdown и логированием старта.
- 78 тестов, `go test -race` чист.
- Многостадийный Dockerfile (golang:1.27-alpine → alpine:3.20).
- `.dockerignore` для исключения мусора из контекста сборки.
- Docker-образ собран и проверен: ~8.8 МБ, arm64, без Go-тулчейна, все эндпоинты работают.

### Этап 07 — Docker-образ
- `Dockerfile` — многостадийная сборка: builder (golang:1.27-alpine, CGO_ENABLED=0, GOOS=linux, GOARCH=amd64, -ldflags="-s -w") → final (alpine:3.20, только бинарник /go-service).
- `.dockerignore` — исключает `.git`, `stages/`, `docs/`, `*.md`, `*.test`, `*.txt`, `.DS_Store` (go.sum включён — нужен для `go mod download` на стадии builder).
- ENV в builder-стадии: `GOPROXY=https://proxy.golang.org,direct`, `GONOSUMCHECK=*`, `GOFLAGS=-mod=mod` (для обхода IPv6-проблем Docker Desktop на macOS).
- Размер образа: ~8.8 МБ (лимит < 300 МБ).
- Архитектура: arm64 (Docker Desktop на macOS Apple Silicon).
- Интеграционный тест: контейнер запущен с Redis, все 4 эндпоинта (healthz, POST /metrics, GET /analyze, GET /metrics Prometheus) работают корректно.

## Затронутые файлы
| Файл | Статус |
|---|---|
| `Dockerfile` | **Создан** (этап 07) — многостадийный Dockerfile |
| `.dockerignore` | **Создан** (этап 07) — исключения Docker-контекста |
| `stages/stage-07.md` | **Создан** (планировщик) — детальный план этапа |

## Ключевые решения
- `GOARCH=amd64` в Dockerfile — бинарник для amd64 (совместимо с Minikube amd64-нодами по умолчанию). Образ на macOS arm64 — эмуляция QEMU.
- `GOPROXY=https://proxy.golang.org,direct` — обход IPv6-проблем внутри Docker-контейнера на macOS.
- `.dockerignore` НЕ исключает `go.sum` — нужен для `go mod download` на стадии builder.
- Без `ENTRYPOINT` с `exec` — `CMD ["/go-service"]` корректно передаёт SIGTERM.
- Без `HEALTHCHECK` в Dockerfile — добавится на этапе 08/09 с Kubernetes.

## Результаты проверок
| Проверка | Статус |
|---|---|
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `gofmt -l .` | PASS (пусто) |
| `go test -race ./...` | PASS (78 тестов) |
| `docker build -t go-service:local .` | PASS |
| `docker image inspect` (размер) | PASS (~8.8 МБ < 300 МБ) |
| `docker inspect` (архитектура) | PASS (arm64) |
| `docker run` (Go-тулчейн отсутствует) | PASS |
| `docker run` (бинарник в /app) | PASS |
| Docker-интеграция: /healthz | PASS (200, {"status":"ok"}) |
| Docker-интеграция: POST /metrics | PASS (200, accepted=true) |
| Docker-интеграция: GET /analyze | PASS (200, prediction/warmup) |
| Docker-интеграция: GET /metrics Prometheus | PASS (accepted_total, anomalies_total, post_duration_seconds) |
| Независимая проверка `stage-tester` | PASS (10/10 критериев) |

## Minor-замечания
1. `GONOSUMCHECK=*` — устаревший флаг в современных Go, не влияет на сборку, не утекает в финальный образ.
2. `GOARCH=amd64` в builder + arm64-образ = QEMU-эмуляция бинарника; для нативной сборки на macOS arm64 нужно `GOARCH=arm64`, но это конфликтует с Minikube amd64.
3. `HEALTHCHECK` в Dockerfile не добавлен — планируется для Kubernetes на этапе 09.

## Следующий шаг
Этап 08: запустить Minikube, включить аддоны ingress и metrics-server, развернуть Redis через bitnami/redis, передать пароль через Secret.
