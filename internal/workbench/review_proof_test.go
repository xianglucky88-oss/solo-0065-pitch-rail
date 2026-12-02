package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 本文件是“单声部复核模式”的单声道校样验收，口径与任务书一致：
// A4=440 Hz、基频搜索 180–700 Hz、帧间隔 20 ms；
// 主校样 + 三组对照全部由 proof.go 按规格合成。

func rvAcceptProofResult(t *testing.T, id string) (result, ProofInfo) {
	t.Helper()
	req, info, err := ProofRequest(id)
	if err != nil {
		t.Fatalf("ProofRequest(%s): %v", id, err)
	}
	out, err := run(req)
	if err != nil {
		t.Fatalf("run proof %s: %v", id, err)
	}
	if out.Review == nil {
		t.Fatalf("%s: missing review report", id)
	}
	return out, info
}

func rvAcceptSegs(rv *ReviewReport, status string) []ReviewSegment {
	out := []ReviewSegment{}
	for _, s := range rv.Segments {
		if s.Status == status {
			out = append(out, s)
		}
	}
	return out
}

func rvAcceptMarker(info ProofInfo, name string) ProofMarker {
	for _, m := range info.Markers {
		if m.Name == name {
			return m
		}
	}
	return ProofMarker{}
}

func rvAcceptNear(t *testing.T, got, want, tol float64, what string) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.3f，期望 %.3f ± %.3f", what, got, want, tol)
	}
}

// rvAcceptGoertzelPower 返回 [t0,t1] 秒内 f Hz 成分的归一化功率（用于确认校样本身可辨）。
func rvAcceptGoertzelPower(samples []float64, rate int, f, t0, t1 float64) float64 {
	i0 := int(math.Round(t0 * float64(rate)))
	i1 := int(math.Round(t1 * float64(rate)))
	if i0 < 0 {
		i0 = 0
	}
	if i1 > len(samples) {
		i1 = len(samples)
	}
	if i1 <= i0 {
		return 0
	}
	k := int(math.Round(f * float64(i1-i0) / float64(rate)))
	w := 2 * math.Pi * float64(k) / float64(i1-i0)
	coeff := 2 * math.Cos(w)
	s0, s1, s2 := 0.0, 0.0, 0.0
	for i := i0; i < i1; i++ {
		s0 = samples[i] + coeff*s1 - s2
		s2 = s1
		s1 = s0
	}
	power := s1*s1 + s2*s2 - coeff*s1*s2
	return power / float64(i1-i0)
}

func rvAcceptDecodeMono(t *testing.T, wav []byte) ([]float64, int) {
	t.Helper()
	c, err := chunks(wav)
	if err != nil {
		t.Fatal(err)
	}
	f, err := format(c)
	if err != nil {
		t.Fatal(err)
	}
	return mono(c.data, f), f.rate
}

