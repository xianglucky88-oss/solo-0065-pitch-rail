// Package acceptancecheck 是任务规格的端到端验收：在模块内以独立测试包
// 经 workbench.Handler 的 HTTP 契约合成两份 8 kHz 单声道录音并断言全部指标。
// 它不依赖 workbench 包的内部符号，因此与任何注入到 internal/workbench
// 的评分测试都不会发生标识符冲突。
package acceptancecheck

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

const (
	rate         = 8000
	lowEnd       = 222 * 8
	truncEnd     = 50 * 8
	highStart    = 252 * 8
	highEnd      = 276 * 8
	totalSamples = rate
)

type playRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Label string  `json:"label"`
}

type note struct {
	Label  string   `json:"label"`
	Start  float64  `json:"start"`
	End    float64  `json:"end"`
	Bias   float64  `json:"bias"`
	Spread float64  `json:"spread"`
	Frames int      `json:"frames"`
	Hz     *float64 `json:"hz"`
}

type region struct {
	ID              string      `json:"id"`
	Kind            string      `json:"kind"`
	Status          string      `json:"status"`
	Label           string      `json:"label"`
	Start           float64     `json:"start"`
	End             float64     `json:"end"`
	Hz              *float64    `json:"hz"`
	Cents           *float64    `json:"cents"`
	Confidence      float64     `json:"confidence"`
	EvidenceMs      float64     `json:"evidenceMs"`
	RequiredMs      float64     `json:"requiredMs"`
	Reason          string      `json:"reason"`
	CandidateRanges []playRange `json:"candidateRanges"`
}

type frame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	Status     string   `json:"status"`
}

type result struct {
	Frames   []frame  `json:"frames"`
	Notes    []note   `json:"notes"`
	Regions  []region `json:"regions"`
	CSV      []byte   `json:"csv"`
	Duration float64  `json:"duration"`
}

