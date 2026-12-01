package workbench

type Frame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	// Channel is the microphone attributed to the pitch evidence of the
	// note this frame belongs to ("left" / "right" / "mono"). It is assigned
	// at note level so a short defect can never make the choice oscillate.
	Channel string `json:"channel,omitempty"`
	// Mic is an alias of Channel for callers that prefer the microphone name.
	Mic string `json:"mic,omitempty"`
	// Source is the zero-based channel index (0 = left / mono, 1 = right).
	Source int `json:"source"`
	// Review marks frames that overlap a flagged defect (e.g. a short pop).
	Review bool   `json:"review,omitempty"`
	Flag   string `json:"flag,omitempty"`
}

func analyze(samples []float64, r request) []Frame {
	starts := windowStarts(len(samples), r.HopMS*analysisRate/1000)
	out := make([]Frame, 0, len(starts))
	for _, at := range starts {
		hz, confidence := estimate(samples[at:at+frameSize], r)
		f := Frame{Time: float64(at+frameSize/2) / analysisRate, Confidence: confidence}
		if hz > 0 {
			m, c := tuning(hz, r.A4)
			f.Hz = &hz
			f.MIDINote = &m
			f.Cents = &c
		}
		out = append(out, f)
	}
	return out
}

// analyzeTracks runs the same frame grid over every microphone channel and
// merges their evidence into one pitch track. Each channel is analyzed on its
// own: opposite-phase copies of the same note still correlate strongly within
// each channel, while averaging the channels would cancel the note.
//
// The returned traces hold the per-channel evidence used later for stable
// per-note microphone attribution and defect detection.
func analyzeTracks(channels [][]float64, r request) ([]Frame, [][]channelEstimate) {
	hop := r.HopMS * analysisRate / 1000
	starts := windowStarts(len(channels[0]), hop)
	traces := make([][]channelEstimate, len(channels))
	for c := range channels {
		traces[c] = make([]channelEstimate, len(starts))
	}
	frames := make([]Frame, 0, len(starts))
	for fi, at := range starts {
		best := -1
		for c, samples := range channels {
			e := estimateChannel(samples[at:at+frameSize], r)
			traces[c][fi] = e
			if e.Voiced && (best == -1 || e.Confidence > traces[best][fi].Confidence) {
				best = c
			}
		}
		f := Frame{Time: float64(at+frameSize/2) / analysisRate}
		if best >= 0 {
			e := traces[best][fi]
			hz := e.Hz
			m, c := tuning(hz, r.A4)
			f.Hz = &hz
			f.MIDINote = &m
			f.Cents = &c
			f.Confidence = e.Confidence
			f.Source = best
			f.Channel = channelName(best, len(channels))
			f.Mic = f.Channel
		}
		frames = append(frames, f)
	}
	return frames, traces
}
