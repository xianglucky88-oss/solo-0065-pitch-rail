package workbench

import "math"

func estimate(samples []float64, r request) (float64, float64) {
	x, rms := centered(samples)
	if rms < .008 {
		return 0, 0
	}
	low := int(math.Floor(analysisRate / r.High))
	high := int(math.Ceil(analysisRate / r.Low))
	scores := correlations(x, low, high)
	k := pickPeak(scores, low, high)
	if k == 0 {
		return 0, 0
	}
	confidence := max(0, min(1, scores[k]))
	hz := analysisRate / refine(scores, k)
	if confidence < r.Threshold || hz < r.Low || hz > r.High {
		return 0, confidence
	}
	return hz, confidence
}
