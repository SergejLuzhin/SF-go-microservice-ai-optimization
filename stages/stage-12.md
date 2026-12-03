# Этап 12: Подключение Grafana и создание дашбордов

## 1. Цель и границы этапа
Установить Grafana в Kubernetes-кластер (Minikube) в namespace `go-service`, подключить её к Prometheus и развернуть два дашборда для визуализации метрик сервиса:
1. **Requests**: отображение RPS (rate от counter `go_service_metrics_accepted_total`) и задержки p95 (histogram_quantile от гистограммы `go_service_post_duration_seconds`).
2. **Analytics**: отображение числа обнаруженных аномалий в минуту (rate от counter `go_service_anomalies_total`).

**Границы:**
- Только развертывание Grafana и дашбордов.
- Изменение Go-кода сервиса не требуется.
- Масштабирование кластера рассматривается только через стандартные `kubectl` команды, отдельный K8s-дашборд не разворачивается.

## 2. Связанные файлы и зависимости
- **Инфраструктура:** Helm-чарт `prometheus-community/prometheus` (уже установлен), `grafana/grafana` (устанавливается).
- **Метрики Prometheus:**
  - `go_service_metrics_accepted_total` (counter)
  - `go_service_anomalies_total` (counter)
  - `go_service_post_duration_seconds_bucket` (histogram)
- **Создаваемые файлы:**
  - `k8s/grafana-values.yaml` — конфигурация Helm для Grafana (привязка к Prometheus).
  - `k8s/grafana-dashboard-requests.json` — JSON дашборда «Запросы».
  - `k8s/grafana-dashboard-analytics.json` — JSON дашборда «Аналитика».
  - `k8s/grafana-service.yaml` — Service для доступа к Grafana UI.

## 3. Критерии приёмки
- Grafana pod запущен и готов в namespace `go-service`.
- Grafana подключена к Prometheus (datasource доступен).
- Дашборд «Запросы» содержит: RPS (`sum(rate(go_service_metrics_accepted_total[1m]))`) и p95 (`histogram_quantile(0.95, sum(rate(go_service_post_duration_seconds_bucket[5m])) by (le))`).
- Дашборд «Аналитика» содержит: аномалии в минуту (`sum(rate(go_service_anomalies_total[1m]))`).
- Оба JSON-файла импортированы через Grafana REST API `/api/dashboards/db`.
- При тестовом трафике графики отображают данные (не пустые).
- Datasource UID в JSON дашбордов совпадает с provisioned (`PBFA97CFB590B2093`).

**Чего не допустить:**
- Использовать абсолютные значения счётчиков вместо rate.
- Вычислять p95 без агрегации buckets по `le` перед `histogram_quantile`.

## 4. Пошаговый план реализации

### Шаг 1: Создать Helm values для Grafana
Файл: `k8s/grafana-values.yaml`
- Указать datasource для Prometheus: URL `http://prometheus-server.go-service.svc.cluster.local:9090`.
- Установить admin пароль (фиксированный, для локального стенда).
- Отключить persistence (emptyDir для учебного стенда).

### Шаг 2: Установить Grafana через Helm
```bash
helm repo add grafana https://grafana.github.io/helm-charts
helm repo update
helm install grafana grafana/grafana -n go-service -f k8s/grafana-values.yaml
```

### Шаг 3: Импортировать дашборды через Grafana API
Использовать Grafana REST API `/api/dashboards/db` с JSON-файлами из `k8s/`.
Обернуть содержимое JSON в `{"dashboard": <json>, "overwrite": true}`.
Файлы: `k8s/grafana-dashboard-requests.json`, `k8s/grafana-dashboard-analytics.json`.

### Шаг 4: Создать Service для Grafana
Файл: `k8s/grafana-service.yaml`
- NodePort для доступа к UI.

## 5. Команды проверки

1. **Статус подов Grafana:**
   ```bash
   kubectl get pods -n go-service | grep grafana
   ```

2. **Проверка логов Grafana (на случай ошибок импорта):**
   ```bash
   kubectl logs -n go-service $(kubectl get pods -n go-service -l app.kubernetes.io/name=grafana -o name --no-headers | head -1)
   ```

3. **Проверка datasource:**
   ```bash
   kubectl port-forward svc/grafana 3000:80 -n go-service
   ```
   Открыть `http://localhost:3000`, войти, проверить Settings → Data Sources → Prometheus.

4. **Проверка дашбордов:**
   В меню Grafana: Dashboards → найти «Requests» и «Analytics».
   Убедиться, что графики не пустые.

## 6. Риски и ограничения
- **Данные:** Prometheus мог не накопить достаточно данных для гистограмм (нужен интервал минимум 5m). Тестировать на работающем сервисе.
- **Пароли:** Helm-чарт генерирует случайный пароль. Извлечь из Secret или задать фиксированный через values.
- **Сеть:** Prometheus и Grafana в одном namespace, DNS `prometheus-server` должен разрешаться автоматически.

## 7. JSON-структура дашбордов

### Дашборд «Запросы» (Requests)
- **Panel 1 (RPS):** `sum(rate(go_service_metrics_accepted_total[1m]))`
- **Panel 2 (p95 Latency):** `histogram_quantile(0.95, sum(rate(go_service_post_duration_seconds_bucket[5m])) by (le))`

### Дашборд «Аналитика» (Analytics)
- **Panel 1 (Anomalies per minute):** `sum(rate(go_service_anomalies_total[1m])) * 60`
