package workbench

import "math"

// channelEstimate is the pitch evidence for one microphone in one frame.
// Voiced is true only when the periodicity peak passes the requested
// confidence and frequency-range gates.
type channelEstimate struct {
	Hz         float64
	Confidence float64
	Score      float64
	RMS        float64
	Lag        int
	Voiced     bool
}

func estimateChannel(samples []float64, r request) channelEstimate {
	x, rms := centered(samples)
	e := channelEstimate{RMS: rms}
	if rms < .008 {
		return e
	}
	low := int(math.Floor(analysisRate / r.High))
	high := int(math.Ceil(analysisRate / r.Low))
	scores := correlations(x, low, high)
	k := pickPeak(scores, low, high)
	if k == 0 {
		return e
	}
	e.Lag = k
	e.Score = max(0, min(1, scores[k]))
	hz := analysisRate / refine(scores, k)
	if e.Score < r.Threshold || hz < r.Low || hz > r.High {
		// Keep the raw score available for channel-quality diagnostics.
		e.Confidence = e.Score
		return e
	}
	e.Hz = hz
	e.Confidence = e.Score
	e.Voiced = true
	return e
}

func estimate(samples []float64, r request) (float64, float64) {
	e := estimateChannel(samples, r)
	if !e.Voiced {
		return 0, e.Score
	}
	return e.Hz, e.Confidence
}
