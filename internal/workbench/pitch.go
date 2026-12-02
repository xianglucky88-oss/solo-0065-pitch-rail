package workbench

import "math"

// minEvidenceCycles 是确认一个音高所需的最少干净周期数。
// 32.7 Hz 的周期约 245 样本：50 ms 截短段只有约 1.6 个周期，
// 必须判为证据不足；222 ms 完整低音有约 7.3 个周期，可以确认。
const minEvidenceCycles = 2.5

// pitchMeasurement 是在一段已经确认干净的样本上得到的单次音高测量。
type pitchMeasurement struct {
	Hz         float64
	Lag        float64
	Confidence float64
	Cycles     float64
	MIDI       int
	Cents      float64
	WindowLen  int
}

// rangeMargin 允许插值频率因亚样本误差略微越过搜索边界（0.3%≈5 音分），
// 避免最低音恰好等于 r.Low（如 32.7 Hz）时被边界舍入误杀。
const rangeMargin = 0.003

func (m pitchMeasurement) inRange(r request) bool {
	return m.Hz >= r.Low*(1-rangeMargin) && m.Hz <= r.High*(1+rangeMargin)
}

func (m pitchMeasurement) usable(r request) bool {
	return m.Hz > 0 && m.Confidence >= r.Threshold && m.inRange(r)
}

// measureSpan 估计单声部音高。调用方必须保证 span 内不含停顿或另一个音
// （证据窗口已按活动段裁剪），这样算出的音分才不会被跨段证据污染。
func measureSpan(span []float64, r request) pitchMeasurement {
	m := pitchMeasurement{WindowLen: len(span)}
	if len(span) < 16 {
		return m
	}
	x, rms := centered(span)
	if rms < 0.004 {
		return m
	}
	lo := int(math.Floor(analysisRate / r.High))
	hi := int(math.Ceil(analysisRate / r.Low))
	if lo < 1 {
		lo = 1
	}
	// 滞后越大需要的重叠对越多；只在有足够重叠样本的范围内搜索，
	// 避免短窗口尾部只剩一两对样本时相关系数伪接近 1。
	scanHi := hi
	if maxLag := len(x) - segMinPairs; maxLag < scanHi {
		scanHi = maxLag
	}
	if scanHi < lo {
		return m
	}
	scores := correlationScores(x, lo, scanHi)
	k := pickPeak(scores, lo, scanHi)
	if k == 0 {
		return m
	}
	lag := refine(scores, k)
	if lag <= 0 {
		lag = float64(k)
	}
	hz := analysisRate / lag
	m.Hz = hz
	m.Lag = lag
	m.Confidence = max(0, min(1, scores[k]))
	m.Cycles = float64(len(span)) / lag
	m.MIDI, m.Cents = tuning(hz, r.A4)
	return m
}

// correlationScores 返回归一化自相关系数，索引即样本滞后；
// 滞后超出 [lo,hi] 或重叠对数不足时对应位置为 0。
func correlationScores(samples []float64, lo, hi int) []float64 {
	out := make([]float64, hi+2)
	from := lo - 1
	if from < 1 {
		from = 1
	}
	for lag := from; lag <= hi+1; lag++ {
		if len(samples)-lag < segMinPairs {
			continue
		}
		x2, y2, xy := 0.0, 0.0, 0.0
		for i := 0; i+lag < len(samples); i++ {
			x, y := samples[i], samples[i+lag]
			x2 += x * x
			y2 += y * y
			xy += x * y
		}
		if x2*y2 > 0 {
			out[lag] = xy / math.Sqrt(x2*y2)
		}
	}
	return out
}
