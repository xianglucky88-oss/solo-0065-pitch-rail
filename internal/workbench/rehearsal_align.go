package workbench

import "math"

// alignment 描述一段待核对片段相对排练时间轴的落点结论。
type alignment struct {
	// Status 为 "exact"（共同原声只支持一个整帧落点）或 "pending"（多个落点可解释同一段原声）。
	status string
	// Start 是已确认或唯一解的整帧起点；待核且未确认时为 -1。
	start int
	// Candidates 是可能起点范围内所有可解释原声的整帧落点。
	candidates []int
}

// alignClip 在可能起点 [lo,hi] 内，把 clip 与参考片段 ref 的共同校时原声做整帧比对。
// dense 为 true 时整段对照窗都参与（严格周期对照）；否则只在参考片段确实录到原声
// （能量超掩膜阈值）的样本上打分，敲击之间的静音不参与。
// 唯一强落点时返回 exact；多个等价落点（严格周期信号）时返回 pending。
func alignClip(ref, clip []float64, lo, hi, calibLocal, calibLen int, dense bool) alignment {
	active := make([]int, 0, calibLen)
	for k := 0; k < calibLen; k++ {
		i := calibLocal + k
		if i < 0 || i >= len(ref) {
			continue
		}
		if dense || math.Abs(ref[i]) > strikeMaskLevel {
			active = append(active, i)
		}
	}
	scores := make([]float64, hi-lo+1)
	best := math.Inf(-1)
	for off := lo; off <= hi; off++ {
		scores[off-lo] = maskedCorrelation(ref, clip, off, active)
		if scores[off-lo] > best {
			best = scores[off-lo]
		}
	}
	// 与最高分足够接近（严格周期信号会得到若干完全相等的分数）的落点都可解释原声。
	const tolerance = 1e-6
	candidates := []int{}
	for off := lo; off <= hi; off++ {
		if best-scores[off-lo] <= tolerance {
			candidates = append(candidates, off)
		}
	}
	if len(candidates) == 1 {
		return alignment{status: "exact", start: candidates[0], candidates: candidates}
	}
	return alignment{status: "pending", start: -1, candidates: candidates}
}

// maskedCorrelation 只在 ref 的活跃样本上比较两段采样；
// clip 对应位置越界（该偏移下没有录到）时该偏移不可行，记 0 分。
func maskedCorrelation(ref, clip []float64, offset int, active []int) float64 {
	xy, x2, y2 := 0.0, 0.0, 0.0
	for _, ri := range active {
		ci := ri - offset
		if ci < 0 || ci >= len(clip) {
			return 0
		}
		x, y := ref[ri], clip[ci]
		xy += x * y
		x2 += x * x
		y2 += y * y
	}
	if x2*y2 == 0 {
		return 0
	}
	return xy / math.Sqrt(x2*y2)
}
