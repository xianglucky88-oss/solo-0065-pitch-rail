package workbench

type Note struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
	// Hz 是该音符来自干净证据的实测频率。
	Hz *float64 `json:"hz,omitempty"`
	// Confidence 是音符级可信度。
	Confidence float64 `json:"confidence,omitempty"`
	// Status 固定为 confirmed；证据不足的候选段进入 Regions 而不是 Notes。
	Status string `json:"status,omitempty"`
}

func intervals(frames []Frame, hop float64) []Note {
	out := []Note{}
	for at := 0; at < len(frames); {
		a := frames[at]
		i := at
		at++
		if a.MIDINote == nil {
			continue
		}
		for at < len(frames) && frames[at].MIDINote != nil && *frames[at].MIDINote == *a.MIDINote {
			at++
		}
		if at-i >= 3 {
			bias, spread := dispersion(frames[i:at])
			midi := *a.MIDINote
			out = append(out, Note{
				Label:  noteName(midi),
				Start:  a.Time - hop/2,
				End:    frames[at-1].Time + hop/2,
				Bias:   bias,
				Spread: spread,
				Frames: at - i,
				Status: "confirmed",
			})
		}
	}
	return out
}