// TestMainProofDualVoice 验收主校样：
// 前/后稳定单唱报 A4 与音分；伴唱整段确认双声并退出评分；
// 两侧是不同单唱段；双声区间与伴唱进出误差 ≤50 ms；双声段可点听。
func TestTask319b68_MainProofDualVoice(t *testing.T) {
	out, info := rvAcceptProofResult(t, "main")
	rv := out.Review
	backing := rvAcceptMarker(info, "backing")
	if backing.Start != 0.70 || backing.End != 2.00 {
		t.Fatalf("主校样伴唱基准区间被改动: %+v", backing)
	}

	duals := rvAcceptSegs(rv, reviewDual)
	if len(duals) != 1 {
		t.Fatalf("期望恰好 1 个已确认双声段，实际 %d: %+v", len(duals), rv.Segments)
	}
	dual := duals[0]
	if !dual.Audition {
		t.Fatal("双声段必须标记为可点听 audition=true")
	}
	rvAcceptNear(t, dual.Start, backing.Start, 0.05, "双声段起点 vs 伴唱进入")
	rvAcceptNear(t, dual.End, backing.End, 0.05, "双声段终点 vs 伴唱退出")

	// 两个声部都被识别：440(A4) 与 523(C5)，且两组分音始终可辨（候选证据覆盖整段）。
	if len(dual.Voices) != 2 {
		t.Fatalf("双声段应含 2 个声部，实际 %+v", dual.Voices)
	}
	voiceHz := map[string]float64{}
	for _, v := range dual.Voices {
		voiceHz[v.Label] = v.Hz
	}
	a4, ok := voiceHz["A4"]
	if !ok || math.Abs(a4-440) > 4 {
		t.Fatalf("双声段应识别 440 Hz 的 A4 声部，实际 %+v", dual.Voices)
	}
	c5, ok := voiceHz["C5"]
	if !ok || math.Abs(c5-523) > 5 {
		t.Fatalf("双声段应识别 523 Hz 的 C5 伴唱声部，实际 %+v", dual.Voices)
	}

	solos := rvAcceptSegs(rv, reviewSolo)
	if len(solos) != 2 {
		t.Fatalf("期望伴唱两侧各 1 个可信单唱段（共 2 个），实际 %d: %+v", len(solos), rv.Segments)
	}
	if solos[0].Label != "A4" || solos[1].Label != "A4" {
		t.Fatalf("两侧单唱都应报 A4，实际 %s / %s", solos[0].Label, solos[1].Label)
	}
	if !(solos[0].End <= dual.Start+0.02 && solos[0].Start < backing.Start) {
		t.Fatalf("进入前单唱段位置错误: %+v vs dual %+v", solos[0], dual)
	}
	if !(solos[1].Start >= dual.End-0.02 && solos[1].End > backing.End) {
		t.Fatalf("退出后单唱段位置错误: %+v vs dual %+v", solos[1], dual)
	}
	for i, s := range solos {
		if s.Bias == nil || s.Spread == nil {
			t.Fatalf("单唱段 %d 缺少音分统计", i)
		}
		if math.Abs(*s.Bias) > 12 {
			t.Fatalf("A4 单唱段 %d 平均音分偏差过大: %.2f", i, *s.Bias)
		}
		if *s.Spread > 6 {
			t.Fatalf("A4 单唱段 %d 音分标准差过大: %.2f", i, *s.Spread)
		}
	}

	// SoloNotes 必须是两个独立 A4 段，且只含可信单唱帧。
	if len(rv.SoloNotes) != 2 || rv.SoloNotes[0].Label != "A4" || rv.SoloNotes[1].Label != "A4" {
		t.Fatalf("SoloNotes 应为两段 A4，实际 %+v", rv.SoloNotes)
	}
	if rv.SoloNotes[0].End >= rv.SoloNotes[1].Start {
		t.Fatalf("两侧单唱段不得合并: %+v", rv.SoloNotes)
	}

	// 双声整段的帧不得携带单声音分；稳定单唱帧必须带 A4 音分。
	dualFrames, soloScored := 0, 0
	for _, f := range rv.Frames {
		switch f.Status {
		case reviewDual:
			dualFrames++
			if f.Cents != nil || f.Hz != nil || f.MIDINote != nil {
				t.Fatalf("双声帧 t=%.3f 不得显示单声音分: %+v", f.Time, f)
			}
		case reviewSolo:
			soloScored++
			if f.Cents == nil || f.MIDINote == nil || *f.MIDINote != 69 {
				t.Fatalf("可信单唱帧 t=%.3f 应报 A4 音分: %+v", f.Time, f)
			}
			if math.Abs(*f.Cents) > 25 {
				t.Fatalf("稳定 A4 帧 t=%.3f 音分异常: %.1f", f.Time, *f.Cents)
			}
		}
	}
	if dualFrames != dual.Frames || soloScored != solos[0].Frames+solos[1].Frames {
		t.Fatalf("帧计数不一致 dual=%d/%d solo=%d/%d", dualFrames, dual.Frames, soloScored, solos[0].Frames+solos[1].Frames)
	}

	// 评分 CSV 只含可信单唱帧（73 = 35+38），且全部是 A4。
	lines := bytes.Split(bytes.TrimSpace(rv.CSV), []byte("\n"))
	if len(lines) != soloScored+1 {
		t.Fatalf("复核 CSV 应有表头 + %d 行单唱帧，实际 %d 行", soloScored, len(lines))
	}
	for _, ln := range lines[1:] {
		cols := bytes.Split(ln, []byte(","))
		if len(cols) < 5 || string(cols[2]) != "A4" {
			t.Fatalf("CSV 行不是 A4 单唱: %q", ln)
		}
	}

	// 校样本身在伴唱区间确实可辨出 523/1046，且两组分音在交换后仍在。
	req, _, _ := ProofRequest("main")
	audio, rate := rvAcceptDecodeMono(t, req.WAV)
	p523In := rvAcceptGoertzelPower(audio, rate, 523, 0.8, 1.2)
	p523Out := rvAcceptGoertzelPower(audio, rate, 523, 2.1, 2.6)
	p523Before := rvAcceptGoertzelPower(audio, rate, 523, 0.1, 0.6)
	if p523In < 1e-4 || p523In <= p523Before*3 {
		t.Fatalf("伴唱区间 523 Hz 不可辨: in=%.3e before=%.3e", p523In, p523Before)
	}
	if p523Out > p523Before*3 {
		t.Fatalf("伴唱退出后不应再有 523: after=%.3e before=%.3e", p523Out, p523Before)
	}
	// 强弱交换后（1.5–1.9 s）两组分音仍可辨：440/880/1320 与 523/1046 都有能量。
	for _, f := range []float64{440, 880, 1320, 523, 1046} {
		p := rvAcceptGoertzelPower(audio, rate, f, 1.5, 1.9)
		if p < 1e-4 {
			t.Fatalf("强弱交换段分音 %.0f Hz 不可辨 (power=%.3e)", f, p)
		}
	}
}

