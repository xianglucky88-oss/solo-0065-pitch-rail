package workbench

import "math"

const (
	audibleMinWindow = .003
	audibleMaxWindow = .020
)

// audibleWin sizes the level window to at least one cycle of the note's
// nominal pitch, so a low note does not read as "silent" between its own
// peaks. It uses the fixed equal-tempered nominal, never the A4 reference in
// use, so changing A4 cannot move an audible boundary. The window is clamped
// so very high notes keep a tight boundary and very low notes stay stable.
func audibleWin(rate int, note Note) int {
	seconds := audibleMinWindow
	if nominal := targetHz(note.MIDI, 440); nominal > 0 {
		if period := 1 / nominal; period*1.5 > seconds {
			seconds = period * 1.5
		}
	}
	if seconds > audibleMaxWindow {
		seconds = audibleMaxWindow
	}
	win := int(math.Round(seconds * float64(rate)))
	if win < 1 {
		win = 1
	}
	return win
}

// audibleBounds trims a note's reported interval inward to where the original
// recording actually carries signal. Analysis frames straddle an onset or
// offset, so the raw frame interval can overshoot into silence by up to a whole
// window. The tuning reference follows the heard sound, so silence and rests
// stay silent. Bounds only ever move inward; no evidence-free region is filled
// with a tone.
func audibleBounds(samples []float64, rate int, note Note) (float64, float64) {
	length := float64(len(samples)) / float64(rate)
	start := clampFloat(note.Start, 0, length)
	end := clampFloat(note.End, 0, length)
	if rate <= 0 || end <= start || len(samples) == 0 {
		return start, end
	}
	win := audibleWin(rate, note)
	hop := win
	from := clampInt(int(math.Floor(start*float64(rate))), 0, len(samples))
	to := clampInt(int(math.Ceil(end*float64(rate))), 0, len(samples))
	if to-from < win {
		return start, end
	}

	// A sustained level that is clearly above the noise floor: the loudest
	// short window inside the note. Notes whose interval is entirely below the
	// audible floor keep their frame bounds (nothing to trim).
	level := 0.0
	for at := from; at+win <= to; at += hop {
		if rms := windowRMS(samples, at, win); rms > level {
			level = rms
		}
	}
	if level <= 0 {
		return start, end
	}
	threshold := .1 * level

	// If the note's edge already sits in audible signal (two adjacent trusted
	// notes with no rest between them), keep the frame bound: trimming would
	// punch a hole into sound that is actually there. Only an edge that lands
	// in silence is moved inward to the first/last audible window pair.
	first := -1
	for at := from; at+hop+win <= to; at += hop {
		if windowRMS(samples, at, win) >= threshold && windowRMS(samples, at+hop, win) >= threshold {
			first = at
			break
		}
	}
	if first > from {
		if onset := float64(first+win/2) / float64(rate); onset > start {
			start = math.Min(onset, end)
		}
	}

	last := -1
	for at := to - hop - win; at >= from; at -= hop {
		if windowRMS(samples, at, win) >= threshold && windowRMS(samples, at+hop, win) >= threshold {
			last = at
			break
		}
	}
	if last >= 0 && last+hop+win < to {
		if offset := float64(last+hop+win/2) / float64(rate); offset < end {
			end = math.Max(offset, start)
		}
	}
	return start, end
}

func windowRMS(samples []float64, at, win int) float64 {
	if at < 0 || win <= 0 || at+win > len(samples) {
		return 0
	}
	sum := 0.0
	for _, s := range samples[at : at+win] {
		sum += s * s
	}
	return math.Sqrt(sum / float64(win))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 { return math.Min(math.Max(v, lo), hi) }
