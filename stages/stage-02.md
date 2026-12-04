# Этап 02: Rolling average, z-score и синтетический набор

**Статус:** pending
**Предыдущий этап:** 01 — `completed`

---

## 1. Цель и границы этапа

Реализовать чистую функцию анализа RPS на Go без внешних зависимостей:

- Вычисление среднего и стандартного отклонения по окну до 50 предыдущих значений RPS.
- Прогноз = rolling average (среднее окна).
- Детекция аномалии через z-score: если |текущий − среднее| > 2σ, пометить как аномалию.
- Обработка граничного случая σ = 0: равенство среднему — не аномалия, любое отклонение — аномалия.
- Текущее событие **не** включается в базовую линию.
- Создание одного воспроизводимого синтетического ряда с обычными колебаниями и заранее размеченными выбросами для валидации точности прогноза (>70%) и доли ложных срабатываний (<10%).
- Прогрев (первые < 50 событий) исключается из расчёта качества.

**Границы:** Только пакет `internal/analysis`. Никаких HTTP-маршрутов, каналов или Redis.

---

## 2. Связанные исходные файлы и пакеты

| Путь | Роль |
|---|---|
| `internal/analysis/analysis.go` | Основной пакет — функция `Analyze` и вспомогательные вычисления |
| `internal/analysis/analysis_test.go` | Табличные тесты для `Analyze` |
| `internal/analysis/synthetic.go` | Генератор синтетического ряда и размеченные ground truth |
| `internal/analysis/synthetic_test.go` | Тесты качества на синтетических данных |
| `go.mod` | Чтение версии модуля (не менять) |

Пакет `internal/http` не затрагивается.

---

## 3. Публичные сигнатуры и контракты

### 3.1 `Analyze`

```go
func Analyze(history []float64, current float64) (prediction float64, isAnomaly bool)
```

**Параметры:**
- `history` — срез значений RPS за предыдущие события (длина 0..50). Текущее значение сюда **не** входит.
- `current` — значение RPS текущего события.

**Возврат:**
- `prediction` — среднее арифметическое `history`. Если `history` пуст, возвращает `0`.
- `isAnomaly` — `true`, если текущее событие аномальное по критерию z-score.

**Контракт:**
1. Если `len(history) == 0`: `prediction = 0`, `isAnomaly = false`.
2. Если `len(history) > 50`: обрезается до последних 50 элементов.
3. Среднее `μ = sum(history) / len(history)`.
4. Стандартное отклонение `σ = sqrt(mean((h - μ)² for h in history))`.
5. Если `σ == 0`: `isAnomaly = (current != μ)`.
6. Если `σ > 0`: `isAnomaly = |current - μ| > 2 * σ`.

**Никаких паник** при пустом или полном окне; ноль делится только когда σ=0 и текущее == μ (не деление, а сравнение).

### 3.2 `GenerateSyntheticSeries`

```go
func GenerateSyntheticSeries(seed int64, length int) (values []float64, anomalies []int)
```

**Параметры:**
- `seed` — число для `math/rand.New(rand.NewSource(seed))`.
- `length` — общее количество событий в ряду (не менее 100, рекомендуется 200).

**Возврат:**
- `values` — срез RPS-значений, где большинство — обычные колебания вокруг базового уровня, а некоторые — явные выбросы.
- `anomalies` — индексы (0-based) элементов, являющихся выбросами.

**Требования к генерации:**
- Базовый уровень RPS = 100, обычный разброс ±10 (равномерный).
- Выбросы — значения, превышающие `μ + 2σ` или ниже `μ − 2σ` (например, 200–350 или −10..−50, но RPS неотрицательный, поэтому только верхние выбросы 200–350).
- Доля выбросов ~ 5–10% от общего ряда.
- Выбор позиций выбросов детерминирован через `seed`.

### 3.3 `Evaluate`

```go
func Evaluate(values []float64, anomalyIndices []int, warmup int) (accuracy float64, falsePositiveRate float64)
```

