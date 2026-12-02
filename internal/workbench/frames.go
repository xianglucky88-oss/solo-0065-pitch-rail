package workbench

import "math"

type Frame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
}

// hopSamples 返回给定帧间隔（毫秒）在 8 kHz 分析网格上的跳样数。
// HopMS 为整数毫秒，因此 hopMS*8000/1000 恒为整数。
func hopSamples(hopMS int) int {
	return hopMS * analysisRate / 1000
}

// frameCenterTime 返回第 frameIndex 个分析帧的中心在原始录音时间轴上的
// 秒数。分析窗口在 8 kHz 网格上从 frameIndex*hop 开始，窗口长 384 样。
func frameCenterTime(frameIndex, hopMS int) float64 {
	at := frameIndex * hopSamples(hopMS)
	return float64(at+frameSize/2) / analysisRate
}

// resolveFrameIndex 把“选窗中心时间（秒）”吸附到最近的分析帧序号。
// 选窗在音高台上对应的就是分帧结果中的一帧。
func resolveFrameIndex(centerSeconds float64, hopMS int) int {
	hopSeconds := float64(hopMS) / 1000
	centerOffset := float64(frameSize/2) / analysisRate
	return int(math.Round((centerSeconds - centerOffset) / hopSeconds))
}

func analyze(samples []float64, r request) []Frame {
	starts := windowStarts(len(samples), hopSamples(r.HopMS))
	out := make([]Frame, 0, len(starts))
	for _, at := range starts {
		out = append(out, analyzeWindow(samples[at:at+frameSize], at, r))
	}
	return out
}

// analyzeWindow 对一个 8 kHz、长度恰为 frameSize 的分析窗口执行与整段
// 分析完全相同的估计与定调，保证交接件重算结果与整份源录音一致。
func analyzeWindow(window []float64, at int, r request) Frame {
	hz, confidence := estimate(window, r)
	f := Frame{Time: float64(at+frameSize/2) / analysisRate, Confidence: confidence}
	if hz > 0 {
		m, c := tuning(hz, r.A4)
		f.Hz = &hz
		f.MIDINote = &m
		f.Cents = &c
	}
	return f
}