// TestControlStrengthOnly 对照一：全程只有 440 及其强分音，
// 强弱变化不得制造双声/待核，稳定段全部按 A4 单唱计分。
func TestTask319b68_ControlStrengthOnly(t *testing.T) {
	out, info := rvAcceptProofResult(t, "control-strength")
	rv := out.Review
	if len(rvAcceptSegs(rv, reviewDual)) != 0 || len(rvAcceptSegs(rv, reviewShadow)) != 0 {
		t.Fatalf("纯单唱强弱变化不应产生双声/待核段: %+v", rv.Segments)
	}
	solos := rvAcceptSegs(rv, reviewSolo)
	if len(solos) != 1 || solos[0].Label != "A4" {
		t.Fatalf("应只有 1 个 A4 单唱段，实际 %+v", rv.Segments)
	}
	if *solos[0].Bias > 5 || math.Abs(*solos[0].Bias) > 5 {
		t.Fatalf("强弱变化后 A4 偏差异常: %.2f", *solos[0].Bias)
	}
	change := rvAcceptMarker(info, "strength-change")
	for _, f := range rv.Frames {
		if f.Time >= change.Start-0.05 && f.Time <= change.End+0.1 {
			if f.Status != reviewSolo || f.Cents == nil || math.Abs(*f.Cents) > 20 {
				t.Fatalf("强弱变化区帧 t=%.3f 应仍为可信 A4 单唱: %+v", f.Time, f)
			}
		}
	}
	if rv.Summary.SoloFrames != rv.FrameCount {
		t.Fatalf("所有帧都应是可信单唱: %+v", rv.Summary)
	}
}

