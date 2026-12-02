package workbench

import "math"

// Cut 是同一音高内部一次重新起音（换弓、重新吐音）的候选取点。
// Applied 为 true 表示已据此把同名音分成两个音符；
// 为 false 表示这里确有能量回落和回升，但深度或回升速度不足以可靠分段，
// 或分段后某一侧证据太少。前端据此给出可点击的核听位置，但不拆音符。
type Cut struct {
	Time     float64 `json:"time"`
	DepthDB  float64 `json:"depthDb"`
	AttackMS float64 `json:"attackMs"`
	Applied  bool    `json:"applied"`
}

const (
	// 包络以 1 ms 为格点；局部低谷向两侧各看 130 ms。
	cutLookMS      = 130
	cutGapMS       = 8
	cutCandidateDB = 2.0
	cutApplyDB     = 3.0
	cutMaxAttackMS = 40
	// 两侧稳定电平相差太多是一次整体强弱变化（渐强、渐弱），不是重新起音。
	cutBalanceDB = 10
	// 低谷若是一段平台（真正的静音间隙），切点放在回升开始处。
	cutPlateauDB = 1.0
)

// featureWindowMS 取约 2.5 个基音周期：既保留换弓或重新吐音时的短暂回落，
// 又不让单个周期的波形结构本身造成包络起伏。
func featureWindowMS(hz float64) float64 {
	if hz <= 0 {
		return 6
	}
	return max(3, min(25, 2500/hz))
}

// envelopeAt 返回 1 ms 格点的能量包络（dB），用前缀和避免逐格重复求和。
func envelopeAt(samples []float64, rate int, winMS float64) []float64 {
	if rate <= 0 || len(samples) == 0 {
		return nil
	}
	step := rate / 1000
	if step < 1 {
		step = 1
	}
	w := int(math.Round(winMS * float64(rate) / 1000))
	if w < step {
		w = step
	}
	prefix := make([]float64, len(samples)+1)
	for i, x := range samples {
		prefix[i+1] = prefix[i] + x*x
	}
	n := (len(samples)-1)/step + 1
	out := make([]float64, n)
	for i := range out {
		start := i*step - w/2
		end := start + w
		if start < 0 {
			start = 0
		}
		if end > len(samples) {
			end = len(samples)
		}
		mean := (prefix[end] - prefix[start]) / float64(max(1, end-start))
		out[i] = 10 * math.Log10(mean+1e-12)
	}
	return out
}

