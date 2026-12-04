package analysis

import (
	"math"
	"math/rand"
)

func GenerateSyntheticSeries(seed int64, length int) ([]float64, []int) {
	rng := rand.New(rand.NewSource(seed))

	values := make([]float64, length)
	var anomalyIndices []int

	baseRPS := 100.0
	anomalyStart := 80
	anomalyInterval := 40

	for i := 0; i < length; i++ {
		isAnomaly := false
		if i >= anomalyStart && (i-anomalyStart)%anomalyInterval == 0 {
			values[i] = baseRPS + 250 + rng.Float64()*200
			isAnomaly = true
		} else {
			values[i] = baseRPS - 2 + rng.Float64()*4
		}
		if isAnomaly {
			anomalyIndices = append(anomalyIndices, i)
		}
	}

	return values, anomalyIndices
}

func Evaluate(values []float64, anomalyIndices []int, warmup int) (accuracy float64, falsePositiveRate float64) {
	anomalySet := make(map[int]struct{}, len(anomalyIndices))
	for _, idx := range anomalyIndices {
		anomalySet[idx] = struct{}{}
	}

	var correct, totalAfterWarmup int
	var falsePositives, normalEventsAfterWarmup int

	for i := warmup; i < len(values); i++ {
		history := values[:i]
		pred, isAnomaly := Analyze(history, values[i])

		_, knownAnomaly := anomalySet[i]
		totalAfterWarmup++

		if knownAnomaly {
			if isAnomaly {
				correct++
			}
		} else {
			normalEventsAfterWarmup++
			if isAnomaly {
				falsePositives++
			} else {
				if values[i] == 0 && pred == 0 {
					correct++
				} else if values[i] > 0 && math.Abs(pred-values[i])/values[i] <= 0.10 {
					correct++
				} else if values[i] == 0 {
					falsePositives++
				}
			}
		}
	}

	if totalAfterWarmup == 0 {
		return 0, 0
	}
	accuracy = float64(correct) / float64(totalAfterWarmup)

	if normalEventsAfterWarmup == 0 {
		return accuracy, 0
	}
	falsePositiveRate = float64(falsePositives) / float64(normalEventsAfterWarmup)

	return accuracy, falsePositiveRate
}
