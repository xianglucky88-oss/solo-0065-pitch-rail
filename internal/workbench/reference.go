package workbench

import "math"

type ReferenceSegment struct {
	Label string  `json:"label"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	MIDI  int     `json:"midi"`
	Hz    float64 `json:"hz"`
}

// targetHz maps a note number to the equal-tempered target under the A4
// reference in use. It deliberately ignores the performance's cent deviation
// so the reference stays on the tuning grid while the recording keeps its
// natural intonation and vibrato.
func targetHz(midi int, a4 float64) float64 {
	return a4 * math.Pow(2, float64(midi-69)/12)
}

const referenceAmp = .24
const referenceFadeSeconds = .008

// referenceSamples renders one mono reference track whose length is exactly
// the original recording's sample count. Each segment is a pure sine at the
// note's target frequency; a short cosine fade opens and closes the segment
// so a note change or a restart never injects an extra click. Silence and
// areas with no trusted pitch evidence remain sample-for-sample silent.
func referenceSamples(frames, rate int, segments []ReferenceSegment) []int16 {
	out := make([]int16, frames)
	if rate <= 0 || frames <= 0 {
		return out
	}
	fade := int(referenceFadeSeconds * float64(rate))
	for _, s := range segments {
		start := int(math.Round(s.Start * float64(rate)))
		end := int(math.Round(s.End * float64(rate)))
		if start < 0 {
			start = 0
		}
		if end > frames {
			end = frames
		}
		length := end - start
		if length <= 0 || s.Hz <= 0 {
			continue
		}
		ramp := fade
		if half := length / 2; ramp > half {
			ramp = half
		}
		step := 2 * math.Pi * s.Hz / float64(rate)
		phase := 0.0
		for i := 0; i < length; i++ {
			envelope := 1.0
			if ramp > 0 {
				switch {
				case i < ramp:
					u := float64(i) / float64(ramp)
					envelope = .5 - .5*math.Cos(math.Pi*u)
				case i >= length-ramp:
					u := float64(length-1-i) / float64(ramp)
					envelope = .5 - .5*math.Cos(math.Pi*u)
				}
			}
			out[start+i] = int16(referenceAmp * envelope * math.Sin(phase) * 32767)
			phase += step
		}
	}
	return out
}

// referenceSegments turns the trusted note intervals into reference windows.
// Each window is trimmed to the actually audible part of the original, so a
// silent gap between two notes stays silent, and each note gets its own
// target under the A4 in use.
func referenceSegments(samples []float64, rate int, notes []Note, a4 float64) []ReferenceSegment {
	out := make([]ReferenceSegment, 0, len(notes))
	for _, n := range notes {
		start, end := audibleBounds(samples, rate, n)
		if end <= start {
			continue
		}
		out = append(out, ReferenceSegment{Label: n.Label, Start: start, End: end, MIDI: n.MIDI, Hz: targetHz(n.MIDI, a4)})
	}
	return out
}