// TestControlBlip20ms 对照二：20 ms 可辨混入只能在附近标待核，
// 不得确认双声；前后稳定单唱照常计 A4 音分。
func TestTask319b68_ControlBlip20ms(t *testing.T) {
	out, info := rvAcceptProofResult(t, "control-blip")
	rv := out.Review
	blip := rvAcceptMarker(info, "blip")
	if blip.Start != 1.30 || blip.End != 1.32 {
		t.Fatalf("20ms 混入基准区间被改动: %+v", blip)
	}
	if len(rvAcceptSegs(rv, reviewDual)) != 0 {
		t.Fatalf("20 ms 混入不得确认双声: %+v", rv.Segments)
	}
	reviews := rvAcceptSegs(rv, reviewShadow)
	if len(reviews) != 1 {
		t.Fatalf("应只有 1 个待核段，实际 %+v", rv.Segments)
	}
	rvSeg := reviews[0]
	if rvSeg.End-rvSeg.Start > 0.25 {
		t.Fatalf("待核区应只在混入附近（跨度 ≤0.25s），实际 [%.3f,%.3f]", rvSeg.Start, rvSeg.End)
	}
	if rvSeg.Start > blip.Start+0.12 || rvSeg.End < blip.End-0.12 {
		t.Fatalf("待核区 [%.3f,%.3f] 未覆盖 20ms 混入 [%v,%v] 附近", rvSeg.Start, rvSeg.End, blip.Start, blip.End)
	}
	solos := rvAcceptSegs(rv, reviewSolo)
	if len(solos) != 2 || solos[0].Label != "A4" || solos[1].Label != "A4" {
		t.Fatalf("混入前后应保留两个 A4 单唱段: %+v", rv.Segments)
	}
	if !(solos[0].End <= rvSeg.Start+0.02 && solos[1].Start >= rvSeg.End-0.02) {
		t.Fatalf("前后单唱段与待核段邻接关系错误: solo=%+v review=%+v", solos, rvSeg)
	}
	for _, s := range solos {
		if math.Abs(*s.Bias) > 5 {
			t.Fatalf("前后 A4 单唱音分偏差异常: %.2f", *s.Bias)
		}
	}
	for _, f := range rv.Frames {
		if f.Status == reviewShadow && f.Cents != nil {
			t.Fatalf("待核帧 t=%.3f 不得带单声音分", f.Time)
		}
		if (f.Time < 1.2 || f.Time > 1.42) && f.Status != reviewSolo {
			t.Fatalf("混入附近之外的稳定帧 t=%.3f 应照常计分，状态=%s", f.Time, f.Status)
		}
	}
	// 校样里 20 ms 混入确实可辨：混入窗口 523 能量显著高于前后。
	req, _, _ := ProofRequest("control-blip")
	audio, rate := rvAcceptDecodeMono(t, req.WAV)
	pBlip := rvAcceptGoertzelPower(audio, rate, 523, 1.295, 1.325)
	pNear := rvAcceptGoertzelPower(audio, rate, 523, 1.0, 1.2)
	if pBlip < 1e-4 || pBlip <= pNear*4 {
		t.Fatalf("20 ms 混入声不可辨: blip=%.3e near=%.3e", pBlip, pNear)
	}
}

// TestControlTimbreAmbiguity 对照三：中段 440/660/880/1320 随整体音色变化出现，
// 660 无独立进出，不能分一声/两声 → 中段整段待核；前后 A4 单唱照常计分。
func TestTask319b68_ControlTimbreAmbiguity(t *testing.T) {
	out, info := rvAcceptProofResult(t, "control-timbre")
	rv := out.Review
	mid := rvAcceptMarker(info, "timbre-middle")
	if len(rvAcceptSegs(rv, reviewDual)) != 0 {
		t.Fatalf("音色歧义中段不得确认双声: %+v", rv.Segments)
	}
	reviews := rvAcceptSegs(rv, reviewShadow)
	if len(reviews) != 1 {
		t.Fatalf("中段应恰好 1 个待核段，实际 %+v", rv.Segments)
	}
	rs := reviews[0]
	rvAcceptNear(t, rs.Start, mid.Start, 0.05, "待核段起点 vs 音色变化开始")
	rvAcceptNear(t, rs.End, mid.End, 0.05, "待核段终点 vs 音色变化结束")
	solos := rvAcceptSegs(rv, reviewSolo)
	if len(solos) != 2 || solos[0].Label != "A4" || solos[1].Label != "A4" {
		t.Fatalf("前后应是两个 A4 单唱段: %+v", rv.Segments)
	}
	for _, s := range solos {
		if math.Abs(*s.Bias) > 5 {
			t.Fatalf("前后 A4 偏差异常: %.2f", *s.Bias)
		}
	}
	// 校样频谱事实：中段有显著 660，前段没有；440/880/1320 全程存在。
	req, _, _ := ProofRequest("control-timbre")
	audio, rate := rvAcceptDecodeMono(t, req.WAV)
	p660Mid := rvAcceptGoertzelPower(audio, rate, 660, 0.9, 1.8)
	p660Front := rvAcceptGoertzelPower(audio, rate, 660, 0.1, 0.6)
	if p660Mid < 1e-4 || p660Mid <= p660Front*4 {
		t.Fatalf("中段 660 Hz 分音应随音色变化出现: mid=%.3e front=%.3e", p660Mid, p660Front)
	}
	for _, f := range []float64{440, 880, 1320} {
		if rvAcceptGoertzelPower(audio, rate, f, 0.1, 0.6) < 1e-4 {
			t.Fatalf("前段应始终有 %.0f Hz 分音", f)
		}
		if rvAcceptGoertzelPower(audio, rate, f, 0.9, 1.8) < 1e-4 {
			t.Fatalf("中段应始终有 %.0f Hz 分音", f)
		}
	}
}

