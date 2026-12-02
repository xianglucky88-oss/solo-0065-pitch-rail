// Package verify_test 是“单声部复核模式”的黑盒校样验收：
// 通过 workbench.Handler 的 HTTP 接口获取校样、提交最小验收参数，
// 并按任务书口径核对三态分段、边界误差、评分隔离与 CSV 规则。
package verify_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/pitch-rail/internal/workbench"
)

type rvjFrame struct {
	Time       float64           `json:"time"`
	Status     string            `json:"status"`
	SegmentID  int               `json:"segmentId"`
	Confidence float64           `json:"confidence"`
	Hz         *float64          `json:"hz"`
	MIDINote   *int              `json:"midi"`
	Cents      *float64          `json:"cents"`
	Candidates []json.RawMessage `json:"candidates"`
}

type rvjVoice struct {
	Label string  `json:"label"`
	Hz    float64 `json:"hz"`
}

type rvjSegment struct {
	ID       int        `json:"id"`
	Status   string     `json:"status"`
	Label    string     `json:"label"`
	Start    float64    `json:"start"`
	End      float64    `json:"end"`
	Frames   int        `json:"frames"`
	Bias     *float64   `json:"bias"`
	Spread   *float64   `json:"spread"`
	Voices   []rvjVoice `json:"voices"`
	Audition bool       `json:"audition"`
	Reason   string     `json:"reason"`
}

type rvjNote struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
}

type rvjReport struct {
	Mode       string       `json:"mode"`
	A4         float64      `json:"a4"`
	Low        float64      `json:"low"`
	High       float64      `json:"high"`
	HopMS      int          `json:"hopMs"`
	FrameCount int          `json:"frameCount"`
	Frames     []rvjFrame   `json:"frames"`
	Segments   []rvjSegment `json:"segments"`
	SoloNotes  []rvjNote    `json:"soloNotes"`
	CSV        string       `json:"csv"`
	Summary    struct {
		SoloFrames     int `json:"soloFrames"`
		DualFrames     int `json:"dualFrames"`
		ReviewFrames   int `json:"reviewFrames"`
		SoloSegments   int `json:"soloSegments"`
		DualSegments   int `json:"dualSegments"`
		ReviewSegments int `json:"reviewSegments"`
	} `json:"summary"`
}

type rvjResult struct {
	Frames []json.RawMessage `json:"frames"`
	Notes  []json.RawMessage `json:"notes"`
	CSV    string            `json:"csv"`
	Review *rvjReport        `json:"review"`
}

type rvjProofReq struct {
	WAV       string  `json:"wav"`
	A4        float64 `json:"a4"`
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Threshold float64 `json:"threshold"`
	HopMS     int     `json:"hopMs"`
}

func rvjGetJSON(t *testing.T, h http.Handler, path string, dst any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s -> %d: %s", path, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatal(err)
	}
}

func rvjRunMinimal(t *testing.T, h http.Handler, proofID string) *rvjReport {
	t.Helper()
	var proof rvjProofReq
	rvjGetJSON(t, h, "/api/proof?id="+proofID, &proof)
	if proof.A4 != 440 || proof.Low != 180 || proof.High != 700 || proof.HopMS != 20 {
		t.Fatalf("校样参数不是验收口径: %+v", proof)
	}
	// 验收方只传任务书指定的三个参数 + WAV。
	body := map[string]any{
		"wav":   proof.WAV,
		"a4":    440,
		"low":   180,
		"high":  700,
		"hopMs": 20,
	}
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/run (%s) -> %d: %s", proofID, rec.Code, rec.Body.String())
	}
	var out rvjResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Review == nil {
		t.Fatalf("%s 响应缺少 review", proofID)
	}
	if out.Review.Mode != "single-voice-review" {
		t.Fatalf("review.mode = %q", out.Review.Mode)
	}
	return out.Review
}

func rvjStatusSegs(rv *rvjReport, status string) []rvjSegment {
	out := []rvjSegment{}
	for _, s := range rv.Segments {
		if s.Status == status {
			out = append(out, s)
		}
	}
	return out
}

