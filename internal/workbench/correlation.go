package workbench

import "math"

func correlations(samples []float64, lo, hi int) []float64 {
	out := make([]float64, hi+2)
	for lag := lo - 1; lag <= hi+1; lag++ {
		x2, y2, xy := 0.0, 0.0, 0.0
		for i := 0; i+lag < len(samples); i++ {
			x, y := samples[i], samples[i+lag]
			x2 += x * x
			y2 += y * y
			xy += x * y
		}
		if x2*y2 > 0 {
			out[lag] = xy / math.Sqrt(x2*y2)
		}
	}
	return out
}
