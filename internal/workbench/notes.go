package workbench

type Note struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
	MIDI   int     `json:"midi"`
	RefHz  float64 `json:"refHz"`
}

func intervals(frames []Frame, hop, a4 float64) []Note {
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
			out = append(out, Note{
				Label:  noteName(*a.MIDINote),
				Start:  a.Time - hop/2,
				End:    frames[at-1].Time + hop/2,
				Bias:   bias,
				Spread: spread,
				Frames: at - i,
				MIDI:   *a.MIDINote,
				RefHz:  targetHz(*a.MIDINote, a4),
			})
		}
	}
	return out
}