// TestTask319b68ReviewProofAcceptance 是任务书全部验收点的黑盒回归。
func TestTask319b68ReviewProofAcceptance(t *testing.T) {
	h := workbench.Handler()

	// 0) 四份校样齐全。
	var proofs []map[string]any
	rvjGetJSON(t, h, "/api/proofs", &proofs)
	if len(proofs) != 4 {
		t.Fatalf("/api/proofs 应有 4 份校样，实际 %d", len(proofs))
	}

	// 1) 主校样：双声确认 + 两侧 A4 单唱 + 50 ms 边界 + 评分隔离。
	main := rvjRunMinimal(t, h, "main")
	duals := rvjStatusSegs(main, "dual")
	if len(duals) != 1 {
		t.Fatalf("主校样应有 1 个 dual 段，实际 %d: %+v", len(duals), main.Segments)
	}
	d := duals[0]
	if !d.Audition {
		t.Fatal("dual 段必须 audition=true（可在原录音点听）")
	}
	if rvjAbs(d.Start-0.70) > 0.05 || rvjAbs(d.End-2.00) > 0.05 {
		t.Fatalf("dual 区间 [%.3f,%.3f] 相对伴唱 [0.70,2.00] 超出 ±50ms", d.Start, d.End)
	}
	if len(d.Voices) != 2 {
		t.Fatalf("dual 段应有两个声部: %+v", d.Voices)
	}
	var hasA4, hasC5 bool
	for _, v := range d.Voices {
		if v.Label == "A4" && rvjAbs(v.Hz-440) <= 4 {
			hasA4 = true
		}
		if v.Label == "C5" && rvjAbs(v.Hz-523) <= 5 {
			hasC5 = true
		}
	}
	if !hasA4 || !hasC5 {
		t.Fatalf("dual 声部应为 A4(440)+C5(523): %+v", d.Voices)
	}
	solos := rvjStatusSegs(main, "solo")
	if len(solos) != 2 || solos[0].Label != "A4" || solos[1].Label != "A4" {
		t.Fatalf("主校样两侧应有两个 A4 solo 段: %+v", main.Segments)
	}
	if solos[0].End > d.Start+0.02 || solos[1].Start < d.End-0.02 {
		t.Fatalf("两侧单唱段与双声段顺序错误: %+v / %+v", solos, d)
	}
	for _, s := range solos {
		if s.Bias == nil || rvjAbs(*s.Bias) > 12 {
			t.Fatalf("A4 单唱段 %s 音分统计异常: %+v", s.Label, s.Bias)
		}
	}
	if len(main.SoloNotes) != 2 || main.SoloNotes[0].Label != "A4" || main.SoloNotes[1].Label != "A4" {
		t.Fatalf("soloNotes 应为两段独立 A4: %+v", main.SoloNotes)
	}
	for _, f := range main.Frames {
		if f.Status == "dual" && (f.Cents != nil || f.Hz != nil || f.MIDINote != nil) {
			t.Fatalf("dual 帧 t=%.3f 泄漏单声音分", f.Time)
		}
		if f.Status == "solo" && (f.Cents == nil || f.MIDINote == nil || *f.MIDINote != 69) {
			t.Fatalf("solo 帧 t=%.3f 缺少 A4 音分", f.Time)
		}
	}
	csvBytes, err := base64.StdEncoding.DecodeString(main.CSV)
	if err != nil {
		t.Fatal(err)
	}
	csvLines := bytes.Split(bytes.TrimSpace(csvBytes), []byte("\n"))
	if len(csvLines) != main.Summary.SoloFrames+1 {
		t.Fatalf("复核 CSV 行数 %d 与 solo 帧数 %d 不一致", len(csvLines)-1, main.Summary.SoloFrames)
	}
	for _, ln := range csvLines[1:] {
		cols := bytes.Split(ln, []byte(","))
		if len(cols) < 5 || string(cols[2]) != "A4" {
			t.Fatalf("CSV 仅应含 A4 单唱行: %q", ln)
		}
	}

	// 2) 对照一：纯 440 + 强分音、强弱变化 → 全部 solo 计分。
	c1 := rvjRunMinimal(t, h, "control-strength")
	if len(rvjStatusSegs(c1, "dual")) != 0 || len(rvjStatusSegs(c1, "review")) != 0 {
		t.Fatalf("对照一不应有 dual/review 段: %+v", c1.Segments)
	}
	if c1.Summary.SoloFrames != c1.FrameCount || len(rvjStatusSegs(c1, "solo")) != 1 {
		t.Fatalf("对照一应全部为 solo: %+v", c1.Summary)
	}

	// 3) 对照二：20 ms 混入 → 仅附近一个 review 段，无 dual，前后 A4 计分。
	c2 := rvjRunMinimal(t, h, "control-blip")
	if len(rvjStatusSegs(c2, "dual")) != 0 {
		t.Fatalf("对照二不应确认双声: %+v", c2.Segments)
	}
	rs := rvjStatusSegs(c2, "review")
	if len(rs) != 1 || rs[0].End-rs[0].Start > 0.25 {
		t.Fatalf("对照二应只有一个紧贴混入的 review 段: %+v", c2.Segments)
	}
	if rvjAbs(rs[0].Start-1.30) > 0.15 || rvjAbs(rs[0].End-1.32) > 0.15 {
		t.Fatalf("对照二待核区 [%.3f,%.3f] 偏离 20ms 混入 [1.30,1.32] 过远", rs[0].Start, rs[0].End)
	}
	s2 := rvjStatusSegs(c2, "solo")
	if len(s2) != 2 || s2[0].Label != "A4" || s2[1].Label != "A4" {
		t.Fatalf("对照二前后应有两个 A4 solo 段: %+v", c2.Segments)
	}

	// 4) 对照三：整体音色变化中的 440/660/880/1320 → 中段整段 review，无 dual，前后计分。
	c3 := rvjRunMinimal(t, h, "control-timbre")
	if len(rvjStatusSegs(c3, "dual")) != 0 {
		t.Fatalf("对照三不应确认双声: %+v", c3.Segments)
	}
	r3 := rvjStatusSegs(c3, "review")
	if len(r3) != 1 || rvjAbs(r3[0].Start-0.70) > 0.05 || rvjAbs(r3[0].End-2.00) > 0.05 {
		t.Fatalf("对照三中段应整段待核且边界 ±50ms: %+v", c3.Segments)
	}
	s3 := rvjStatusSegs(c3, "solo")
	if len(s3) != 2 || s3[0].Label != "A4" || s3[1].Label != "A4" {
		t.Fatalf("对照三前后应有两个 A4 solo 段: %+v", c3.Segments)
	}

	// 5) 前端资源包含复核模式模块。
	for _, path := range []string{"/review.js", "/app.js", "/style.css"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("静态资源 %s -> HTTP %d", path, rec.Code)
		}
	}
}

func rvjAbs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