// detectCuts 在波形能量包络里找“先回落、随即明显回升”的位置。
// 颤音和缓慢的强弱变化不会形成足够深的低谷；一次平滑加重只形成上凸。
// 只报告达到候选深度的位置，是否真正分段由 intervals 结合帧证据决定。
func detectCuts(samples []float64, rate int, pitches []float64) []Cut {
	env := envelopeAt(samples, rate, featureWindowMS(dominantPitch(pitches)))
	if len(env) < 2*cutLookMS+3*cutGapMS {
		return []Cut{}
	}
	peak := env[0]
	for _, v := range env[1:] {
		if v > peak {
			peak = v
		}
	}
	floor := peak - 45
	cands := []cutCandidate{}
	for i := cutLookMS; i+cutLookMS < len(env); i++ {
		if !(env[i] <= env[i-1] && env[i] <= env[i+1]) {
			continue
		}
		if !(env[i] <= env[i-3] && env[i] <= env[i+3]) {
			continue
		}
		pre, post := -200.0, -200.0
		for j := i - cutLookMS; j <= i-cutGapMS; j++ {
			if env[j] > pre {
				pre = env[j]
			}
		}
		for j := i + cutGapMS; j <= i+cutLookMS; j++ {
			if env[j] > post {
				post = env[j]
			}
		}
		// 两侧的稳定电平应大致相当；明显不同的正是一次整体强弱变化。
		if pre < floor || post < floor || math.Abs(pre-post) > cutBalanceDB {
			continue
		}
		base := math.Min(pre, post)
		depth := base - env[i]
		if depth < cutCandidateDB {
			continue
		}
		// 平台状低谷（真实的短暂静音）把切点移到回升开始处，也就是新一次起音的起点。
		at := i
		for at+1 < len(env) && env[at+1] <= env[i]+cutPlateauDB {
			at++
		}
		attack := math.Inf(1)
		for j := at + 1; j < len(env) && j <= at+cutMaxAttackMS+40; j++ {
			if env[j] >= base-cutPlateauDB {
				attack = float64(j - at)
				break
			}
		}
		if math.IsInf(attack, 1) {
			continue
		}
		cands = append(cands, cutCandidate{
			time:     float64(at) / 1000,
			depth:    depth,
			attackMS: attack,
			strong:   depth >= cutApplyDB && attack <= cutMaxAttackMS,
		})
		i = at
	}
	// 同一个低谷附近的多个格点合并，保留最深的一个。
	merged := []cutCandidate{}
	for _, c := range cands {
		if len(merged) > 0 && c.time-merged[len(merged)-1].time <= 0.05 {
			if c.depth > merged[len(merged)-1].depth {
				merged[len(merged)-1] = c
			}
			continue
		}
		merged = append(merged, c)
	}
	// 周期性音量摆动（揉弦、气声）留下的成串低谷不是重新起音。
	merged = withoutTremolo(merged)
	out := make([]Cut, 0, len(merged))
	for _, c := range merged {
		out = append(out, Cut{Time: c.time, DepthDB: c.depth, AttackMS: c.attackMS, Applied: c.strong})
	}
	return out
}

// withoutTremolo 去掉成串、间隔近乎均匀、深度相近的低谷。
// 它们是颤音带出的周期性强弱摆动（揉弦、气声），不是一次重新起音；
// 换弓或重新吐音即使连续出现，深浅和间隔也很少如此整齐。
// 一串摆动的首尾常常被淡入淡出截短，因此还允许按同一间隔向两端各延伸一个。
func withoutTremolo(cands []cutCandidate) []cutCandidate {
	const (
		minSpacing = 0.08
		maxSpacing = 0.40
		spacingTol = 0.30
		depthTol   = 2.5
	)
	same := func(a, b cutCandidate, base float64) bool {
		spacing := b.time - a.time
		return spacing >= minSpacing && spacing <= maxSpacing &&
			math.Abs(spacing-base) <= spacingTol*base &&
			math.Abs(b.depth-a.depth) <= depthTol
	}
	drop := make([]bool, len(cands))
	for i := 0; i < len(cands); {
		run := 1
		for j := i + 1; j < len(cands) && same(cands[j-1], cands[j], cands[i+1].time-cands[i].time); j++ {
			run++
		}
		if run < 3 {
			i++
			continue
		}
		period := cands[i+1].time - cands[i].time
		first, last := i, i+run-1
		// 向前、向后按同一间隔延伸，直到不再是低谷或遇到录音边缘。
		for first > 0 && same(cands[first-1], cands[first], period) {
			first--
			run++
		}
		for last+1 < len(cands) && same(cands[last], cands[last+1], period) {
			last++
			run++
		}
		for k := first; k <= last; k++ {
			drop[k] = true
		}
		i = last + 1
	}
	out := []cutCandidate{}
	for k, c := range cands {
		if !drop[k] {
			out = append(out, c)
		}
	}
	return out
}

type cutCandidate struct {
	time     float64
	depth    float64
	attackMS float64
	strong   bool
}

// dominantPitch 取有声帧音高的中位数，用来选择包络窗宽。
func dominantPitch(pitches []float64) float64 {
	if len(pitches) == 0 {
		return 0
	}
	values := append([]float64{}, pitches...)
	for a := 1; a < len(values); a++ {
		for b := a; b > 0 && values[b] < values[b-1]; b-- {
			values[b], values[b-1] = values[b-1], values[b]
		}
	}
	return values[len(values)/2]
}
