package workbench

import "math"

// bendProofRate 是推弦复核校样的采样率：8 kHz 单声道 PCM16。
const bendProofRate = 8000

// BendProofSamples 按任务验收校样逐采样合成：
//
//	0.000–0.180 ms 持续 G4（392 Hz）
//	0.180–0.200 s（20 ms）音分均匀上推 200 音分，最高点恰为 A4（440 Hz）
//	0.200–0.236 s（36 ms）音分均匀回到 G4，推弦中不断声
//	0.236–0.350 s 继续 G4
//	0.350–0.362 s 静音 12 ms
//	0.362–0.386 s 单独 A4 24 ms（音高与推弦最高点相同）
//	0.386–0.398 s 静音 12 ms
//	0.398–0.518 s 重新起奏 G4 并保持 120 ms
//
// 每个发声段都是清楚的单音（纯正弦），弯音的音分随时间线性变化。
func BendProofSamples() []int16 {
	type segment struct {
		t0, t1 float64
		kind   string
	}
	segments := []segment{
		{0, .180, "g4"},
		{.180, .200, "up"},
		{.200, .236, "down"},
		{.236, .350, "g4"},
		{.362, .386, "a4"},
		{.398, .518, "g4"},
	}
	total := int(math.Round(.518 * bendProofRate))
	out := make([]int16, total)
	phase := 0.0
	for i := 0; i < total; i++ {
		t := float64(i) / bendProofRate
		cents, active := 0.0, false
		for _, seg := range segments {
			if t >= seg.t0 && t < seg.t1 {
				active = true
				switch seg.kind {
				case "g4":
					cents = 0
				case "a4":
					cents = 1200 * math.Log2(440.0/392.0)
				case "up":
					cents = 200 * (t - seg.t0) / (seg.t1 - seg.t0)
				case "down":
					cents = 200 * (1 - (t-seg.t0)/(seg.t1-seg.t0))
				}
				break
			}
		}
		if !active {
			continue
		}
		frequency := 392.0 * math.Pow(2, cents/1200)
		phase += 2 * math.Pi * frequency / bendProofRate
		out[i] = int16(11000 * math.Sin(phase))
	}
	return out
}

// bendProofRequest 返回可直接 POST /api/run 或 /api/bend-review 的校样请求，
// 帧间隔特意取验收条件中的 40 ms；复核细帧分析不受该值影响。
func bendProofRequest() request {
	return request{
		WAV:        wave(BendProofSamples(), bendProofRate),
		A4:         440,
		Low:        80,
		High:       900,
		Threshold:  .74,
		HopMS:      40,
		BendReview: true,
	}
}