**Параметры:**
- `values` — тот же ряд, что из `GenerateSyntheticSeries`.
- `anomalyIndices` — индексы размеченных выбросов.
- `warmup` — число первых событий, исключаемых из расчёта (равно 50).

**Возврат:**
- `accuracy` — доля правильных прогнозов среди событий после прогрева:
  - Обычное событие (индекс не в `anomalyIndices`): прогноз верен, если `isAnomaly == false` **и** `|prediction - value| / value ≤ 0.10` (или value == 0 и prediction == 0).
  - Аномальное событие: прогноз верен, если `isAnomaly == true`.
  - `accuracy = correct / totalAfterWarmup`.
- `falsePositiveRate` — доля ложных срабатываний среди обычных событий после прогрева:
  - `falsePositiveRate = falsePositives / normalEventsAfterWarmup`.

---

## 4. Пошаговые действия

### Шаг 1: Создать пакет `internal/analysis`

1. Создать каталог `internal/analysis/`.
2. Создать `analysis.go` с импортами `math` и пустым пакетом `analysis`.
3. Реализовать функцию `Analyze` согласно сигнатуре из §3.1.
4. Форматирование: `gofmt -w internal/analysis/analysis.go`.

### Шаг 2: Написать unit-тесты для `Analyze`

1. Создать `analysis_test.go` в пакете `analysis`.
2. Реализовать табличные тесты:

| № | Имя теста | Входные данные | Ожидаемый результат |
|---|---|---|---|
| 1 | `EmptyHistory` | `history = nil`, `current = 50` | `prediction = 0`, `isAnomaly = false` |
| 2 | `SingleValue` | `history = [50]`, `current = 50` | `prediction = 50`, `isAnomaly = false` (σ=0, текущее==среднее) |
| 3 | `SingleValueDeviation` | `history = [50]`, `current = 60` | `prediction = 50`, `isAnomaly = true` (σ=0, текущее!=среднее) |
| 4 | `Window50Values` | `history` длины 50, все одинаковые, `current = μ` | `prediction = μ`, `isAnomaly = false` |
| 5 | `Window50ValuesExceed` | `history` длины 50, все одинаковые, `current = μ + 200` | `prediction = μ`, `isAnomaly = true` (σ=0, текущее!=среднее) |
| 6 | `WindowExceeds50` | `history` длины 51 → обрезается до последних 50 | Предикт рассчитан только по последним 50 |
| 7 | `NormalVariationBelowThreshold` | `history` длины 50, σ=10, `current = μ + 15` | `isAnomaly = false` (15 ≤ 2*10) |
| 8 | `AnomalyAboveThreshold` | `history` длины 50, σ=10, `current = μ + 25` | `isAnomaly = true` (25 > 2*10) |
| 9 | `AnomalyBelowThreshold` | `history` длины 50, σ=10, `current = μ − 25` | `isAnomaly = true` (25 > 2*10) |
| 10 | `ZeroRPSHistory` | `history = [0,0,...,0]`, `current = 0` | `prediction = 0`, `isAnomaly = false` |
| 11 | `ZeroRPSDeviation` | `history = [0,0,...,0]`, `current = 1` | `prediction = 0`, `isAnomaly = true` |

### Шаг 3: Создать генератор синтетических данных

1. Создать `synthetic.go` в пакете `analysis`.
2. Реализовать `GenerateSyntheticSeries`:
   - Использовать `math/rand` с seed.
   - Базовый RPS = 100, обычный разброс `rand.Float64()*20 - 10` (от −10 до +10).
   - ~8% позиций — выбросы: `100 + rand.Float64()*250` (от 100 до 350).
   - Позиции выбросов фиксированы: например, каждый 12-й элемент начиная с индекса 60.
   - Все значения неотрицательные (RPS ≥ 0).
3. Реализовать `Evaluate` согласно контракту из §3.3.
   - Прогрессия: для каждого события i > warmup вызвать `Analyze(values[:i], values[i])`.
   - Обычное событие: проверка точности прогноза через ±10%.
   - Аномальное событие: проверка флага `isAnomaly`.

