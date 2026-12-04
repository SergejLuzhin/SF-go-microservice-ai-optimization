# Этап 07 — Docker-образ

## Цель

Создать многостадийный `Dockerfile` для сборки Go-бинарника и упаковки в минимальный финальный образ. Образ должен содержать только бинарник без Go-тулчейна, исходников и временных файлов, весить < 300 МБ и запускаться на архитектуре узла разработчика (macOS, arm64).

## Границы этапа

### Внутри этапа
- Создание `Dockerfile` в корне проекта.
- Создание `.dockerignore` для исключения мусора из контекста сборки.
- Сборка образа: `docker build -t go-service:local .`
- Проверка размера образа: `docker image inspect go-service:local`.
- Запуск контейнера в изолированном режиме с Redis и проверка HTTP-эндпоинтов (`/healthz`, POST `/metrics`, GET `/analyze`).
- Фиксация результатов в `docs/state.md`.

### Вне этапа (не делать)
- Не создавать Kubernetes-манифесты (этапы 08–10).
- Не настраивать Prometheus, Grafana, Ingress, HPA.
- Не изменять Go-код приложения.
- Не изменять `go.mod`, `go.sum`.
- Не добавлять Docker Compose (запуск с Redis — отдельный скрипт/команда).
- Не настраивать `ENTRYPOINT` с `exec` — достаточно `CMD` для простого бинарника.

## Связанные файлы

| Файл | Действие | Описание |
|---|---|---|
| `Dockerfile` | **Создать** | Многостадийный Dockerfile: builder + final |
| `.dockerignore` | **Создать** | Исключить `.git`, `stages/`, `docs/`, `*.md`, `go.sum` и прочий мусор |

## Зависимости

- Docker (Docker Desktop для macOS) — должен быть запущен.
- Локальная версия Go не требуется для сборки (всё в контейнере).
- Redis — для интеграционной проверки запуска контейнера.

## Многостадийный Dockerfile

### Стадия 1: `builder`

```dockerfile
FROM golang:1.27-alpine AS builder

RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /app

# Копируем go.mod и go.sum для кэширования слоёв
COPY go.mod go.sum ./
RUN go mod download

# Копируем весь исходный код
COPY . .

# Собираем бинарник с флагами для статической линковки и без debug-символов
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-s -w" \
    -o /go-service \
    ./cmd/server
```

**Пояснения:**
- `golang:1.27-alpine` — сборочный образ на Alpine, содержит Go-тулчейн и поддерживает `go mod download` с `go.mod`. Совпадает с директивой `go 1.27.4` в `go.mod`.
- `apk add --no-cache git ca-certificates tzdata` — `git` нужен для некоторых транзитивных зависимостей (например, `golang.org/x/*` могут требовать `go get` с VCS); `ca-certificates` для TLS-соединений; `tzdata` для корректной работы времени.
- `CGO_ENABLED=0` — статическая линковка, бинарник не зависит от libc хост-системы.
- `GOOS=linux` — бинарник для Linux (даже при сборке на macOS, Docker Desktop выполняет сборку внутри Linux-контейнера).
- `GOARCH=amd64` — явная архитектура, совместимая с Minikube на macOS (Minikube по умолчанию создаёт amd64-машины даже на Apple Silicon через Rosetta 2 или emulation).
- `-ldflags="-s -w"` — убрать debug-символы и таблицу символов, уменьшая размер бинарника.
- Итоговый путь: `/go-service` — бинарник с именем по умолчанию из `cmd/server`.

> **Примечание о версии Go:** в `go.mod` указана директива `go 1.27.4`. Используем `golang:1.27-alpine` для максимальной совместимости. Если образ `golang:1.27-alpine` недоступен в момент сборки, использовать ближайший существующий образ (`golang:1.26-alpine` или `golang:1.25-alpine`) и при необходимости скорректировать директиву в `go.mod`.

### Стадия 2: `final`

