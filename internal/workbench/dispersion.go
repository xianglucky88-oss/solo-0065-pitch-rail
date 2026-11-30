package workbench

import "math"

func dispersion(frames []Frame) (float64, float64) {
	n := float64(len(frames))
	mean := 0.0
	for _, f := range frames {
		mean += *f.Cents / n
	}
	variance := 0.0
	for _, f := range frames {
		d := *f.Cents - mean
		variance += d * d / n
	}
	return mean, math.Sqrt(variance)
}
