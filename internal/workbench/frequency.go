package workbench

// estimate 保留旧入口：在给定样本窗上做一次音高估计，供既有调用与测试使用。
// 新的时间格分析走 plan / measureSpan 的多尺度证据流程。
func estimate(samples []float64, r request) (float64, float64) {
	m := measureSpan(samples, r)
	if !m.usable(r) {
		return 0, m.Confidence
	}
	return m.Hz, m.Confidence
}
