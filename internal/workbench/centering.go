package workbench

import "math"

func centered(samples []float64) ([]float64, float64) {
	mean := 0.0
	for _, s := range samples {
		mean += s
	}
	mean /= float64(len(samples))
	out := make([]float64, len(samples))
	energy := 0.0
	for i, s := range samples {
		out[i] = s - mean
		energy += out[i] * out[i]
	}
	return out, math.Sqrt(energy / float64(len(samples)))
}
