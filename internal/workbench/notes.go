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
	return intervalsGapped(frames, hop, nil)
}

// intervalsGapped 与 intervals 同规则，但 gapIndex 中的帧会强制断开音符，
// 使缺口两侧的同名音分成两个区间；gapIndex 为空时与离线分段逐字相同。
func intervalsGapped(frames []Frame, hop float64, gapIndex map[int]bool) []Note {
	out := []Note{}
	for at := 0; at < len(frames); {
		a := frames[at]
		if a.MIDINote == nil || gapIndex[at] {
			at++
			continue
		}
		i := at
		at++
		for at < len(frames) && frames[at].MIDINote != nil && !gapIndex[at] && *frames[at].MIDINote == *a.MIDINote {
			at++
		}
		if at-i >= 3 {
			bias, spread := dispersion(frames[i:at])
			out = append(out, Note{noteName(*a.MIDINote), a.Time - hop/2, frames[at-1].Time + hop/2, bias, spread, at - i})
		}
	}
	return out
}
