package workbench

type Frame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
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