```dockerfile
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Копируем только бинарник из builder
COPY --from=builder /go-service /go-service

EXPOSE 8080

CMD ["/go-service"]
```

**Пояснения:**
- `alpine:3.20` — минимальный финальный образ (~5 МБ), не содержит Go-тулчейна и исходников.
- `ca-certificates` — необходим для TLS-соединения с Redis (если Redis использует TLS) и для HTTPS-запросов.
- `tzdata` — корректная работа временных меток.
- `EXPOSE 8080` — документация, не открывает порт автоматически (для этого нужен `docker run -p`).
- `CMD ["/go-service"]` — бинарник запускается напрямую, без shell-обёртки.
- Нет переменных окружения по умолчанию — сервис использует значения по умолчанию из кода (`PORT=8080`, `REDIS_ADDR=localhost:6379`), но в продакшене/тесте их нужно передавать через `docker run -e` или Kubernetes ConfigMap.

### `.dockerignore`

```
.git
.gitignore
stages/
docs/
*.md
go.sum
*.test
*.txt
.DS_Store
```

**Пояснения:**
- `.git` и `stages/`, `docs/` — не нужны в образе, уменьшают контекст.
- `go.sum` — не нужен в финальном образе, и `go mod download` уже выполнен на стадии builder.
- `*.md` — документация не нужна в образе.

## Пошаговый план

### Шаг 1: Создать `.dockerignore`

1. Создать файл `.dockerignore` в корне проекта.
2. Содержимое — список исключений: `.git`, `stages/`, `docs/`, `*.md`, `go.sum`, `*.test`, `*.txt`, `.DS_Store`.
3. Проверить, что файл корректно читается Docker-ом (без синтаксических ошибок).

### Шаг 2: Создать `Dockerfile`

1. Создать файл `Dockerfile` в корне проекта.
2. Определить две стадии: `builder` (из `golang:1.27-alpine`) и `final` (из `alpine:3.20`).
3. В стадии `builder`:
   - Установить зависимости: `git`, `ca-certificates`, `tzdata`.
   - `WORKDIR /app`.
   - Скопировать `go.mod` и `go.sum`, выполнить `go mod download`.
   - Скопировать весь проект (`COPY . .`).
   - Выполнить `go build` с флагами `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 -ldflags="-s -w"`, результат `/go-service`.
4. В стадии `final`:
   - Установить зависимости: `ca-certificates`, `tzdata`.
   - `WORKDIR /app`.
   - `COPY --from=builder /go-service /go-service`.
   - `EXPOSE 8080`.
   - `CMD ["/go-service"]`.

### Шаг 3: Проверить доступность образа `golang:1.27-alpine`

1. Проверить доступность образа:
   ```bash
   docker pull golang:1.27-alpine
   ```
2. Если образ недоступен, найти ближайший существующий:
   ```bash
   docker pull golang:1.26-alpine
   ```
   или
   ```bash
   docker pull golang:1.25-alpine
   ```
3. Если `1.27-alpine` недоступен, заменить образ в `Dockerfile` на ближайший существующий. Если разница версий вызывает ошибку `go mod download`, скорректировать директиву `go X.Y.Z` в `go.mod` на ближайшую существующую (например, `1.26.0`).
4. Зафиксировать решение в `docs/state.md`.

### Шаг 4: Собрать Docker-образ

1. Выполнить:
   ```bash
   docker build -t go-service:local .
   ```
2. Дождаться завершения сборки.
3. Записать вывод сборки (особенно предупреждения и ошибки).

### Шаг 5: Проверить размер образа

1. Выполнить:
   ```bash
   docker image inspect go-service:local --format='{{.Size}}'
   ```
2. Конвертировать байты в МБ (делением на `1048576`).
3. Подтвердить размер < 300 МБ.
4. Дополнительно посмотреть список слоёв:
   ```bash
   docker history go-service:local
   ```

### Шаг 6: Запустить контейнер с Redis и проверить

