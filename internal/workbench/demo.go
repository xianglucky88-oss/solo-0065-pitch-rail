package workbench

import "math"

// demo builds the reference verification recording described for the
// dual-microphone scenario: a sustained A4 followed by a sustained G4.
//
//   - Both segments are recorded by two microphones with approximately equal
//     amplitude and opposite phase (L ≈ -R), so a plain mono sum cancels the
//     sustained tone.
//   - The A4 segment has a short loud pop embedded in the middle of the left
//     channel. It should produce a review marker but must not make the chosen
//     microphone oscillate.
//   - The right channel loses its normal signal just before the G4 segment
//     starts and stays dead (faint noise only) until the end of the file, so
//     G4 must be carried by the still-valid left channel.
func demo() request {
	const rate = 8000
	const duration = 3.2
	n := int(duration * rate)
	left := make([]int16, n)
	right := make([]int16, n)

	// Deterministic tiny PRNG for dither / defect noise, returning [0,1).
	seed := uint32(20261201)
	rand01 := func() float64 {
		seed = seed*1103515245 + 12345
		return float64(seed>>16) / 65536.0
	}
	signed := func(scale float64) float64 { return (rand01()*2 - 1) * scale }

	// toneAt renders the shared pitched signal for a segment. Separate phase
	// accumulators keep the two notes independent across the silent gap.
	renderSegment := func(buf []float64, t0, t1, freq float64) {
		fade := 0.05
		phase := 0.0
		start := int(t0 * rate)
		end := int(t1 * rate)
		for i := start; i < end && i < n; i++ {
			t := float64(i) / rate
			f := freq * (1 + .004*math.Sin(2*math.Pi*5*t))
			phase += 2 * math.Pi * f / rate
			env := 1.0
			if t < t0+fade {
				u := (t - t0) / fade
				env = 0.5 - 0.5*math.Cos(math.Pi*u)
			} else if t > t1-fade {
				u := (t1 - t) / fade
				env = 0.5 - 0.5*math.Cos(math.Pi*u)
			}
			buf[i] = env * 11000 * (math.Sin(phase) + .26*math.Sin(2*phase))
		}
	}

	lTone := make([]float64, n)
	rTone := make([]float64, n)
	renderSegment(lTone, .10, 1.50, 440) // A4
	renderSegment(rTone, .10, 1.50, 440)
	renderSegment(lTone, 1.70, 3.10, 392) // G4
	renderSegment(rTone, 1.70, 3.10, 392) // same anti-phase source, but R dies below

	for i := 0; i < n; i++ {
		// Live channels: equal-amplitude opposite phase, plus faint dither.
		l := lTone[i] + signed(26)
		rightSample := -0.98*rTone[i] + signed(26)
		if float64(i)/rate >= 1.50 {
			// Right microphone lost its normal signal before the G4 segment
			// and never recovers: only low-level noise until the end.
			rightSample = signed(600)
		}
		left[i] = int16(clampInt(l, -32768, 32767))
		right[i] = int16(clampInt(rightSample, -32768, 32767))
	}

	// Short pop embedded in the middle of the A4 segment on the left mic.
	clickAt := int(0.80 * rate)
	clickLen := int(0.012 * rate)
	for k := 0; k < clickLen; k++ {
		decay := 1 - 0.8*float64(k)/float64(clickLen)
		v := 28000 * decay * (rand01()*2 - 1)
		idx := clickAt + k
		if idx < n {
			left[idx] = int16(clampInt(float64(left[idx])+v, -32768, 32767))
		}
	}

	return request{
		WAV:       waveChannels([][]int16{left, right}, rate),
		A4:        440,
		Low:       80,
		High:      900,
		Threshold: .74,
		HopMS:     20,
	}
}

func clampInt(v, lo, hi float64) int {
	if v < lo {
		return int(lo)
	}
	if v > hi {
		return int(hi)
	}
	return int(v)
}
