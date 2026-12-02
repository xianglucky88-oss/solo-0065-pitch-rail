// Package verify_test 以黑盒 HTTP 方式验收“推弦复核模式”的题目校样。
//
// 校样为 8 kHz 单声道 PCM16：从录音开始持续 G4；180 ms 起 20 ms 内均匀
// 上推 200 音分；随后 36 ms 均匀回到 G4；回稳后响到 350 ms；静音 12 ms；
// 单独 A4 24 ms；静音 12 ms；398 ms 起重新发 G4 保持 120 ms。
package verify_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/pitch-rail/internal/workbench"
)

type bendReviewJSON struct {
	Enabled  bool            `json:"enabled"`
	A4       float64         `json:"a4"`
	Rate     int             `json:"rate"`
	Duration float64         `json:"duration"`
	HopMS    float64         `json:"hopMs"`
	Events   []bendEventJSON `json:"events"`
	Bends    []bendMarkJSON  `json:"bends"`
	Summary  bendSummaryJSON `json:"summary"`
}

type bendMarkJSON struct {
	ID                string  `json:"id"`
	EventID           string  `json:"eventId"`
	Direction         string  `json:"direction"`
	Start             float64 `json:"start"`
	Peak              float64 `json:"peak"`
	End               float64 `json:"end"`
	StartMS           float64 `json:"startMs"`
	PeakMS            float64 `json:"peakMs"`
	EndMS             float64 `json:"endMs"`
	UpMS              float64 `json:"upMs"`
	DownMS            float64 `json:"downMs"`
	BaseHz            float64 `json:"baseHz"`
	BaseLabel         string  `json:"baseLabel"`
	BaseMIDI          int     `json:"baseMidi"`
	PeakHz            float64 `json:"peakHz"`
	PeakLabel         string  `json:"peakLabel"`
	PeakMIDI          int     `json:"peakMidi"`
	MaxOffsetCents    float64 `json:"maxOffsetCents"`
	StableBiasCents   float64 `json:"stableBiasCents"`
	StableSpreadCents float64 `json:"stableSpreadCents"`
	StableFrames      int     `json:"stableFrames"`
	ListenStart       float64 `json:"listenStart"`
	ListenEnd         float64 `json:"listenEnd"`
	Confidence        float64 `json:"confidence"`
}

type bendEventJSON struct {
	ID           string   `json:"id"`
	Role         string   `json:"role"`
	Kind         string   `json:"kind"`
	Label        string   `json:"label"`
	MIDI         int      `json:"midi"`
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	Hz           float64  `json:"hz"`
	BiasCents    float64  `json:"biasCents"`
	SpreadCents  float64  `json:"spreadCents"`
	StableFrames int      `json:"stableFrames"`
	BendIDs      []string `json:"bendIds"`
	PlayStart    float64  `json:"playStart"`
	PlayEnd      float64  `json:"playEnd"`
}

type bendSummaryJSON struct {
	BendCount      int `json:"bendCount"`
	EventCount     int `json:"eventCount"`
	ShortNoteCount int `json:"shortNoteCount"`
	ReattackCount  int `json:"reattackCount"`
}

type bendRunResultJSON struct {
	Frames []map[string]any `json:"frames"`
	Notes  []map[string]any `json:"notes"`
	Review *bendReviewJSON  `json:"review"`
}

func bendEncodeWAV(samples []int16, rate int) []byte {
	dataLen := len(samples) * 2
	b := make([]byte, 44+dataLen)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint32(b[28:], uint32(rate*2))
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(dataLen))
	for i, v := range samples {
		le.PutUint16(b[44+i*2:], uint16(v))
	}
	return b
}

func bendPostJSON(t *testing.T, path string, payload map[string]any) *bendReviewJSON {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST %s: HTTP %d: %s", path, rec.Code, rec.Body.String())
	}
	if path != "/api/run" {
		// /api/bend-review 与 /api/review 直接返回 ReviewReport。
		var report bendReviewJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return &report
	}
	var out bendRunResultJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Review == nil {
		t.Fatal("/api/run 响应缺少 review")
	}
	return out.Review
}

func bendNearMS(t *testing.T, name string, got, wantMS float64, tolMS float64) {
	t.Helper()
	if math.Abs(got*1000-wantMS) > tolMS {
		t.Fatalf("%s = %.3f ms，期望 %.0f ± %.0f ms", name, got*1000, wantMS, tolMS)
	}
}