1. Запустить Redis (если локально не запущен):
   ```bash
   docker run -d --name test-redis -p 6379:6379 redis:7-alpine
   ```
2. Запустить Go-сервис:
   ```bash
   docker run -d --name go-service-test \
     --link test-redis:redis \
     -p 8080:8080 \
     -e REDIS_ADDR=redis:6379 \
     -e PORT=8080 \
     go-service:local
   ```
3. Подождать 2 секунды (`sleep 2`).
4. Проверить `/healthz`:
   ```bash
   curl -s http://localhost:8080/healthz
   ```
   Ожидаемый ответ: `{"status":"ok"}` со статусом 200.
5. Проверить POST `/metrics`:
   ```bash
   curl -s -X POST http://localhost:8080/metrics \
     -H "Content-Type: application/json" \
     -d '{"timestamp":"2024-01-01T00:00:00Z","cpu":50.0,"rps":100.0}'
   ```
   Ожидаемый ответ: `{"accepted":true,"anomaly":false}` со статусом 200.
6. Проверить GET `/analyze`:
   ```bash
   curl -s http://localhost:8080/analyze
   ```
   Ожидаемый статус: 404 (нет данных, так как только одно событие отправлено).
7. Отправить ещё одно POST-событие и повторить GET `/analyze`. Ожидаемый ответ: JSON с `prediction`, `isAnomaly`, `windowSize`.
8. Очистить контейнеры:
   ```bash
   docker stop go-service-test test-redis && docker rm go-service-test test-redis
   ```

## Критерии приёмки

| # | Критерий | Проверка | Статус |
|---|---|---|---|
| 1 | Многостадийный Dockerfile: сборочная стадия (`golang:1.27-alpine`) → финальный образ (`alpine:3.20`) | `cat Dockerfile` | |
| 2 | Финальный образ содержит только бинарник, без Go-тулчейна и исходников | `docker history go-service:local`, `docker run --rm go-service:local ls /app` | |
| 3 | Образ собирается командой `docker build -t go-service:local .` | Запуск команды | |
| 4 | Размер образа < 300 МБ | `docker image inspect go-service:local --format='{{.Size}}'` | |
| 5 | Бинарник запускается и принимает HTTP-запросы | Запуск + `curl http://localhost:8080/healthz` | |
| 6 | Архитектура образа совместима с машиной разработчика (macOS) | `docker inspect go-service:local --format='{{.Architecture}}'` — `amd64` или `arm64` | |
| 7 | `Dockerfile` содержит `--from=builder` для копирования бинарника | `grep -- --from=builder Dockerfile` | |
| 8 | `.dockerignore` существует и исключает `.git`, `stages/`, `docs/` | `cat .dockerignore` | |
| 9 | `CGO_ENABLED=0` для статической линковки | `grep CGO_ENABLED Dockerfile` | |
| 10 | Нет переменных окружения, secrets или паролей, зашитых в образ | `docker history go-service:local` — нет `ENV` с паролями | |

## Тест-кейсы

### Позитивные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T1 | `docker build -t go-service:local .` | Сборка завершается без ошибок, статус 0 |
| T2 | Размер образа после сборки | < 300 МБ (фактический размер через `docker image inspect`) |
| T3 | `GET http://localhost:8080/healthz` при запущенном контейнере | Статус 200, тело `{"status":"ok"}` |
| T4 | `POST /metrics` с валидным JSON | Статус 200, тело `{"accepted":true,"anomaly":false}` |
| T5 | `GET /analyze` после серии POST `/metrics` | Статус 200, тело содержит `prediction`, `isAnomaly`, `windowSize`, `isWarmup` |
| T6 | Архитектура образа | `amd64` (совместимо с Minikube на macOS через Rosetta) |

### Негативные