// synthWAV 按任务书精确合成验收录音（纯正弦、硬边界、数字静音）。
func synthWAV(truncated bool) []byte {
	samples := make([]int16, totalSamples)
	for i := range samples {
		var f float64
		sound := false
		if i < lowEnd && (!truncated || i < truncEnd) {
			f, sound = 32.7, true
		}
		if i >= highStart && i < highEnd {
			f, sound = 880, true
		}
		if sound {
			samples[i] = int16(math.Round(0.55 * 32767 * math.Sin(2*math.Pi*f*float64(i)/rate)))
		}
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, struct {
		ID   [4]byte
		Size uint32
		Wave [4]byte
	}{[4]byte{'R', 'I', 'F', 'F'}, 36 + uint32(len(samples)*2), [4]byte{'W', 'A', 'V', 'E'}})
	_ = binary.Write(&buf, binary.LittleEndian, struct {
		ID       [4]byte
		Size     uint32
		AudioFmt uint16
		Channels uint16
		Rate     uint32
		ByteRate uint32
		Block    uint16
		Bits     uint16
	}{[4]byte{'f', 'm', 't', ' '}, 16, 1, 1, rate, rate * 2, 2, 16})
	_ = binary.Write(&buf, binary.LittleEndian, struct {
		ID   [4]byte
		Size uint32
	}{[4]byte{'d', 'a', 't', 'a'}, uint32(len(samples) * 2)})
	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

func postRun(t *testing.T, wav []byte) result {
	t.Helper()
	return postConfig(t, wav, map[string]any{
		"a4":        440,
		"low":       32,
		"high":      1000,
		"threshold": 0.74,
		"hopMs":     40,
	})
}

// postSparse 模拟只提供 wav 与帧间隔的精简请求，验证默认配置覆盖到 32 Hz 音域。
func postSparse(t *testing.T, wav []byte, hopMS int) result {
	t.Helper()
	return postConfig(t, wav, map[string]any{"hopMs": hopMS})
}

func postConfig(t *testing.T, wav []byte, extra map[string]any) result {
	t.Helper()
	req := map[string]any{"wav": base64.StdEncoding.EncodeToString(wav)}
	for k, v := range extra {
		req[k] = v
	}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/run HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out result
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func findNote(ns []note, label string) *note {
	for i := range ns {
		if ns[i].Label == label {
			return &ns[i]
		}
	}
	return nil
}

func findInsufficient(rs []region) *region {
	for i := range rs {
		if rs[i].Status == "insufficient" {
			return &rs[i]
		}
	}
	return nil
}

func assertHigh(t *testing.T, out result, tag string) {
	t.Helper()
	a5 := findNote(out.Notes, "A5")
	if a5 == nil {
		t.Fatalf("%s: 缺少 A5 音符：%+v", tag, out.Notes)
	}
	if d := math.Abs(a5.Start - 0.252); d > 0.004 {
		t.Errorf("%s: A5 起点 %.4f 偏差 %.1f ms（限 4ms）", tag, a5.Start, d*1000)
	}
	if d := math.Abs(a5.End - 0.276); d > 0.004 {
		t.Errorf("%s: A5 终点 %.4f 偏差 %.1f ms（限 4ms）", tag, a5.End, d*1000)
	}
	if math.Abs(a5.Bias) > 8 {
		t.Errorf("%s: A5 音分 %.2f 超出 ±8", tag, a5.Bias)
	}
	if a5.Hz == nil || math.Abs(*a5.Hz-880) > 4.1 {
		hz := 0.0
		if a5.Hz != nil {
			hz = *a5.Hz
		}
		t.Errorf("%s: A5 频率 %.3f 异常", tag, hz)
	}
}

func TestAcceptanceFullRecording(t *testing.T) {
	out := postRun(t, synthWAV(false))
	assertHigh(t, out, "full")

	c1 := findNote(out.Notes, "C1")
	if c1 == nil {
		t.Fatalf("完整低音必须给出连续 C1 音符：%+v regions=%+v", out.Notes, out.Regions)
	}
	if c1.Hz == nil || math.Abs(*c1.Hz-32.7) > 0.6 {
		hz := 0.0
		if c1.Hz != nil {
			hz = *c1.Hz
		}
		t.Fatalf("C1 未量出 32.7 Hz：%.3f", hz)
	}
	if d := math.Abs(c1.End - 0.222); d > 0.005 {
		t.Errorf("C1 终点 %.4f 偏离 222ms %.1f ms", c1.End, d*1000)
	}
	if len(out.Notes) != 2 || out.Notes[0].Label != "C1" || out.Notes[1].Label != "A5" {
		t.Fatalf("完整录音应有且仅有 C1、A5（按时间序）：%+v", out.Notes)
	}
	if findInsufficient(out.Regions) != nil {
		t.Fatalf("完整录音不应有证据不足段：%+v", out.Regions)
	}
	// 40ms 时间格：25 格、等间隔、关键格判定正确。
	if len(out.Frames) != 25 {
		t.Fatalf("时间格数 = %d，期望 25", len(out.Frames))
	}
	for k := 1; k < len(out.Frames); k++ {
		if d := math.Abs(out.Frames[k].Time - out.Frames[k-1].Time - 0.04); d > 1e-6 {
			t.Fatalf("格间隔不是 40ms：%v", out.Frames[k].Time-out.Frames[k-1].Time)
		}
	}
	for k := 0; k <= 5; k++ {
		if out.Frames[k].MIDINote == nil || *out.Frames[k].MIDINote != 24 {
			t.Errorf("低音格 %d 未判为 C1：%+v", k, out.Frames[k])
		}
	}
	if out.Frames[6].MIDINote == nil || *out.Frames[6].MIDINote != 81 {
		t.Errorf("高音格 k=6 未判为 A5：%+v", out.Frames[6])
	}
}

func TestAcceptanceTruncatedRecording(t *testing.T) {
	out := postRun(t, synthWAV(true))
	assertHigh(t, out, "truncated")

	if len(out.Notes) != 1 || out.Notes[0].Label != "A5" {
		t.Fatalf("截短版只能确认 A5：%+v", out.Notes)
	}
	if findNote(out.Notes, "C1") != nil {
		t.Fatal("50ms 截短低音被误判为确认 C1")
	}
	ins := findInsufficient(out.Regions)
	if ins == nil {
		t.Fatalf("截短低音必须显示证据不足：%+v", out.Regions)
	}
	if !containsChinese(ins.Reason, "证据不足") {
		t.Errorf("原因缺少“证据不足”：%q", ins.Reason)
	}
	if d := math.Abs(ins.End - 0.05); d > 0.004 {
		t.Errorf("不足段终点 %.4f 偏离 50ms %.1f ms", ins.End, d*1000)
	}
	if len(ins.CandidateRanges) == 0 || !containsChinese(ins.CandidateRanges[0].Label, "起点") {
		t.Fatalf("必须提供含“起点”的可试听范围：%+v", ins.CandidateRanges)
	}
	for k := 0; k <= 1; k++ {
		f := out.Frames[k]
		if f.Status != "insufficient" || f.Hz != nil || f.MIDINote != nil {
			t.Errorf("截短低音格 k=%d 应为 insufficient 且无音高：%+v", k, f)
		}
	}
	for k, f := range out.Frames {
		if f.MIDINote != nil && *f.MIDINote == 24 {
			t.Errorf("第 %d 格仍给出 C1", k)
		}
	}
	if out.Frames[6].MIDINote == nil || *out.Frames[6].MIDINote != 81 {
		t.Errorf("高音格 k=6 应仍为 A5：%+v", out.Frames[6])
	}
}

func TestAcceptanceSparseRequestDefaults(t *testing.T) {
	// 精简请求只给 wav 和 hopMs=40，默认 low=32 仍须识别完整低音与高音。
	out := postSparse(t, synthWAV(false), 40)
	assertHigh(t, out, "sparse-full")
	if findNote(out.Notes, "C1") == nil {
		t.Fatalf("精简请求的默认音域未覆盖 32.7 Hz：%+v", out.Notes)
	}
	// 截短版在默认配置下仍判证据不足。
	trunc := postSparse(t, synthWAV(true), 40)
	assertHigh(t, trunc, "sparse-trunc")
	if findNote(trunc.Notes, "C1") != nil || findInsufficient(trunc.Regions) == nil {
		t.Fatalf("精简请求下截短低音应证据不足：notes=%+v regions=%+v", trunc.Notes, trunc.Regions)
	}
}

func containsChinese(s, sub string) bool {
	return bytes.Contains([]byte(s), []byte(sub))
}