func TestBendReviewProofAcceptanceHTTP(t *testing.T) {
	wav := bendEncodeWAV(workbench.BendProofSamples(), 8000)
	payload := map[string]any{
		"wav":       base64.StdEncoding.EncodeToString(wav),
		"a4":        440.0,
		"low":       80.0,
		"high":      900.0,
		"threshold": 0.74,
		"hopMs":     40, // 常规音高图每 40 ms 一个点
	}

	// 1) 常规 /api/run 在 hopMs=40 下仍返回复核结果，且验收数值达标。
	review := bendPostJSON(t, "/api/run", payload)
	bendAssertProof(t, review)

	// 2) 专用复核端点返回同样的契约。
	direct := bendPostJSON(t, "/api/bend-review", payload)
	bendAssertProof(t, direct)

	// 3) 别名端点 /api/review 同样可用。
	alias := bendPostJSON(t, "/api/review", payload)
	if len(alias.Bends) != 1 {
		t.Fatalf("/api/review 推弦数 = %d", len(alias.Bends))
	}

	// 4) 校样入口 GET /api/bend-proof 返回可直接处理的请求。
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bend-proof", nil))
	if rec.Code != 200 {
		t.Fatalf("GET /api/bend-proof: HTTP %d", rec.Code)
	}
	var proofPayload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &proofPayload); err != nil {
		t.Fatal(err)
	}
	if proofPayload["hopMs"] != float64(40) {
		t.Fatalf("校样 hopMs = %v，期望 40", proofPayload["hopMs"])
	}
}

func bendAssertProof(t *testing.T, review *bendReviewJSON) {
	t.Helper()
	if review.Rate != 8000 || math.Abs(review.Duration-.518) > 1e-6 {
		t.Fatalf("时间轴 rate=%d duration=%.3f", review.Rate, review.Duration)
	}
	if review.HopMS != 1 {
		t.Fatalf("复核细帧间隔 = %.1f ms，应为独立的 1 ms", review.HopMS)
	}
	if len(review.Bends) != 1 {
		t.Fatalf("推弦数量 = %d，期望恰好 1（不能把一声弯音认成几个音）", len(review.Bends))
	}
	b := review.Bends[0]
	bendNearMS(t, "推弦起点", b.Start, 180, 8)
	bendNearMS(t, "最高点", b.Peak, 200, 8)
	bendNearMS(t, "回到原音", b.End, 236, 8)
	if math.Abs(b.MaxOffsetCents-200) > 20 {
		t.Fatalf("最高偏移 %.1f 音分，不在 200±20", b.MaxOffsetCents)
	}
	if math.Abs(b.StableBiasCents) > 8 {
		t.Fatalf("推弦前 G4 稳定音准 %+.2f，超出目标 ±8 音分", b.StableBiasCents)
	}
	if b.BaseLabel != "G4" || b.BaseMIDI != 67 || b.PeakLabel != "A4" || b.PeakMIDI != 69 {
		t.Fatalf("音高标签异常：base=%s/%d peak=%s/%d", b.BaseLabel, b.BaseMIDI, b.PeakLabel, b.PeakMIDI)
	}
	// 点推弦只听该次上推和回落：区间两端就是起点与回原位。
	if b.ListenStart != b.Start || b.ListenEnd != b.End {
		t.Fatalf("推弦复听区间 %.3f–%.3f 与标注 %.3f–%.3f 不一致",
			b.ListenStart, b.ListenEnd, b.Start, b.End)
	}

	if review.Summary.BendCount != 1 || review.Summary.EventCount != 3 ||
		review.Summary.ShortNoteCount != 1 || review.Summary.ReattackCount != 1 {
		t.Fatalf("summary = %+v", review.Summary)
	}
	byRole := map[string]*bendEventJSON{}
	for i := range review.Events {
		ev := &review.Events[i]
		byRole[ev.Role] = ev
	}
	host, shortA, reG := byRole["bend-host"], byRole["short-note"], byRole["reattack"]
	if host == nil || shortA == nil || reG == nil {
		t.Fatalf("三个角色段缺失：%+v", review.Events)
	}
	if host.Label != "G4" || len(host.BendIDs) != 1 || host.BendIDs[0] != b.ID {
		t.Fatalf("推弦宿主不是带 bend 的同一个 G4 持续音：%+v", host)
	}
	if math.Abs(host.BiasCents) > 8 {
		t.Fatalf("第一次持续 G4 稳定统计 %+.2f 超出 ±8（弯音不应参与）", host.BiasCents)
	}
	bendNearMS(t, "宿主 G4 结束", host.End, 350, 8)

	// 短 A4 即使与最高点同音高，也必须是独立音符、拥有自己的原声区间。
	if shortA.Label != "A4" || shortA.MIDI != 69 {
		t.Fatalf("独立短音不是 A4：%+v", shortA)
	}
	bendNearMS(t, "短 A4 起点", shortA.Start, 362, 8)
	bendNearMS(t, "短 A4 终点", shortA.End, 386, 8)
	if shortA.PlayStart != shortA.Start || shortA.PlayEnd != shortA.End {
		t.Fatalf("短 A4 复听区间必须是它自己的区间两端：%+v", shortA)
	}
	if len(shortA.BendIDs) != 0 {
		t.Fatalf("短 A4 不应归入推弦：%v", shortA.BendIDs)
	}

	// 末尾重新起奏的 G4 必须保留。
	if reG.Label != "G4" || reG.MIDI != 67 {
		t.Fatalf("末尾重起音不是 G4：%+v", reG)
	}
	bendNearMS(t, "末尾 G4 起点", reG.Start, 398, 8)
	bendNearMS(t, "末尾 G4 终点", reG.End, 518, 8)
}
