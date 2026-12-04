# Этап 10: CPU HPA

**Статус:** pending  
**Зависимости:** Этапы 01–09 (Deployment, Service, ConfigMap, Ingress запущены в Minikube, metrics-server активен).

## Цель

Создать манифест `HorizontalPodAutoscaler` (`k8s/hpa.yaml`) для автоматического масштабирования Deployment `go-service` по загрузке CPU.

## Границы этапа

- Создание файла `k8s/hpa.yaml`.
- Применение манифеста в namespace `go-service`.
- Проверка статуса HPA в кластере (метрики доступны, цель задана корректно).

**Чего НЕ делать:**
- Не изменять `k8s/deployment.yaml`, `k8s/service.yaml`, `k8s/configmap.yaml` и Go-код.
- Не запускать генераторы нагрузки (Locust) — это запланировано на этап 14.
- Не делать Git-коммитов.

## Связанные файлы и зависимости

- **Создаётся:** `k8s/hpa.yaml`.
- **Существующие ресурсы:**
  - Deployment `go-service` (namespace `go-service`, 2 реплики, контейнер `go-service`).
  - Resource request: `cpu: 50m` (уже установлен в `k8s/deployment.yaml`).
- **Кластерные зависимости:**
  - Namespace `go-service`.
  - Включённый аддон `metrics-server` в Minikube (обеспечивает сбор метрик CPU).
  - API `autoscaling/v2` (стандартный для современных Kubernetes).

## Детальный план действий

1.  **Проверка готовности metrics-server.**
    Убедиться, что `metrics-server` собирает метрики CPU. Если метрики недоступны, HPA не сможет работать.
    - Выполнить: `kubectl top nodes`.
    - Выполнить: `kubectl top pods -n go-service`.
    - Если метрики недоступны, подождать несколько минут или проверить статус подов metrics-server.

2.  **Создание файла `k8s/hpa.yaml`.**
    Написать манифест с параметрами:
    - `apiVersion: autoscaling/v2`.
    - `kind: HorizontalPodAutoscaler`.
    - `metadata.name: go-service-hpa`.
    - `metadata.namespace: go-service`.
    - `spec.scaleTargetRef`: `apiVersion: apps/v1`, `kind: Deployment`, `name: go-service`.
    - `spec.minReplicas: 2`.
    - `spec.maxReplicas: 5`.
    - `spec.metrics` (type: Resource, name: cpu, target: Utilization, averageUtilization: 70).

3.  **Проверка манифеста (Dry Run).**
    Выполнить серверную проверку валидности манифеста без применения.
    - Команда: `kubectl apply --dry-run=server -f k8s/hpa.yaml`.
    - Ожидаемый результат: `no error`.

4.  **Применение манифеста.**
    - Команда: `kubectl apply -f k8s/hpa.yaml -n go-service`.
    - Ожидаемый результат: `horizontalpodautoscaler.autoscaling/go-service-hpa configured`.

5.  **Верификация статуса HPA.**
    Проверить, что HPA перешёл в состояние Ready и получает данные от metrics-server.
    - Команда: `kubectl get hpa go-service-hpa -n go-service`.
    - Критерий: в колонке `TargetCPU` видно значение `70%`, в `CurrentCPU` — реальное значение (не `<unknown>`).
    - Команда: `kubectl describe hpa go-service-hpa -n go-service`.
    - Критерий: отсутствие ошибок в секции `Events`, статус `ScalingLimit` не достигнут.

## Критерии приёмки

1.  Файл `k8s/hpa.yaml` создан с валидным YAML и корректными полями `autoscaling/v2`.
2.  `kubectl apply --dry-run=server -f k8s/hpa.yaml` проходит без ошибок.
3.  `kubectl apply -f k8s/hpa.yaml -n go-service` успешно применяет ресурс.
4.  `kubectl get hpa go-service-hpa -n go-service` показывает `Target CPU: 70%` и отсутствие `<unknown>` в `Current/Mean CPU`.
5.  Минимальное и максимальное число реплик соответствуют `2` и `5`.
6.  Существующие манифесты (`deployment.yaml`, `service.yaml` и др.) не изменены.

## Команды проверки

```bash
# Проверка доступности метрик CPU в кластере
kubectl top nodes
kubectl top pods -n go-service

# Dry-run валидация
kubectl apply --dry-run=server -f k8s/hpa.yaml

# Применение
kubectl apply -f k8s/hpa.yaml -n go-service

# Проверка статуса
kubectl get hpa go-service-hpa -n go-service
kubectl describe hpa go-service-hpa -n go-service
```

## Риски и ограничения

- **Metrics-server недоступен:** Если метрики CPU возвращают `<unknown>`, HPA не будет масштабировать поды. Это требует перезапуска или настройки metrics-server, но не требует изменения Go-кода.
- **Низкая нагрузка:** HPA не будет увеличивать реплики, если CPU ниже 70%. Это ожидаемое поведение; полноценная проверка масштабирования запланирована на этап 14.
- **Ограничения ресурсов Minikube:** Хост-машина имеет 2 vCPU. При максимальном уровне 5 реплик * 50m (request) = 250m это допустимо, но если поды будут потреблять больше, возможны проблемы с OOMKilled (но это уже лимиты, а не requests).

## Результат этапа

- Новый файл `k8s/hpa.yaml`.
- Ресурс `HorizontalPodAutoscaler` в кластере, готовый к реакции на нагрузку.
