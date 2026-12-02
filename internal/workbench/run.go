package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	c, err := chunks(r.WAV)
	if err != nil {
		return result{}, err
	}
	f, err := format(c)
	if err != nil {
		return result{}, err
	}
	samples := resample(mono(c.data, f), f.rate)
	frames := analyze(samples, r)
	pitches := []float64{}
	for _, frame := range frames {
		if frame.Hz != nil {
			pitches = append(pitches, *frame.Hz)
		}
	}
	cuts := sameNoteCuts(frames, detectCuts(samples, analysisRate, pitches))
	notes, cuts := intervals(frames, float64(r.HopMS)/1000, cuts)
	return result{frames, notes, cuts, export(frames)}, nil
}

// sameNoteCuts 只保留落在同一个音名连续有声段内部的候选。
// 静音起音和换到别的音名的边界已经由音符区间表达，不再重复报告。
func sameNoteCuts(frames []Frame, cuts []Cut) []Cut {
	out := []Cut{}
	for _, cut := range cuts {
		before, after := -1, -1
		for i, f := range frames {
			if f.Time < cut.Time {
				before = i
			} else if f.Time > cut.Time && after < 0 {
				after = i
			}
		}
		if before < 0 || after < 0 {
			continue
		}
		a, b := frames[before], frames[after]
		if a.MIDINote == nil || b.MIDINote == nil || *a.MIDINote != *b.MIDINote {
			continue
		}
		// 切点须明确落在两帧之间，且两帧都在同一音名连续段内部。
		if cut.Time <= a.Time || cut.Time >= b.Time {
			continue
		}
		// 切点左侧必须有同一连续段内完整落在切点之外的有声帧，否则它落在从静音
		// 起音的位置上，不是同一音高内部的重新起音，交由音符区间表达。
		// 右侧证据不足时仍保留候选，只是不据此分段（见 intervals）。
		runStart := before
		for runStart > 0 && frames[runStart-1].MIDINote != nil && *frames[runStart-1].MIDINote == *a.MIDINote {
			runStart--
		}
		if !voicedBeyond(frames[runStart:before+1], cut.Time, -1) {
			continue
		}
		// 相邻两帧之间有静音（段边缘、门限以下的空档）时，分段已经由帧本身表达，
		// 不再报告为同名内部的切点。
		if voicedGap(frames, before, after) {
			continue
		}
		out = append(out, cut)
	}
	return out
}

// voicedGap 判断两个相邻有声帧之间是否存在没有通过可信度门限的分析窗。
func voicedGap(frames []Frame, before, after int) bool {
	for i := before + 1; i < after; i++ {
		if frames[i].MIDINote == nil {
			return true
		}
	}
	return false
}

// voicedBeyond 判断切点某一侧是否有中心完全落在切点之外的有声帧。
func voicedBeyond(frames []Frame, cut float64, side int) bool {
	for _, f := range frames {
		if f.MIDINote == nil {
			continue
		}
		if side < 0 && f.Time < cut-windowHalf {
			return true
		}
		if side > 0 && f.Time > cut+windowHalf {
			return true
		}
	}
	return false
}
