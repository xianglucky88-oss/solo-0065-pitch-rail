package workbench

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestBendReviewProofAcceptance 用题目规定的 8 kHz 单声道 PCM16 校样验收
// 推弦复核模式：三个位置 ±8 ms、最高偏移 200 ±20 音分、首次 G4 稳定统计 ±8 音分，
// 并保留一次推弦、一个独立短 A4 与末尾重起 G4。常规帧间隔取 40 ms。
func TestBendReviewProofAcceptance(t *testing.T) {
	req := bendProofRequest()
	if req.HopMS != 40 {
		t.Fatalf("校样请求应使用 40 ms 常规帧间隔，实际 %d", req.HopMS)
	}
	out, err := run(req)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Review == nil {
		t.Fatal("结果缺少 review 复核报告")
	}
	rev := out.Review
	if rev.Rate != 8000 || math.Abs(rev.Duration-.518) > 1e-9 {
		t.Fatalf("复核时间轴 rate=%d duration=%.3f", rev.Rate, rev.Duration)
	}
	if len(rev.Frames) == 0 {
		t.Fatal("复核细帧为空")
	}
	if len(out.Frames) == 0 {
		t.Fatal("常规音高图帧不应为空（常规模式照常运行）")
	}

	if len(rev.Bends) != 1 {
		t.Fatalf("推弦数量 = %d，期望 1：%+v", len(rev.Bends), rev.Bends)
	}
	b := rev.Bends[0]
	bendCheckMS(t, "推弦起点", b.Start, .180, .008)
	bendCheckMS(t, "最高点", b.Peak, .200, .008)
	bendCheckMS(t, "回到原音", b.End, .236, .008)
	if math.Abs(b.MaxOffsetCents-200) > 20 {
		t.Fatalf("最高偏移 %.1f 音分，不在 200±20 内", b.MaxOffsetCents)
	}
	if math.Abs(b.StableBiasCents) > 8 {
		t.Fatalf("推弦前 G4 稳定音准 %+.2f 音分，超出目标 ±8", b.StableBiasCents)
	}
	if b.BaseLabel != "G4" || b.BaseMIDI != 67 {
		t.Fatalf("推弦基音 = %s(midi %d)，期望 G4/67", b.BaseLabel, b.BaseMIDI)
	}
	if b.PeakLabel != "A4" || b.PeakMIDI != 69 {
		t.Fatalf("最高点音名 = %s(midi %d)，期望 A4/69", b.PeakLabel, b.PeakMIDI)
	}
	if b.ListenStart != b.Start || b.ListenEnd != b.End {
		t.Fatalf("复听区间应等于起/回位置：%.3f–%.3f vs %.3f–%.3f",
			b.ListenStart, b.ListenEnd, b.Start, b.End)
	}
	if math.Abs(b.UpMS-20) > 8 || math.Abs(b.DownMS-36) > 8 {
		t.Fatalf("推/回时长 %.1f/%.1f ms 偏离 20/36", b.UpMS, b.DownMS)
	}

	// 三个能量发声段：G4 推弦宿主、独立短 A4、末尾重起 G4。
	if len(rev.Events) != 3 {
		t.Fatalf("发声段数量 = %d，期望 3：%+v", len(rev.Events), rev.Events)
	}
	var host, a4, reattack *ReviewEvent
	for i := range rev.Events {
		ev := &rev.Events[i]
		switch ev.Role {
		case "bend-host":
			host = ev
		case "short-note":
			a4 = ev
		case "reattack":
			reattack = ev
		default:
			t.Errorf("事件 %s 角色未知 %q", ev.ID, ev.Role)
		}
	}
	if host == nil || a4 == nil || reattack == nil {
		t.Fatalf("缺少角色段：host=%v a4=%v reattack=%v", host != nil, a4 != nil, reattack != nil)
	}
	if host.Label != "G4" || len(host.BendIDs) != 1 || host.BendIDs[0] != b.ID {
		t.Fatalf("推弦宿主段异常：%+v", host)
	}
	if math.Abs(host.BiasCents) > 8 {
		t.Fatalf("第一次持续 G4（排除弯音）稳定统计 %+.2f 超出 ±8", host.BiasCents)
	}
	bendCheckMS(t, "宿主 G4 起点", host.Start, 0, .004)
	bendCheckMS(t, "宿主 G4 终点", host.End, .350, .008)

	if a4.Label != "A4" || a4.MIDI != 69 {
		t.Fatalf("短音 = %s，期望独立 A4", a4.Label)
	}
	bendCheckMS(t, "短 A4 起点", a4.Start, .362, .008)
	bendCheckMS(t, "短 A4 终点", a4.End, .386, .008)
	if math.Abs(a4.BiasCents) > 8 {
		t.Fatalf("短 A4 音准 %+.2f 异常", a4.BiasCents)
	}
	if a4.PlayStart != a4.Start || a4.PlayEnd != a4.End {
		t.Fatal("短 A4 复听区间必须就是它自己的原声区间两端")
	}

	if reattack.Label != "G4" || reattack.MIDI != 67 {
		t.Fatalf("末尾重起音 = %s，期望 G4", reattack.Label)
	}
	bendCheckMS(t, "末尾 G4 起点", reattack.Start, .398, .008)
	bendCheckMS(t, "末尾 G4 终点", reattack.End, .518, .008)
	if math.Abs(reattack.BiasCents) > 8 {
		t.Fatalf("末尾 G4 音准 %+.2f 异常", reattack.BiasCents)
	}

	if rev.Summary.BendCount != 1 || rev.Summary.EventCount != 3 ||
		rev.Summary.ShortNoteCount != 1 || rev.Summary.ReattackCount != 1 {
		t.Fatalf("summary 异常：%+v", rev.Summary)
	}
}

