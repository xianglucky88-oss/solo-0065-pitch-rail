package workbench

type Frame struct {
	Time        float64  `json:"time"`
	Hz          *float64 `json:"hz"`
	MIDINote    *int     `json:"midi"`
	Cents       *float64 `json:"cents"`
	Confidence  float64  `json:"confidence"`
	SourceStart int64    `json:"sourceStart"`
}

// analyze 在 8 kHz 分析网格上分帧估频。sourceOf 把分析缓冲下标映射回
// 原 WAV 的零基源样点，保证试听始终从该帧对应的原始样点开始。
func analyze(samples []float64, r request, sourceOf func(int) int64) []Frame {
	starts := windowStarts(len(samples), r.HopMS*analysisRate/1000)
	out := make([]Frame, 0, len(starts))
	for _, at := range starts {
		hz, confidence := estimate(samples[at:at+frameSize], r)
		f := Frame{
			Time:        float64(at+frameSize/2) / analysisRate,
			Confidence:  confidence,
			SourceStart: sourceOf(at),
		}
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