### Шаг 4: Написать тесты на синтетическую оценку

1. Создать `synthetic_test.go` в пакете `analysis`.
2. Один тест с seed=42, length=200, warmup=50:

| № | Имя теста | Проверка | Порог |
|---|---|---|---|
| 1 | `SyntheticAccuracy` | `Evaluate` возвращает `accuracy > 0.70` | >70% |
| 2 | `SyntheticFalsePositiveRate` | `Evaluate` возвращает `falsePositiveRate < 0.10` | <10% |
| 3 | `SyntheticAnomalyDetection` | Все индексы из `anomalyIndices` помечены как аномалии после прогрева | 100% обнаружение |
| 4 | `SyntheticDeterministic` | Двойной вызов с тем же seed даёт одинаковые `values` и `anomalies` | Равенство срезов |

---

## 5. Команды проверки

Выполнять последовательно из корня репозитория:

```bash
# 1. Форматирование
gofmt -l internal/analysis/

# 2. Сборка всех пакетов
go build ./...

# 3. Unit-тесты пакета analysis
go test -v ./internal/analysis/

# 4. Тесты с race detector (на всякий случай, пакет однопоточный)
go test -race -v ./internal/analysis/
```

---

## 6. Критерии приёмки

| # | Критерий | Способ проверки |
|---|---|---|
| 1 | `go build ./...` проходит без ошибок | Команда из §5 |
| 2 | Все табличные тесты `Analyze` (11 штук) проходят | `go test -v ./internal/analysis/` |
| 3 | Тесты синтетической оценки (4 теста) проходят | `go test -v ./internal/analysis/` |
| 4 | На синтетическом ряду `accuracy > 0.70` | Тест `SyntheticAccuracy` |
| 5 | На синтетическом ряду `falsePositiveRate < 0.10` | Тест `SyntheticFalsePositiveRate` |
| 6 | Все размеченные выбросы обнаружены после прогрева | Тест `SyntheticAnomalyDetection` |
| 7 | Детерминированность синтетического ряда | Тест `SyntheticDeterministic` |
| 8 | Нет комментариев в Go-файлах | Ручная проверка / `grep` |
| 9 | Идентификаторы только на английском | Ручная проверка |
| 10 | `go fmt` не показывает diff | `gofmt -l` возвращает пустой результат |

---

## 7. Ограничения, риски и блокеры

### Ограничения
- Только стандартная библиотека Go (`math`, `math/rand`). Никаких внешних модулей.
- Пакет `internal/analysis` не должен зависеть от `internal/http`.
- Код без комментариев (согласно AGENTS.md).

### Риски
- **Синтетический ряд не проходит по точности.** Если разброс слишком велик или выбросы недостаточно выражены, `accuracy` может упасть ниже 70%. Решение: увеличить разброс обычных колебаний или сместить выбросы дальше от среднего.
- **Деление на ноль в σ.** При всех одинаковых значениях в окне σ = 0. Контракт обрабатывает это через сравнение `current != μ`, но нужно убедиться, что `math.Sqrt(0)` не вызывает проблем (не вызывает — возвращает 0).
- **Прогрев и оценка качества.** Нужно строго отделить события ≤ warmup от расчёта точности. Прогрессия `Analyze(values[:i], values[i])` естественным образом даёт меньшее окно для ранних событий — это корректно, так как прогресс не включается в метрики.

### Блокеры
- Нет блокеров. Этап опирается только на `go.mod` и существующую структуру.

---

## 8. Итоговый список файлов

| Файл | Действие |
|---|---|
| `internal/analysis/analysis.go` | Создать — функция `Analyze`, вспомогательные `mean`, `stdDev` |
| `internal/analysis/analysis_test.go` | Создать — 11 табличных тестов |
| `internal/analysis/synthetic.go` | Создать — `GenerateSyntheticSeries`, `Evaluate` |
| `internal/analysis/synthetic_test.go` | Создать — 4 теста на качество синтетики |