// TestBendReviewProofHarmonic 用带谐波的同规格校样再验一次，确认算法不依赖
// 纯正弦这一最理想合成。
func TestBendReviewProofHarmonic(t *testing.T) {
	req := bendProofRequest()
	req.WAV = wave(bendHarmonicProofSamples(), bendProofRate)
	rep, err := reviewForRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Bends) != 1 {
		t.Fatalf("谐波校样推弦数 = %d", len(rep.Bends))
	}
	b := rep.Bends[0]
	bendCheckMS(t, "谐波-起点", b.Start, .180, .008)
	bendCheckMS(t, "谐波-最高点", b.Peak, .200, .008)
	bendCheckMS(t, "谐波-回到", b.End, .236, .008)
	if math.Abs(b.MaxOffsetCents-200) > 20 {
		t.Fatalf("谐波校样最高偏移 %.1f", b.MaxOffsetCents)
	}
	if math.Abs(b.StableBiasCents) > 8 {
		t.Fatalf("谐波校样稳定音准 %+.2f", b.StableBiasCents)
	}
	if len(rep.Events) != 3 {
		t.Fatalf("谐波校样事件数 = %d", len(rep.Events))
	}
}

// TestBendReviewHTTPContract 验证 /api/run 内嵌 review、/api/bend-review
// 独立端点与 /api/bend-proof 校样入口都可用且数值满足验收。
func TestBendReviewHTTPContract(t *testing.T) {
	handler := Handler()
	proof := bendProofRequest()
	body, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("/api/run: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var runOut struct {
		Frames []Frame       `json:"frames"`
		Review *ReviewReport `json:"review"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runOut); err != nil {
		t.Fatal(err)
	}
	if runOut.Review == nil || len(runOut.Review.Bends) != 1 {
		t.Fatalf("/api/run 未返回一次推弦复核：%+v", runOut.Review)
	}
	bendAssertTolerances(t, runOut.Review.Bends[0])

	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/bend-review", bytes.NewReader(body)))
	if rec2.Code != 200 {
		t.Fatalf("/api/bend-review: HTTP %d %s", rec2.Code, rec2.Body.String())
	}
	var report ReviewReport
	if err := json.Unmarshal(rec2.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Bends) != 1 || len(report.Events) != 3 {
		t.Fatalf("/api/bend-review 结果异常 bends=%d events=%d", len(report.Bends), len(report.Events))
	}
	bendAssertTolerances(t, report.Bends[0])

	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/api/bend-proof", nil))
	if rec3.Code != 200 || rec3.Body.Len() == 0 {
		t.Fatalf("/api/bend-proof: HTTP %d", rec3.Code)
	}
	var proofReq request
	if err := json.Unmarshal(rec3.Body.Bytes(), &proofReq); err != nil {
		t.Fatal(err)
	}
	if len(proofReq.WAV) < 44 || proofReq.HopMS != 40 || !proofReq.BendReview {
		t.Fatalf("校样请求异常：wav=%d hop=%d review=%v", len(proofReq.WAV), proofReq.HopMS, proofReq.BendReview)
	}
}

// TestBendReviewSilenceAndPlainNotes 确保纯静音与普通分段音不会误报推弦。
func TestBendReviewSilenceAndPlainNotes(t *testing.T) {
	req := bendProofRequest()
	req.WAV = wave(make([]int16, bendProofRate*2), bendProofRate)
	rep, err := reviewForRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Bends) != 0 || len(rep.Events) != 0 {
		t.Fatalf("静音不应产生事件/推弦：%+v %+v", rep.Events, rep.Bends)
	}

	// 两个平直长音（中间有静音间隔，无弯音），应得到两个事件、零推弦。
	plain := make([]int16, bendProofRate*2)
	phase := 0.0
	for i := range plain {
		t := float64(i) / bendProofRate
		f := 0.0
		switch {
		case t < .9:
			f = 440.0
		case t >= 1.0:
			f = 392.0
		}
		if f == 0 {
			continue
		}
		phase += 2 * math.Pi * f / bendProofRate
		plain[i] = int16(11000 * math.Sin(phase))
	}
	req.WAV = wave(plain, bendProofRate)
	rep, err = reviewForRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Bends) != 0 {
		t.Fatalf("平直音不应检出推弦：%+v", rep.Bends)
	}
	if len(rep.Events) != 2 {
		t.Fatalf("平直两音应切为 2 个事件，实际 %d：%+v", len(rep.Events), rep.Events)
	}
}

func bendAssertTolerances(t *testing.T, b BendReview) {
	t.Helper()
	bendCheckMS(t, "HTTP-起点", b.Start, .180, .008)
	bendCheckMS(t, "HTTP-最高点", b.Peak, .200, .008)
	bendCheckMS(t, "HTTP-回到", b.End, .236, .008)
	if math.Abs(b.MaxOffsetCents-200) > 20 {
		t.Fatalf("最高偏移 %.1f 超出 200±20", b.MaxOffsetCents)
	}
}

func bendCheckMS(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.3f s（%.1f ms），期望 %.3f ± %.3f（%.0f ms）",
			name, got, got*1000, want, tol, tol*1000)
	}
}

// bendHarmonicProofSamples 合成带 2/3 次谐波的同规格校样（相位连续）。
func bendHarmonicProofSamples() []int16 {
	const rate = 8000
	type seg struct {
		t0, t1 float64
		kind   string
	}
	segs := []seg{{0, .180, "g4"}, {.180, .200, "up"}, {.200, .236, "down"}, {.236, .350, "g4"}, {.362, .386, "a4"}, {.398, .518, "g4"}}
	total := int(math.Round(.518 * rate))
	out := make([]int16, total)
	phase := 0.0
	for i := 0; i < total; i++ {
		t := float64(i) / rate
		cents, active := 0.0, false
		for _, s := range segs {
			if t >= s.t0 && t < s.t1 {
				active = true
				switch s.kind {
				case "g4":
					cents = 0
				case "a4":
					cents = 1200 * math.Log2(440.0/392.0)
				case "up":
					cents = 200 * (t - s.t0) / (s.t1 - s.t0)
				case "down":
					cents = 200 * (1 - (t-s.t0)/(s.t1-s.t0))
				}
				break
			}
		}
		if !active {
			continue
		}
		f := 392.0 * math.Pow(2, cents/1200)
		phase += 2 * math.Pi * f / rate
		v := math.Sin(phase) + .26*math.Sin(2*phase) + .12*math.Sin(3*phase)
		out[i] = int16(11000 * v)
	}
	return out
}
