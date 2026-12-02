package workbench

import (
	"fmt"
	"math"
	"testing"
)

// 测试用的合成工具：单声部、含谐波、可带颤音和任意音量包络。

type segment struct {
	from, to       float64
	hz, vib, vibHz float64
	gain           func(t float64) float64
}

func synthesize(rate int, seconds float64, segments ...segment) []int16 {
	n := int(seconds * float64(rate))
	mix := make([]float64, n)
	for _, s := range segments {
		phase := 0.0
		for i := int(s.from * float64(rate)); i < min(n, int(s.to*float64(rate))); i++ {
			t := float64(i) / float64(rate)
			f := s.hz * (1 + s.vib*math.Sin(2*math.Pi*s.vibHz*t))
			phase += 2 * math.Pi * f / float64(rate)
			g := 1.0
			if s.gain != nil {
				g = s.gain(t)
			}
			mix[i] += g * (math.Sin(phase) + .26*math.Sin(2*phase))
		}
	}
	out := make([]int16, n)
	for i, v := range mix {
		out[i] = int16(max(-32000, min(32000, v*8000)))
	}
	return out
}

// fade 在段落首尾做线性淡入淡出。
func fade(from, to, rise, fall float64) func(t float64) float64 {
	return func(t float64) float64 {
		if t < from || t >= to {
			return 0
		}
		g := 1.0
		if rise > 0 && t < from+rise {
			g = (t - from) / rise
		}
		if fall > 0 && t > to-fall {
			g = (to - t) / fall
		}
		return g
	}
}

// bowChange 模拟一次换弓或重新吐音：release 内降到 ratio，再在 attack 内回到原音量。
// ratio=1 时为纯平滑加重，不产生回落。
func bowChange(at, release, attack, ratio float64) func(t float64) float64 {
	return func(t float64) float64 {
		g := 1.0
		if t > at-release && t < at {
			g = 1 - (1-ratio)*math.Pow(math.Sin(math.Pi/2*(t-(at-release))/release), 2)
		}
		if t >= at && t < at+attack {
			g = ratio + (1-ratio)*math.Pow(math.Sin(math.Pi/2*(t-at)/attack), 2)
		}
		return g
	}
}

func accent(at, sigma, db float64) func(t float64) float64 {
	gain := math.Pow(10, db/20)
	return func(t float64) float64 {
		return 1 + (gain-1)*math.Exp(-math.Pow((t-at)/sigma, 2))
	}
}

func combine(fs ...func(t float64) float64) func(t float64) float64 {
	return func(t float64) float64 {
		g := 1.0
		for _, f := range fs {
			g *= f(t)
		}
		return g
	}
}

func centsShift(cents float64) float64 { return math.Pow(2, cents/1200) }

func analyzeClip(t *testing.T, r request) result {
	t.Helper()
	out, err := run(r)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return out
}

func clipRequest(samples []int16) request {
	return request{wave(samples, 8000), 440, 80, 900, .74, 20}
}

// TestLongNoteWithVibratoAndSwellStaysOne 核对“连续有声、音高周期摆动、中间平滑加重”的长音
// 仍然是一条音符：不因颤音包络起伏或一次加重而生成切点。
func TestLongNoteWithVibratoAndSwellStaysOne(t *testing.T) {
	for _, sw := range []struct {
		vib, db float64
	}{
		{0.015, 9},
		{0.03, 12},
		{0, 12},
	} {
		samples := synthesize(8000, 1.7, segment{0.1, 1.6, 440, sw.vib, 5.5, combine(fade(0.1, 1.6, .03, .03), accent(.85, .08, sw.db))})
		out := analyzeClip(t, clipRequest(samples))
		if len(out.Notes) != 1 {
			t.Fatalf("vibrato %.0f%% accent %.0fdB: got %d notes %+v", sw.vib*100, sw.db, len(out.Notes), out.Notes)
		}
		if out.Notes[0].Label != "A4" {
			t.Fatalf("label: %+v", out.Notes[0])
		}
		for _, cut := range out.Cuts {
			if cut.Applied {
				t.Fatalf("vibrato %.0f%% accent %.0fdB: long note was split at %.3f (%+v)", sw.vib*100, sw.db, cut.Time, out.Notes)
			}
		}
	}
}

