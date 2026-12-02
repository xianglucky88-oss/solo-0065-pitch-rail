package workbench

func resample(in []float64, rate int) []float64 {
	const dst = analysisRate
	if rate == dst {
		return in
	}
	out := make([]float64, len(in)*dst/rate)
	for i := range out {
		out[i] = resampleOutput(in, rate, i)
	}
	return out
}

// resampleOutput 计算整段重采样中第 globalIndex 个 8 kHz 输出样。
// 抽成独立函数是为了让交接件只凭稀疏保存的源帧、按绝对源位置重算
// 指定分析窗时，走与整份录音完全相同的加权与浮点累加顺序。
func resampleOutput(in []float64, rate, globalIndex int) float64 {
	const dst = analysisRate
	start, end := globalIndex*rate, (globalIndex+1)*rate
	first, last := start/dst, (end-1)/dst
	var value float64
	for j := first; j <= last; j++ {
		overlap := min(end, (j+1)*dst) - max(start, j*dst)
		value += in[j] * float64(overlap) / float64(rate)
	}
	return value
}

// resampleWindowAt 从“按零基源帧位置取单声道样本”的提供者出发，计算
// 8 kHz 网格上 [k0, k0+n) 的输出。monoAt 必须对该范围涉及的每个源帧
// 都返回原值；缺失帧应由证据检查先拦下。
func resampleWindowAt(monoAt func(position int) float64, rate, k0, n int) []float64 {
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		k := k0 + i
		start, end := k*rate, (k+1)*rate
		first, last := start/analysisRate, (end-1)/analysisRate
		var value float64
		for j := first; j <= last; j++ {
			overlap := min(end, (j+1)*analysisRate) - max(start, j*analysisRate)
			value += monoAt(j) * float64(overlap) / float64(rate)
		}
		out[i] = value
	}
	return out
}
