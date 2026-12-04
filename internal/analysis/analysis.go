package analysis

import (
	"math"
)

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func stddev(values []float64, avg float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		diff := v - avg
		sum += diff * diff
	}
	return math.Sqrt(sum / float64(len(values)))
}

func Analyze(history []float64, current float64) (prediction float64, isAnomaly bool) {
	if len(history) == 0 {
		return 0, false
	}

	h := history
	if len(h) > 50 {
		h = h[len(h)-50:]
	}

	avg := mean(h)
	sd := stddev(h, avg)

	prediction = avg

	if sd == 0 {
		return prediction, current != avg
	}

	return prediction, math.Abs(current-avg) > 2*sd
}