// TestRearticulationSplitsSameNote 核对两次实际重新起音、交界处仍有持续周期且没有掉进
// 静音门限的录音：应分成两个同名音符，切点恰好在第二次起音处。
func TestRearticulationSplitsSameNote(t *testing.T) {
	for _, tc := range []struct {
		name          string
		dipDB         float64
		releaseAttack float64
		pitch         float64
	}{
		{"A4 6dB 40ms", 6, .02, 440},
		{"A4 12dB 20ms", 12, .01, 440},
		{"A2 6dB 50ms", 6, .025, 110},
		{"A5 5dB 30ms", 5, .015, 880},
	} {
		ratio := math.Pow(10, -tc.dipDB/20)
		samples := synthesize(8000, 3.0, segment{1.9, 2.9, tc.pitch, .003, 5.5, combine(fade(1.9, 2.9, .03, .03), bowChange(2.4, tc.releaseAttack, tc.releaseAttack, ratio))})
		out := analyzeClip(t, clipRequest(samples))
		if len(out.Notes) != 2 {
			t.Fatalf("%s: got %d notes %+v cuts %+v", tc.name, len(out.Notes), out.Notes, out.Cuts)
		}
		a, b := out.Notes[0], out.Notes[1]
		if a.Label != b.Label {
			t.Fatalf("%s: labels %s / %s", tc.name, a.Label, b.Label)
		}
		if math.Abs(a.End-b.Start) > 1e-9 {
			t.Fatalf("%s: notes do not share the cut boundary: %+v", tc.name, out.Notes)
		}
		if len(out.Cuts) != 1 || !out.Cuts[0].Applied {
			t.Fatalf("%s: cut not reported as applied: %+v", tc.name, out.Cuts)
		}
		if math.Abs(out.Cuts[0].Time-2.4) > .02 {
			t.Fatalf("%s: cut at %.3f, want near 2.400", tc.name, out.Cuts[0].Time)
		}
		if b.Start <= 2.37 || b.Start >= 2.45 {
			t.Fatalf("%s: second note starts at %.3f, outside attack region", tc.name, b.Start)
		}
	}
}

// TestSecondAttackNotPulledBackToHalfFrame 核对第二次音符的开头就是切点本身，
// 不因半帧格吸附回第一次的帧边界。
func TestSecondAttackNotPulledBackToHalfFrame(t *testing.T) {
	samples := synthesize(8000, 3.0, segment{1.9, 2.9, 440, .003, 5.5, combine(fade(1.9, 2.9, .03, .03), bowChange(2.403, .015, .015, .5))})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 2 || len(out.Cuts) != 1 {
		t.Fatalf("notes %+v cuts %+v", out.Notes, out.Cuts)
	}
	cut := out.Cuts[0].Time
	if out.Notes[0].End != cut || out.Notes[1].Start != cut {
		t.Fatalf("notes not bounded by cut %.4f: %+v", cut, out.Notes)
	}
	// 去重后的帧边界只可能在 0.024+0.02k 上；切点不应被吸到那里。
	snapped := math.Abs(math.Round((cut-0.024)/0.02)*0.02+0.024-cut) < 1e-6
	if snapped {
		t.Fatalf("cut %.4f snapped to frame half grid", cut)
	}
	// 第二次的起点必须晚于第一次最后一个稳定帧，且在其后不足一个帧间隔。
	firstLast := 0.0
	for _, f := range out.Frames {
		if f.Time < cut {
			firstLast = f.Time
		}
	}
	if cut <= firstLast {
		t.Fatalf("second start %.4f not after first note's last frame %.4f", cut, firstLast)
	}
	if cut-firstLast > .05 {
		t.Fatalf("second start %.4f too far from first note frame %.4f", cut, firstLast)
	}
}

// TestSplitNotesScoreOwnStableFrames 核对分开的两音各自只用自己的稳定帧算音分：
// 跨切点窗里的帧既不给第一次也不给第二次。
func TestSplitNotesScoreOwnStableFrames(t *testing.T) {
	// 第一段 +25 音分，第二段 -25 音分，音名仍是 A4，交界处换弓。
	first := 440 * centsShift(25)
	second := 440 * centsShift(-25)
	samples := synthesize(8000, 3.0, segment{1.9, 2.4, first, .001, 5, fade(1.9, 2.4, .03, .02)}, segment{2.4, 2.9, second, .001, 5, fade(2.4, 2.9, .02, .03)})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 2 {
		t.Fatalf("notes %+v cuts %+v", out.Notes, out.Cuts)
	}
	if out.Notes[0].Bias < 17 || out.Notes[0].Bias > 33 {
		t.Fatalf("first note bias %.2f, want near +25", out.Notes[0].Bias)
	}
	if out.Notes[1].Bias < -33 || out.Notes[1].Bias > -17 {
		t.Fatalf("second note bias %.2f, want near -25", out.Notes[1].Bias)
	}
	// 每侧帧数之和应等于连续段帧数减去跨切点的帧，不能重复计。
	cut := out.Cuts[0].Time
	total, straddle := 0, 0
	for _, f := range out.Frames {
		if f.Time < 1.85 || f.Time > 2.95 || f.MIDINote == nil {
			continue
		}
		total++
		if math.Abs(f.Time-cut) < windowHalf {
			straddle++
		}
	}
	if straddle == 0 {
		t.Fatal("expected at least one frame window straddling the cut")
	}
	if out.Notes[0].Frames+out.Notes[1].Frames != total-straddle {
		t.Fatalf("graduated frames %d + %d, want %d (total %d, straddling %d)", out.Notes[0].Frames, out.Notes[1].Frames, total-straddle, total, straddle)
	}
}

