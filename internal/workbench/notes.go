package workbench

type Note struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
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
			out = append(out, Note{noteName(*a.MIDINote), a.Time - hop/2, frames[at-1].Time + hop/2, bias, spread, at - i})
		}
	}
	return out
}