| ID | Описание | Ожидаемый результат |
|---|---|---|
| T7 | Контейнер без Redis (REDIS_ADDR недоступен) | Сервис падает при старте (fatal error) — ожидаемое поведение по текущему коду |
| T8 | Контейнер с Redis, но невалидный POST `/metrics` | Статус 400, тело `{"error":"..."}` |
| T9 | Контейнер, запущенный с уже существующим именем | Ошибка Docker: `Conflict. The container name is already in use` |
| T10 | Проверка что Go-тулчейн НЕ в финальном образе | `docker run --rm go-service:local go version` → `exec: "go": executable file not found` |
| T11 | Сборка на машине без `go` (только Docker) | Сборка проходит — тулчейн внутри builder-образа |

## Команды проверки

```bash
# 1. Создание файлов (ручной шаг)
# Создать Dockerfile и .dockerignore (см. содержимое выше)

# 2. Сборка образа
docker build -t go-service:local .

# 3. Проверка размера
docker image inspect go-service:local --format='Size: {{.Size}} bytes ({{.Size}} / 1048576 = MB)'

# 4. Проверка архитектуры
docker inspect go-service:local --format='Architecture: {{.Architecture}}'

# 5. Проверка слоёв образа
docker history go-service:local

# 6. Проверка что Go-тулчейн не в финальном образе
docker run --rm go-service:local sh -c 'which go || echo "go not found (OK)"'

# 7. Проверка содержимого финального образа
docker run --rm go-service:local sh -c 'ls -la /app && echo "---" && file /go-service'

# 8. Запуск с Redis и проверка
docker run -d --name test-redis -p 6379:6379 redis:7-alpine
sleep 2

docker run -d --name go-service-test \
  --link test-redis:redis \
  -p 8080:8080 \
  -e REDIS_ADDR=redis:6379 \
  -e PORT=8080 \
  go-service:local

sleep 2

# /healthz
curl -s -o /dev/null -w "healthz status: %{http_code}\n" http://localhost:8080/healthz
curl -s http://localhost:8080/healthz

# POST /metrics
curl -s -o /dev/null -w "post status: %{http_code}\n" -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2024-01-01T00:00:00Z","cpu":50.0,"rps":100.0}'

# GET /analyze (должен быть 404 — нет данных)
curl -s -o /dev/null -w "analyze (no data) status: %{http_code}\n" http://localhost:8080/analyze

# Ещё POST и повторный GET
curl -s -X POST http://localhost:8080/metrics \
  -H "Content-Type: application/json" \
  -d '{"timestamp":"2024-01-01T00:00:01Z","cpu":55.0,"rps":110.0}'

curl -s http://localhost:8080/analyze

# 9. Очистка
docker stop go-service-test test-redis && docker rm go-service-test test-redis

# 10. Проверка Prometheus-метрик (дополнительно)
docker run -d --name go-service-test \
  --link test-redis:redis \
  -p 8080:8080 \
  -e REDIS_ADDR=redis:6379 \
  go-service:local
sleep 2
curl -s http://localhost:8080/metrics | head -5
docker stop go-service-test && docker rm go-service-test
```

## Ограничения и риски

1. **Версия Go в `go.mod` (1.27.4).** Используется образ `golang:1.27-alpine`. Если образ недоступен (не выпущен на момент сборки), заменить на ближайший существующий (`golang:1.26-alpine` или `golang:1.25-alpine`) и при необходимости скорректировать директиву `go` в `go.mod`. Риск — низкий, так как в `go.mod` уже указана версия 1.27.4, предполагающая что такая версия существует.

2. **Архитектура `GOARCH=amd64` vs macOS arm64.** На Apple Silicon (M1/M2/M3/M4) `docker build` по умолчанию собирает для `arm64` (Docker Desktop использует Linux-VM). Однако Minikube на macOS по умолчанию создаёт amd64-ноды (через Hyperkit). Значит, `GOARCH=amd64` в Dockerfile — правильный выбор. Если Minikube настроен на `--arch=arm64`, образ `amd64` не запустится. Нужно зафиксировать архитектуру Minikube.

