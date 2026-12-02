package workbench

type Note struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
}

// windowHalf 是分析窗的半宽（秒）。窗中心离切点不足半宽的帧同时含有切点两侧的声音，
// 只用于归属，不参与任一侧的音分统计。
const windowHalf = float64(frameSize) / (2 * analysisRate)

const minNoteFrames = 3

// intervals 按音名连续段生成音符，并在同一音名内部用可信切点分开重新起音。
// 返回的音符与切点列表一一对应：被采用的切点 Applied 为 true；
// 证据不足或无法干净分段的候选仍以 Applied=false 返回，供老师定位核听。
func intervals(frames []Frame, hop float64, cuts []Cut) ([]Note, []Cut) {
	notes := []Note{}
	merged := make([]bool, len(cuts))
	for at := 0; at < len(frames); {
		first := at
		if frames[at].MIDINote == nil {
			at++
			continue
		}
		midi := *frames[at].MIDINote
		for at < len(frames) && frames[at].MIDINote != nil && *frames[at].MIDINote == midi {
			at++
		}
		track := frames[first:at]
		if len(track) < minNoteFrames {
			continue
		}
		start := track[0].Time - hop/2
		end := track[len(track)-1].Time + hop/2
		inside := []int{}
		for k := range cuts {
			if cuts[k].Applied && cuts[k].Time > start && cuts[k].Time < end {
				inside = append(inside, k)
			}
		}
		part, used := splitRun(track, midi, start, end, inside, cuts)
		for _, k := range used {
			merged[k] = true
		}
		notes = append(notes, part...)
	}
	for k := range cuts {
		if cuts[k].Applied && !merged[k] {
			cuts[k].Applied = false
		}
	}
	return notes, cuts
}

// splitRun 把一个同音名连续段按切点分组。每个分界恰好被两侧音符共用：
// 前一个音的结束和后一个音的开始都是切点时间，不因半帧格回退到上一组。
// 某组帧数太少或某一侧没有完整落在切点外的帧时，撤销该切点并放弃分段。
func splitRun(track []Frame, midi int, start, end float64, inside []int, cuts []Cut) ([]Note, []int) {
	order := append([]int{}, inside...)
	for a := 1; a < len(order); a++ {
		for b := a; b > 0 && cuts[order[b]].Time < cuts[order[b-1]].Time; b-- {
			order[b], order[b-1] = order[b-1], order[b]
		}
	}
	for len(order) > 0 {
		bounds := []float64{start}
		for _, k := range order {
			bounds = append(bounds, cuts[k].Time)
		}
		bounds = append(bounds, end)

		groups := groupFrames(track, bounds)
		bad := -1
		for g := range groups {
			if len(groups[g]) < minNoteFrames {
				bad = g
				break
			}
		}
		weak := -1
		for g := 1; g < len(bounds)-1 && bad < 0 && weak < 0; g++ {
			// 每个内部分界两侧都要有完整落在切点外的帧，否则证据不足。
			if !clearFrame(track, bounds[g], -1) || !clearFrame(track, bounds[g], +1) {
				weak = g
			}
		}
		parts := make([]Note, 0, len(groups))
		complete := bad < 0 && weak < 0
		for g := 0; g < len(groups) && complete; g++ {
			stable := stableFrames(groups[g], bounds, g, len(groups))
			if len(stable) == 0 {
				complete = false
				break
			}
			bias, spread := dispersion(stable)
			parts = append(parts, Note{noteName(midi), bounds[g], bounds[g+1], bias, spread, len(stable)})
		}
		if complete {
			return parts, order
		}
		// 撤销一个分界：优先撤销证据不足的那个；否则撤销产生过短一组的那一侧。
		remove := 0
		switch {
		case weak > 0:
			remove = weak - 1
		case bad == 0:
			remove = 0
		case bad == len(groups)-1:
			remove = len(order) - 1
		case len(groups[bad-1]) <= len(groups[bad+1]):
			remove = bad - 1
		default:
			remove = bad
		}
		order = append(order[:remove], order[remove+1:]...)
	}
	bias, spread := dispersion(track)
	return []Note{{noteName(midi), start, end, bias, spread, len(track)}}, nil
}

// groupFrames 按帧中心把连续段分到相邻分界之间。每个帧只属于一组。
func groupFrames(track []Frame, bounds []float64) [][]Frame {
	groups := make([][]Frame, len(bounds)-1)
	g := 0
	for _, f := range track {
		for g < len(bounds)-2 && f.Time >= bounds[g+1] {
			g++
		}
		groups[g] = append(groups[g], f)
	}
	return groups
}

// stableFrames 去掉中心离切点不足半窗宽的帧。段边缘不是切点，不受影响。
func stableFrames(group []Frame, bounds []float64, g, total int) []Frame {
	out := make([]Frame, 0, len(group))
	for _, f := range group {
		if g > 0 && f.Time < bounds[g]+windowHalf {
			continue
		}
		if g < total-1 && f.Time > bounds[g+1]-windowHalf {
			continue
		}
		out = append(out, f)
	}
	return out
}

// clearFrame 判断切点某一侧是否至少有一帧中心完整落在切点之外。
func clearFrame(track []Frame, cut float64, side int) bool {
	for _, f := range track {
		if side < 0 && f.Time < cut-windowHalf {
			return true
		}
		if side > 0 && f.Time > cut+windowHalf {
			return true
		}
	}
	return false
}
