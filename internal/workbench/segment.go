package workbench

import "math"

// 细粒度能量分割参数。8 kHz 下 block=32 样本 = 4 ms，hop=16 样本 = 2 ms，
// 足以分辨验收用例中 30 ms（240 样本）的停顿，并把边界误差压到数毫秒内。
const (
	segBlock    = 32
	segHop      = 16
	segEdgeWin  = 8
	segMinPairs = 48
)

// activitySegment 是一段连续有声样本区间 [Start, End)，边界已做样本级精修。
type activitySegment struct {
	Start int
	End   int
	Level float64 // 段内块 RMS 的典型水平
	Gate  float64 // 分割门限
}

type blockRMS struct {
	at  int
	rms float64
}

// detectSegments 只按实际样本做能量分割：不补零、不跨越录音端点；
// 已确认的静音间隔（哪怕只有 30 ms）会成为硬边界，后续证据窗口不得跨越。
func detectSegments(x []float64) []activitySegment {
	n := len(x)
	if n < segBlock {
		// 极短录音：只能按实际样本整体判断有无能量。
		if rms := rmsOf(x); rms > 0.006 {
			return []activitySegment{{Start: 0, End: n, Level: rms, Gate: 0.006}}
		}
		return nil
	}
	blocks := make([]blockRMS, 0, n/segHop+1)
	for at := 0; at+segBlock <= n; at += segHop {
		blocks = append(blocks, blockRMS{at: at, rms: rmsOf(x[at : at+segBlock])})
	}
	if len(blocks) == 0 {
		return nil
	}
	levels := make([]float64, len(blocks))
	for i, b := range blocks {
		levels[i] = b.rms
	}
	sortFloats(levels)
	// 自适应门限：先用低分位估计背景底噪（干净数字静音时为 0），
	// 门限取“底噪的数倍”与“最强段电平的一小部分”两者的较小者，
	// 再加绝对下限。这样无论录音大部分是静音、还是整段持续发声，
	// 都不会把底噪连成一片，也不会把持续低音的低 RMS 窗误判为静音。
	floor := percentileSorted(levels, 0.05)
	maxLevel := levels[len(levels)-1]
	gate := math.Max(0.006, math.Min(floor*4, maxLevel*0.15))

	active := make([]bool, len(blocks))
	activeCount := 0
	var levelSum float64
	for i, b := range blocks {
		active[i] = b.rms >= gate
		if active[i] {
			activeCount++
			levelSum += b.rms
		}
	}
	if activeCount == 0 {
		return nil
	}
	level := levelSum / float64(activeCount)

	var raw []activitySegment
	for i := 0; i < len(blocks); {
		if !active[i] {
			i++
			continue
		}
		j := i
		for j+1 < len(blocks) && active[j+1] {
			j++
		}
		raw = append(raw, activitySegment{
			Start: blocks[i].at,
			End:   blocks[j].at + segBlock,
			Level: level,
			Gate:  gate,
		})
		i = j + 1
	}
	// 边界精修：在粗边界附近用 2 ms 因果能量包络找低门限穿越点，
	// 再在 ±1.5 ms 内按样本幅度吸附到硬过渡（干净合成录音可达到样本级精度）。
	out := make([]activitySegment, 0, len(raw))
	for _, s := range raw {
		s.Start = refineStart(x, s.Start, gate, level)
		s.End = refineEnd(x, s.End, gate, level)
		s.Start, s.End = snapEdges(x, s.Start, s.End)
		if s.End > s.Start {
			out = append(out, s)
		}
	}
	// 合并几乎贴在一起、被极短（< 8 ms）能量凹口分开的同一段；
	// 30 ms 级别的已确认停顿远大于此，绝不会被合并吞掉。
	return bridgeTinyGaps(x, out)
}

func rmsOf(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	var sum float64
	for _, v := range x {
		sum += v * v
	}
	return math.Sqrt(sum / float64(len(x)))
}

// edgeRMS 返回以 i 为结束点、长度 segEdgeWin 的因果窗 RMS，
// 用于在粗边界附近定位硬切/淡入淡出的精确穿越点。
func edgeRMS(x []float64, i int) float64 {
	a := i - segEdgeWin + 1
	if a < 0 {
		a = 0
	}
	if i+1 > len(x) {
		return rmsOf(x[a:])
	}
	return rmsOf(x[a : i+1])
}

func edgeThreshold(gate, level float64) float64 {
	// 用段电平的 10% 作为边缘穿越门限，同时不低于分割门限，
	// 这样淡入淡出和硬切都能把边界定位在数毫秒内。
	return math.Max(gate, level*0.10)
}

func refineStart(x []float64, coarse int, gate, level float64) int {
	n := len(x)
	th := edgeThreshold(gate, level)
	lo := max(0, coarse-2*segBlock)
	hi := min(n, coarse+2*segBlock)
	for i := lo; i < hi; i++ {
		if edgeRMS(x, i) >= th {
			return i
		}
	}
	return max(0, coarse)
}

func refineEnd(x []float64, coarse int, gate, level float64) int {
	n := len(x)
	th := edgeThreshold(gate, level)
	lo := max(0, coarse-2*segBlock)
	hi := min(n, coarse+2*segBlock)
	last := coarse
	for i := lo; i < hi; i++ {
		if edgeRMS(x, i) >= th {
			last = i + 1
		}
	}
	if last <= 0 {
		return min(n, coarse)
	}
	return last
}

// snapEdges 在能量边界附近把端点吸附到样本级过渡：
// 门限取段内峰值幅度的 2% 与绝对下限的较大者，搜索范围限 ±12 样本，
// 因此即使遇到底噪或淡入淡出，边界也不会偏离能量估计超过 1.5 ms。
func snapEdges(x []float64, start, end int) (int, int) {
	n := len(x)
	peak := 0.0
	for i := start; i < end && i < n; i++ {
		if a := math.Abs(x[i]); a > peak {
			peak = a
		}
	}
	th := math.Max(0.01, peak*0.02)
	lo := max(0, start-12)
	hi := min(n, start+12)
	for i := lo; i < hi; i++ {
		if math.Abs(x[i]) >= th {
			start = i
			break
		}
	}
	lo = max(0, end-12)
	hi = min(n, end+12)
	last := end
	for i := hi - 1; i >= lo; i-- {
		if math.Abs(x[i]) >= th {
			last = i + 1
			break
		}
	}
	return start, last
}

// bridgeTinyGaps 合并间隔小于 8 ms（64 样本）的相邻段；停顿由能量分割
// 确认，30 ms 间隔（240 样本）不会被桥接。
func bridgeTinyGaps(x []float64, segs []activitySegment) []activitySegment {
	const bridge = 64
	if len(segs) <= 1 {
		return segs
	}
	out := []activitySegment{segs[0]}
	for _, s := range segs[1:] {
		prev := &out[len(out)-1]
		if s.Start-prev.End <= bridge {
			prev.End = s.End
			if s.Level > prev.Level {
				prev.Level = s.Level
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

func sortFloats(a []float64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(p * float64(len(sorted)-1))
	return sorted[idx]
}