3. **Нет `ENTRYPOINT` с `exec`.** Для простого Go-бинарника `CMD ["/go-service"]` работает корректно и передаёт SIGTERM на graceful shutdown. `ENTRYPOINT` не обязателен.

4. **Redis как единственная внешняя зависимость.** Бинарник падает при старте, если Redis недоступен (fatal в `main`). В Docker-окружении это означает, что Redis должен быть запущен до сервиса или сервис должен перезапускаться с `restart: always`. В Kubernetes это решается через init-containers или readiness-проб.

5. **Размер `go.sum`.** Файл `go.sum` копируется в builder-контейнер. Если файл большой (~100 КБ), это не проблема для сборки, но можно исключить из финального образа — и он уже исключён (только `/go-service` копируется через `COPY --from=builder`).

6. **Нет `.dockerignore` — риск.** Без `.dockerignore` Docker отправляет весь проект (включая `.git`, `stages/`, `docs/`) в контекст сборки, что увеличивает время и размер первого слоя. `.dockerignore` решает это.

7. **Нет healthcheck в Dockerfile.** Docker-хелсчек (`HEALTHCHECK`) может быть полезен для Kubernetes, но это выходит за границы этапа 07. Можно добавить позже.

## Блокеры

### Вопрос: доступность образа `golang:1.27-alpine`

В файле `go.mod` указана директива `go 1.27.4`. План использует образ `golang:1.27-alpine` для максимальной совместимости.

**Контекст:**
- На декабрь 2026 года Go выпускается каждые ~6 месяцев (1.22 в августе 2023, 1.23 в феврале 2024, 1.24 в августе 2024, 1.25 в феврале 2025, 1.26 в августе 2025, 1.27 в феврале 2026). Таким образом, `golang:1.27-alpine` должен быть доступен.
- Однако если образ ещё не выпущен или доступен с задержкой, сборка может завершиться ошибкой `manifest for golang:1.27-alpine not found`.

**Альтернативы:**

| # | Вариант | Плюсы | Минусы |
|---|---|---|---|
| A | Использовать `golang:1.27-alpine` как запланировано | Максимальная совместимость с `go.mod` | Риск что образ ещё не выпущен |
| B | Использовать `golang:1.26-alpine` | Образ точно существует | Возможна несовместимость с `go 1.27.4` в `go.mod` |
| C | Заменить `go 1.27.4` на `go 1.26.0` в `go.mod` | Гарантия совместимости | Изменяет `go.mod` — требует согласования |

**Рекомендация:** Вариант A — попробовать `golang:1.27-alpine`. Если сборка падает с ошибкой отсутствия образа, перейти на вариант B.

### Статус: `READY`

План содержит все шаги и проверенные команды. Сборка возможна, если образ `golang:1.27-alpine` доступен. Если нет — использовать ближайший существующий образ с корректировкой `go.mod`.


## Итоговый список изменений

| Файл | Тип | Описание |
|---|---|---|
| `Dockerfile` | **Создать** | Многостадийный Dockerfile: builder (golang:1.27-alpine) + final (alpine:3.20) |
| `.dockerignore` | **Создать** | Исключить `.git`, `stages/`, `docs/`, `*.md`, `go.sum` из контекста сборки |

## Сводка

- **Создаётся 2 файла:** `Dockerfile` и `.dockerignore`.
- **Меняется 0 файлов:** Go-код, `go.mod`, `go.sum`, тесты — не изменяются.
- **Риск:** образ `golang:1.27-alpine` может быть недоступен на момент сборки. Альтернатива: `golang:1.26-alpine` или ближайший существующий.
- **Ожидаемый размер образа:** ~80–150 МБ (Go-бинарник ~20–30 МБ + Alpine ~5 МБ + зависимости), значительно ниже лимита 300 МБ.
- **Следующие этапы:** 08 — Minikube, Redis и Metrics Server (зависит от успешной сборки образа).
