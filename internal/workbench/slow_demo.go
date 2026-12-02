package workbench

import (
	"math"
	"net/http"
)

// slowDemoRequest builds the acceptance trial from the task brief:
//
//	4.0 s, 44.1 kHz mono PCM16
//	[0.0, 1.2) s  445 Hz constant-amplitude tone (slightly sharp A4)
//	[1.2, 1.5) s  silence
//	[1.5, 2.9) s  392 Hz constant-amplitude tone (G4)
//	[2.9, 3.3) s  silence
//	[3.3, 4.0) s  next phrase enters (523.25 Hz C5 in this fixture)
//
// The suggested selection is source frames [22050, 110250) = [0.5, 2.5) s
// at 1.5x, which must yield 220500 output frames.
func slowDemoRequest() request {
	const rate = 44100
	const total = rate * 4 // 176400 frames
	samples := make([]int16, total)

	// Frame-exact boundaries.
	const (
		t445End = 1200 * rate / 1000 // 52920  (1.20 s)
		silEnd  = 1500 * rate / 1000 // 66150  (1.50 s)
		g392End = 2900 * rate / 1000 // 127890 (2.90 s)
		nextAt  = 3300 * rate / 1000 // 145530 (3.30 s)
	)
	const amplitude = 20000.0

	// Independent phase accumulators per note so each sustained tone is a
	// clean constant-amplitude sinusoid with continuous phase inside it.
	phase445, phase392, phaseNext := 0.0, 0.0, 0.0
	inc445 := 2 * math.Pi * 445.0 / rate
	inc392 := 2 * math.Pi * 392.0 / rate
	incNext := 2 * math.Pi * 523.25 / rate
	for i := 0; i < total; i++ {
		var value float64
		switch {
		case i < t445End:
			phase445 += inc445
			value = amplitude * math.Sin(phase445)
		case i < silEnd:
			// exact silence
		case i < g392End:
			phase392 += inc392
			value = amplitude * math.Sin(phase392)
		case i < nextAt:
			// exact silence between the 392 note and the next phrase
		default:
			phaseNext += incNext
			value = amplitude * math.Sin(phaseNext)
		}
		samples[i] = int16(math.Round(value))
	}

	startFrame := 22050
	endFrame := 110250
	ratio := 1.5
	return request{
		WAV:        wave(samples, rate),
		A4:         440,
		Low:        80,
		High:       900,
		Threshold:  0.74,
		HopMS:      20,
		StartFrame: &startFrame,
		EndFrame:   &endFrame,
		Ratio:      &ratio,
	}
}

func slowDemoHTTP(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, slowDemoRequest())
}
