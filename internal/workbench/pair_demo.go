package workbench

import "math"

// sungNote is one sounding note in a synthetic take.
type sungNote struct {
	start, end, hz float64
}

// performed renders a take without resampling or time-stretching: every note
// keeps its own onset and duration, and the rests are exactly the gaps.
func performed(rate int, seconds float64, notes []sungNote) []byte {
	samples := make([]int16, int(seconds*float64(rate)))
	for _, n := range notes {
		from, to := int(n.start*float64(rate)), int(n.end*float64(rate))
		attack, release := int(.012*float64(rate)), int(.022*float64(rate))
		phase := 0.0
		for i := from; i < to && i < len(samples); i++ {
			envelope := 1.0
			if i-from < attack {
				envelope = float64(i-from) / float64(attack)
			}
			if to-i < release {
				envelope = min(envelope, float64(to-i)/float64(release))
			}
			phase += 2 * math.Pi * n.hz / float64(rate)
			samples[i] += int16(.30 * envelope * (math.Sin(phase) + .16*math.Sin(2*phase)) * 32767)
		}
	}
	return wave(samples, rate)
}

func hzAt(base float64, semitones, cents float64) float64 {
	return base * math.Pow(2, (semitones+cents/100)/12)
}

// phraseDemo is the exercise used for the side-by-side check. The first take
// has a single E5 between its two A4s. The second take drops the earlier A4,
// stretches the later A4, and holds the rest before the cadence longer.
func phraseDemo() pairRequest {
	const rate = 8000
	take1 := performed(rate, 3.2, []sungNote{
		{.20, .72, hzAt(440, 0, 12)},   // first A4, +12 cents
		{.86, 1.38, hzAt(440, 7, 2)},   // the phrase's only E5
		{1.52, 2.06, hzAt(440, 0, 12)}, // later A4, +12 cents
		{2.24, 2.96, hzAt(440, -2, -3)},
	})
	take2 := performed(rate, 3.3, []sungNote{
		{.30, .82, hzAt(442, 7, 16)},  // E5, 14 cents sharper across the pair
		{.96, 1.86, hzAt(442, 0, -8)}, // later A4, stretched, -8 cents
		{2.34, 3.06, hzAt(442, -2, -3)},
	})
	settings := func(w []byte, a4 float64) request {
		return request{w, a4, 80, 900, .74, 20}
	}
	return pairRequest{Takes: []request{settings(take1, 440), settings(take2, 442)}}
}

// controlDemo has no E5. Both A4s of the first take sound alike, and the
// second take sounds a single A4. Nothing in the pitch or timing can say which
// A4 is missing, so the correspondence stays pending for the listener.
func controlDemo() pairRequest {
	const rate = 8000
	// Either A4 could be the one the second take dropped: both are 0.5 s long
	// with a 0.3 s rest before and after, and take 2's single A4 has the same
	// 0.3 s rests around it. Only the playback itself can settle which it is.
	take1 := performed(rate, 2.9, []sungNote{
		{.30, .80, hzAt(440, 0, 12)},
		{1.10, 1.60, hzAt(440, 0, 12)},
		{1.90, 2.60, hzAt(440, -2, -3)},
	})
	take2 := performed(rate, 2.0, []sungNote{
		{.30, .80, hzAt(442, 0, -8)},
		{1.10, 1.80, hzAt(442, -2, -3)},
	})
	settings := func(w []byte, a4 float64) request {
		return request{w, a4, 80, 900, .74, 20}
	}
	return pairRequest{Takes: []request{settings(take1, 440), settings(take2, 442)}}
}
