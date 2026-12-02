package workbench

import (
	"math"
	"testing"
)

// warpedTone 按录音笔的实际走时生成一段连续 440 Hz 信号：
// 样点 0–7900 对应实际 0–1 秒，7900–16000 对应实际 1–2 秒，
// 信号相位始终按实际时间推进，因此校正后在真实时间上就是稳定的 A4。
func warpedTone() ([]int16, []Anchor) {
	const n = 16000
	samples := make([]int16, n)
	anchors := []Anchor{{0, 0}, {7900, 1.0}, {16000, 2.0}}
	phase := 0.0
	for i := range samples {
		t := measuredTime(anchors, int64(i))
		// 振荡器按实际时间推进：相邻样点的实际时间差决定相位增量。
		phase += 2 * math.Pi * 440.0 * (measuredTime(anchors, int64(i+1)) - t)
		samples[i] = int16(11000 * math.Sin(phase))
	}
	return samples, anchors
}

func measuredTime(anchors []Anchor, s int64) float64 {
	for i := 0; i+1 < len(anchors); i++ {
		a, b := anchors[i], anchors[i+1]
		if s <= b.Sample {
			return a.Time + (b.Time-a.Time)*float64(s-a.Sample)/float64(b.Sample-a.Sample)
		}
	}
	last := anchors[len(anchors)-1]
	return last.Time
}

func calibratedRequest(t *testing.T) request {
	t.Helper()
	samples, anchors := warpedTone()
	return request{
		WAV:        wave(samples, 8000),
		A4:         440,
		Low:        80,
		High:       900,
		Threshold:  .74,
		HopMS:      20,
		Calibrated: true,
		Anchors:    anchors,
	}
}

func TestCalibrationRestoresPitchAndTime(t *testing.T) {
	req := calibratedRequest(t)
	out, err := run(req)
	if err != nil {
		t.Fatalf("calibrated run: %v", err)
	}
	if !out.Calibrated || len(out.Anchors) != 3 || out.NominalHz != 8000 {
		t.Fatalf("结果未携带校正信息: %+v", out)
	}
	if len(out.Notes) != 1 || out.Notes[0].Label != "A4" {
		t.Fatalf("跨越标记的持续发声应保持为同一个音符，得到 %+v", out.Notes)
	}
	note := out.Notes[0]
	// 两侧稳定处各自的音分偏差不超过 5 音分，且两侧相差不超过 5 音分。
	var left, right []float64
	for _, f := range out.Frames {
		if f.Cents == nil {
			continue
		}
		if f.Time < 0.9 {
			left = append(left, *f.Cents)
		}
		if f.Time > 1.1 {
			right = append(right, *f.Cents)
		}
	}
	if len(left) == 0 || len(right) == 0 {
		t.Fatalf("稳定段帧不足: left=%d right=%d", len(left), len(right))
	}
	ml := meanCents(left)
	mr := meanCents(right)
	if math.Abs(ml) > 5 || math.Abs(mr) > 5 {
		t.Fatalf("稳定段音分偏差超出 ±5 音分: 左 %.2f 右 %.2f", ml, mr)
	}
	if math.Abs(ml-mr) > 5 {
		t.Fatalf("两侧稳定段相差 %.2f 音分，超过 5 音分", math.Abs(ml-mr))
	}
	// 实际经过时间轴：标记对应的实测时间必须落在正确的实际秒上。
	clk, err := buildClock(req.Anchors, 16000)
	if err != nil {
		t.Fatalf("buildClock: %v", err)
	}
	for _, want := range []struct {
		sample int64
		time   float64
	}{{0, 0}, {7900, 1.0}, {16000, 2.0}} {
		if got := clk.timeAt(want.sample); math.Abs(got-want.time) > 1e-9 {
			t.Fatalf("clock.timeAt(%d) = %.4f，应为 %.2f", want.sample, got, want.time)
		}
		if got := clk.sampleAt(want.time); math.Abs(got-float64(want.sample)) > 1e-9 {
			t.Fatalf("clock.sampleAt(%.2f) = %.4f，应为 %d", want.time, got, want.sample)
		}
	}
	if r := clk.rateAt(0); math.Abs(r-7900) > 1e-9 {
		t.Fatalf("第一段有效采样率 = %.2f，应为 7900", r)
	}
	if r := clk.rateAt(10000); math.Abs(r-8100) > 1e-9 {
		t.Fatalf("第二段有效采样率 = %.2f，应为 8100", r)
	}
	// 帧时间轴以实测时间为准：起点与中间标记落在对应实测秒，
	// 片尾最后一帧因分析窗宽度提前结束，偏差不超过一个窗长。
	if got := frameTimeAtSample(out.Frames, 0); math.Abs(got) > 0.03 {
		t.Fatalf("源样点 0 的帧时间 = %.3f，应贴近实测 0 s", got)
	}
	if got := frameTimeAtSample(out.Frames, 7900); math.Abs(got-1.0) > 0.03 {
		t.Fatalf("源样点 7900 的帧时间 = %.3f，应贴近实测 1 s", got)
	}
	tailGap := clk.timeAt(15999) - out.Frames[len(out.Frames)-1].Time
	if tailGap < 0 || tailGap > float64(frameSize)/analysisRate {
		t.Fatalf("片尾帧时间偏差 %.3f 超出一个分析窗", tailGap)
	}
	// 试听起点映射回原 WAV 样点：实际 1 秒处的帧，其分析窗起点
	// （即试听起点）应指回源样点 7900 之前约半个窗（192 分析样点，
	// 对应约 158 个源样点）的位置，而不是另一段的样点。
	best := nearestFrame(out.Frames, 1.0)
	if best.SourceStart > 7900 || best.SourceStart < 7900-200 {
		t.Fatalf("实际 1 s 处帧的试听起点未落在源样点 7900 前半窗内: %d", best.SourceStart)
	}
	if inverse := clk.sampleAt(best.Time - float64(frameSize/2)/analysisRate); math.Abs(inverse-float64(best.SourceStart)) > 1 {
		t.Fatalf("试听起点 %d 与时间轴反查值 %.2f 不一致", best.SourceStart, inverse)
	}
	if note.SourceStart < 0 || note.SourceStart >= 16000 {
		t.Fatalf("音符试听起点越界: %d", note.SourceStart)
	}
}

