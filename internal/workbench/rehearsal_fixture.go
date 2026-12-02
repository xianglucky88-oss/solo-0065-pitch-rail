package workbench

import "math"

// 三段校样的固定参数：均为同一采样时钟下的 8 kHz 单声道 PCM16 WAV，
// 按 10 毫秒（80 帧）的分析帧间隔核对。
const (
	proofRate        = analysisRate
	proofLength      = 16000 // A、B 各 16000 帧
	calibStart       = 8400  // A 上共同校时原声的起点
	calibLength      = 2000  // 8400..10399
	calibMargin      = 200   // 题目所述“前后余量”
	proofBOffset     = 8000  // 校样中 B 的正确整帧落点
	proofRangeLo     = 7980  // B 的可能起点范围
	proofRangeHi     = 8020
	g4Start          = 3600 // B 局部帧 3600..6499 为稳定 G4
	g4Length         = 2900
	cSilentFrames    = 800   // C 开头实际录到的静音
	cStartRehearsal  = 24800 // C 的准确整帧起点
	proofHop         = 80    // 10 ms
	proofA4Hz        = 440.0
	proofG4Hz        = 392.0
	proofStrikeHz    = 1000.0
	proofToneLevel   = 11000
	proofStrikeLevel = 12000
	strikeFrames     = 48
	// 敲击比对窗在三次敲击首尾之外各留的余量。
	strikeSearchPad = 40
	// strikeMaskLevel 是归一化振幅阈值：超过它的样本才算“录到原声”。
	strikeMaskLevel = 0.05
)

// proofSpec 描述一次三段校样。Lo/Hi 是 B 在排练时间轴上的可能起点范围（闭区间，整帧）。
// periodic 为 true 时，共同校时段连同前后余量改为严格每 8 帧重复的对照波形，
// 此时原声在余量范围内支持多个整帧落点。
type proofSpec struct {
	lo, hi   int
	periodic bool
}

func proofSpecUnique() proofSpec {
	return proofSpec{lo: proofRangeLo, hi: proofRangeHi, periodic: false}
}
func proofSpecPeriodic() proofSpec {
	return proofSpec{lo: proofRangeLo, hi: proofRangeHi, periodic: true}
}

// buildProof 生成 A、B、C 三段 WAV 及各自的起点描述。
func buildProof(spec proofSpec) (aWAV, bWAV, cWAV []byte, bLo, bHi int) {
	a := make([]int16, proofLength)
	b := make([]int16, proofLength)

	// 校时区（含前后余量）的共同原声。范围外保持 A4 / 分段音。
	// 周期模式把对照区扩大到覆盖整个可能起点范围，避免边界效应破坏多落点等价性。
	margin := calibMargin
	if spec.periodic {
		margin = calibMargin + (proofRangeHi - proofBOffset)
	}
	lo := calibStart - margin
	hi := calibStart + calibLength + margin
	markCalibrationA(a, lo, hi, spec.periodic)
	if spec.periodic {
		// B 的周期区按其局部坐标对称布置，保证任何候选偏移下方波都完整落在区内。
		bPeriodicLo := (calibStart - proofBOffset) - margin - (proofRangeHi - proofBOffset)
		bPeriodicHi := (calibStart + calibLength - proofBOffset) + margin + (proofBOffset - proofRangeLo)
		writePeriodic(b, bPeriodicLo, bPeriodicHi)
	} else {
		markCalibrationB(b, lo, hi, false)
	}

	paintTone(a, 0, len(a), proofA4Hz, lo, hi)
	// B 的校时区局部坐标 = A 坐标 − 8000。
	var bSkipLo, bSkipHi int
	if spec.periodic {
		bSkipLo = (calibStart - proofBOffset) - margin - (proofRangeHi - proofBOffset)
		bSkipHi = (calibStart + calibLength - proofBOffset) + margin + (proofBOffset - proofRangeLo)
	} else {
		bSkipLo, bSkipHi = lo-proofBOffset, hi-proofBOffset
	}
	paintTone(b, 0, len(b), proofA4Hz, bSkipLo, bSkipHi)
	// B 的局部 3600..6499 是稳定 G4（与校时区不相交）。
	paintTone(b, g4Start, g4Start+g4Length, proofG4Hz, bSkipLo, bSkipHi)

	// C：从排练帧 24800 开始，开头 800 帧是实际录到的静音，其余为 A4。
	c := make([]int16, cSilentFrames+proofLength)
	paintTone(c, cSilentFrames, len(c), proofA4Hz, -1, -1)

	return wave(a, proofRate), wave(b, proofRate), wave(c, proofRate), spec.lo, spec.hi
}

func markCalibrationA(buf []int16, lo, hi int, periodic bool) {
	if periodic {
		writePeriodic(buf, lo, hi)
		return
	}
	// 三次敲击位于 A 的 8450、9200、10150；前后间隔刻意不同：750 帧与 950 帧。
	for _, at := range []int{8450, 9200, 10150} {
		paintStrike(buf, at)
	}
}

// markCalibrationB 在 B 的局部帧坐标上写入同一段原声。
// B 落在排练帧 8000 时，局部帧 = 排练帧 − 8000，故敲击位于 450、1200、2150。
func markCalibrationB(buf []int16, lo, hi int, periodic bool) {
	if periodic {
		// 周期对照：按局部帧号每 8 帧重复，多个整帧落点都能解释同一段原声。
		writePeriodic(buf, lo-proofBOffset, hi-proofBOffset)
		return
	}
	for _, at := range []int{8450 - proofBOffset, 9200 - proofBOffset, 10150 - proofBOffset} {
		paintStrike(buf, at)
	}
}

// writePeriodic 写严格每 8 帧重复的对照波形（占空比 50% 的方波）。
func writePeriodic(buf []int16, lo, hi int) {
	for i := lo; i < hi; i++ {
		if i%8 < 4 {
			buf[i] = proofStrikeLevel
		} else {
			buf[i] = -proofStrikeLevel
		}
	}
}

func paintStrike(buf []int16, at int) {
	for k := 0; k < strikeFrames; k++ {
		// 起落清楚：两端线性收边的短正弦。
		env := math.Min(float64(k)/8, float64(strikeFrames-1-k)/8)
		phase := 2 * math.Pi * proofStrikeHz * float64(k) / proofRate
		buf[at+k] = int16(proofStrikeLevel * math.Min(1, env) * math.Sin(phase))
	}
}

// paintTone 在 [start,end) 写入连续正弦，跳过 skipLo..skipHi（校时原声区）。
// 相位按帧号直接计算，保证两段缓冲同一局部帧号上的波形完全一致，
// 这样共同原声的整帧比对才不会被跳过区间造成的相位差污染。
func paintTone(buf []int16, start, end int, hz float64, skipLo, skipHi int) {
	for i := start; i < end; i++ {
		if skipLo >= 0 && i >= skipLo && i < skipHi {
			continue
		}
		phase := 2 * math.Pi * hz * float64(i) / proofRate
		buf[i] = int16(proofToneLevel * math.Sin(phase))
	}
}
