package workbench

import "math"

func demo() request {
	const rate = 8000
	samples := make([]int16, rate*2)
	phase := 0.0
	for i := range samples {
		t := float64(i) / rate
		f := 440.0
		if t > 1 {
			f = 392
		}
		phase += 2 * math.Pi * f * (1 + .004*math.Sin(2*math.Pi*5*t)) / rate
		envelope := 1.0
		if t < .05 || (t > .90 && t < 1.06) || t > 1.92 {
			envelope = 0
		}
		samples[i] = int16(envelope * 11000 * (math.Sin(phase) + .26*math.Sin(2*phase)))
	}
	return request{WAV: wave(samples, rate), A4: 440, Low: 80, High: 900, Threshold: .74, HopMS: 20}
}