func TestUncalibratedKeepsNominalInterpretation(t *testing.T) {
	req := calibratedRequest(t)
	req.Calibrated = false
	req.Anchors = nil
	out, err := run(req)
	if err != nil {
		t.Fatalf("nominal run: %v", err)
	}
	if out.Calibrated {
		t.Fatal("关闭校时后结果不应标记为已校正")
	}
	// 不校正时，按标称 8 kHz 解读，两侧稳定段存在方向相反的走时偏差
	// （前段约 +21.7 音分、后段约 −21.7 音分），与校正后的稳定 A4 明显不同。
	var left, right []float64
	for _, f := range out.Frames {
		if f.Cents == nil {
			continue
		}
		if f.Time < 0.9 {
			left = append(left, *f.Cents)
		}
		if f.Time > 1.1 {
			right = append(right, *f.Cents)
		}
	}
	ml, mr := meanCents(left), meanCents(right)
	if math.Abs(ml) <= 5 || math.Abs(mr) <= 5 || ml*mr >= 0 {
		t.Fatalf("关闭校时后仍按实测口径解读: 左 %.2f 右 %.2f 音分", ml, mr)
	}
	// 标称口径下帧时间按标称采样率，源样点与帧中心时间保持 8000:1。
	f0 := out.Frames[len(out.Frames)/2]
	if math.Abs(float64(f0.SourceStart+frameSize/2)-f0.Time*8000) > 1 {
		t.Fatalf("标称口径试听映射错误: sample=%d time=%.3f", f0.SourceStart, f0.Time)
	}
}

func TestInvalidAnchorRecordsRejected(t *testing.T) {
	base := calibratedRequest(t)
	cases := map[string][]Anchor{
		"重复样点":   {{0, 0}, {7900, 1.0}, {7900, 1.5}, {16000, 2.0}},
		"逆序样点":   {{0, 0}, {16000, 2.0}, {7900, 1.0}},
		"实测时间倒流": {{0, 0}, {7900, 1.0}, {16000, 0.9}},
		"未覆盖结尾":  {{0, 0}, {7900, 1.0}, {12000, 1.6}},
		"未覆盖起点":  {{100, 0}, {7900, 1.0}, {16000, 2.0}},
		"记录不足":   {{0, 0}},
	}
	for name, anchors := range cases {
		req := base
		req.Anchors = anchors
		if _, err := run(req); err == nil {
			t.Fatalf("%s 的校正记录应被拒绝", name)
		}
	}
}

func frameTimeAtSample(frames []Frame, sample int64) float64 {
	best := frames[0]
	diff := math.Abs(float64(frames[0].SourceStart - sample))
	for _, f := range frames[1:] {
		if d := math.Abs(float64(f.SourceStart - sample)); d < diff {
			best, diff = f, d
		}
	}
	return best.Time
}

func nearestFrame(frames []Frame, t float64) Frame {
	best := frames[0]
	diff := math.Abs(frames[0].Time - t)
	for _, f := range frames[1:] {
		if d := math.Abs(f.Time - t); d < diff {
			best, diff = f, d
		}
	}
	return best
}

func meanCents(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