// TestReviewAcceptanceParamsAndDefaults 验收口径参数与缺省容错。
func TestTask319b68_ReviewParamsDefaults(t *testing.T) {
	req, info, err := ProofRequest("main")
	if err != nil {
		t.Fatal(err)
	}
	if req.A4 != 440 || req.Low != 180 || req.High != 700 || req.HopMS != 20 {
		t.Fatalf("校样参数不符合验收口径: %+v", req)
	}
	if info.A4 != 440 || info.Low != 180 || info.High != 700 || info.HopMS != 20 {
		t.Fatalf("校样元数据参数错误: %+v", info)
	}
	// 只给 WAV（模拟验收方只传三个口径参数、连 threshold 都省略）也应可运行。
	minimal := request{WAV: req.WAV}
	out, err := run(minimal)
	if err != nil {
		t.Fatalf("缺省参数运行失败: %v", err)
	}
	if out.Review == nil || len(out.Review.Segments) != 3 {
		t.Fatalf("缺省参数复核结果异常: %+v", out.Review)
	}
}

// TestProofHTTPEndpoints 通过 HTTP 校验校样列表/获取/未知 ID。
func TestTask319b68_ProofHTTPEndpoints(t *testing.T) {
	h := Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/proofs", nil))
	if rec.Code != 200 {
		t.Fatalf("/api/proofs HTTP %d", rec.Code)
	}
	var list []ProofInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 {
		t.Fatalf("应返回 4 份校样，实际 %d", len(list))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/proof?id=main", nil))
	if rec.Code != 200 {
		t.Fatalf("/api/proof HTTP %d %s", rec.Code, rec.Body.String())
	}
	var req request
	if err := json.Unmarshal(rec.Body.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	if len(req.WAV) == 0 || req.A4 != 440 || req.HopMS != 20 {
		t.Fatalf("校样请求内容异常: a4=%v hop=%d wav=%d", req.A4, req.HopMS, len(req.WAV))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/proof?id=nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未知校样应 404，实际 %d", rec.Code)
	}
}

// TestReviewRunHTTPMinimalJSON 模拟外部验收方用最小 JSON 直接 POST /api/run。
func TestTask319b68_ReviewRunMinimalJSON(t *testing.T) {
	req, _, _ := ProofRequest("main")
	// 手工构造只有 wav 与三参数的 JSON（threshold 缺省）。
	body := map[string]any{
		"wav":   base64.StdEncoding.EncodeToString(req.WAV),
		"a4":    440,
		"low":   180,
		"high":  700,
		"hopMs": 20,
	}
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(raw)))
	if rec.Code != 200 {
		t.Fatalf("POST /api/run HTTP %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Review *ReviewReport `json:"review"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Review == nil || out.Review.Summary.DualSegments != 1 || out.Review.Summary.SoloSegments != 2 {
		t.Fatalf("HTTP 复核结论异常: %+v", out.Review)
	}
}