// TestWeakCutEvidenceKeepsOneNoteAndReportsCandidate 核对证据不足时不分段，
// 但仍返回可取听的候选位置；改名音边界不算同名内切点。
func TestWeakCutEvidenceKeepsOneNoteAndReportsCandidate(t *testing.T) {
	ratio := math.Pow(10, -2.5/20) // 略高于候选门限，低于分段门限
	samples := synthesize(8000, 3.0, segment{1.9, 2.9, 440, .003, 5.5, combine(fade(1.9, 2.9, .03, .03), bowChange(2.4, .02, .02, ratio))})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 1 {
		t.Fatalf("weak dip split the note: %+v", out.Notes)
	}
	if len(out.Cuts) != 1 || out.Cuts[0].Applied {
		t.Fatalf("weak dip should stay a listening candidate: %+v", out.Cuts)
	}
	if math.Abs(out.Cuts[0].Time-2.4) > .03 {
		t.Fatalf("candidate at %.3f", out.Cuts[0].Time)
	}
}

func TestCutTooCloseToEdgeIsNotApplied(t *testing.T) {
	ratio := math.Pow(10, -8.0/20)
	// 换弓后约 20 ms 就换到下一个音名：A4 一侧在切点之后没有完整落在外面的稳定帧，
	// 无法独立评分，应撤销分段；切点本身仍在候选里供核听。
	samples := synthesize(8000, 3.0,
		segment{1.9, 2.86, 440, .003, 5.5, combine(fade(1.9, 2.86, .03, .001), bowChange(2.84, .01, .01, ratio))},
		segment{2.86, 3.0, 392, .003, 5.5, fade(2.86, 3.0, .001, .03)},
	)
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("short A4 tail should not become its own note: %+v", out.Notes)
	}
	if len(out.Cuts) == 0 || out.Cuts[0].Applied {
		t.Fatalf("edge cut should remain an unapplied candidate: %+v", out.Cuts)
	}
}

func TestPitchChangeBoundaryIsNotReportedAsCut(t *testing.T) {
	samples := synthesize(8000, 2.6, segment{0.1, 1.6, 440, .005, 5, fade(0.1, 1.6, .03, .02)}, segment{1.6, 2.6, 392, .005, 5, fade(1.6, 2.6, .02, .03)})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("notes %+v", out.Notes)
	}
	for _, cut := range out.Cuts {
		if cut.Applied {
			t.Fatalf("pitch-change boundary treated as same-note cut: %+v", cut)
		}
	}
}

// TestLegatoPortamentoNotSplit 核对平滑滑音或渐强没有回落，不生成切点。
func TestLegatoPortamentoNotSplit(t *testing.T) {
	samples := synthesize(8000, 2.6, segment{0.1, 1.6, 440, .005, 5, fade(0.1, 1.6, .03, .02)}, segment{1.6, 2.6, 392, .005, 5, fade(1.6, 2.6, .02, .03)})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Cuts) != 0 {
		t.Fatalf("legato produced cuts: %+v", out.Cuts)
	}
	fmt.Println("ok")
}

// TestTremoloLongNoteStaysOne 核对周期性音量摆动（揉弦或气声）不会在长音中间
// 留下一串切点：即便是 6 dB、7 Hz 的幅度调制也只算一条音符。
func TestTremoloLongNoteStaysOne(t *testing.T) {
	for _, tc := range []struct{ db, hz float64 }{
		{3, 5.5},
		{6, 4},
		{6, 7},
	} {
		gain := (math.Pow(10, tc.db/20) - 1) / 2
		samples := synthesize(8000, 1.8, segment{0.1, 1.7, 440, .01, 5.5, combine(fade(0.1, 1.7, .03, .03), func(t float64) float64 {
			return 1 + gain*math.Cos(2*math.Pi*tc.hz*t)
		})})
		out := analyzeClip(t, clipRequest(samples))
		if len(out.Notes) != 1 {
			t.Fatalf("%.0fdB @%.1fHz tremolo: got %d notes %+v", tc.db, tc.hz, len(out.Notes), out.Notes)
		}
		for _, cut := range out.Cuts {
			if cut.Applied {
				t.Fatalf("%.0fdB @%.1fHz tremolo produced a cut at %.3f", tc.db, tc.hz, cut.Time)
			}
		}
	}
}

// TestThreeArticulations 核对连续三次重新起音得到三个同名音符和两个切点。
func TestThreeArticulations(t *testing.T) {
	samples := synthesize(8000, 3.0, segment{1.0, 2.8, 440, .003, 5.5, combine(fade(1.0, 2.8, .03, .03),
		bowChange(1.6, .015, .015, .4),
		bowChange(2.2, .015, .015, .4),
	)})
	out := analyzeClip(t, clipRequest(samples))
	if len(out.Notes) != 3 || len(out.Cuts) != 2 {
		t.Fatalf("notes %+v cuts %+v", out.Notes, out.Cuts)
	}
	for i, want := range []float64{1.6, 2.2} {
		if !out.Cuts[i].Applied || math.Abs(out.Cuts[i].Time-want) > .02 {
			t.Fatalf("cut %d = %+v, want near %.2f", i, out.Cuts[i], want)
		}
		if out.Notes[i].End != out.Cuts[i].Time || out.Notes[i+1].Start != out.Cuts[i].Time {
			t.Fatalf("notes not bounded by cut %d: %+v", i, out.Notes)
		}
	}
}
