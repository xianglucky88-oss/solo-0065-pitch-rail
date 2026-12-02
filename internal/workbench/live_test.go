package workbench

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testConfig() request {
	return request{A4: 440, Low: 80, High: 900, Threshold: .74, HopMS: 20}
}

// tonePCM 生成 8 kHz 单声道稳定唱音：A4 后接 G4，中间和两端留真实静音，
// 静音位置由包络压零，属于“实际录到的静音”。
func tonePCM() []int16 {
	const rate = 8000
	const seconds = 2
	samples := make([]int16, rate*seconds)
	phase := 0.0
	for i := range samples {
		t := float64(i) / rate
		f := 440.0
		if t > 1 {
			f = 392
		}
		phase += 2 * math.Pi * f * (1 + .004*math.Sin(2*math.Pi*5*t)) / rate
		envelope := 1.0
		if t < .05 || (t > .90 && t < 1.06) || t > 1.92 {
			envelope = 0
		}
		samples[i] = int16(envelope * 11000 * (math.Sin(phase) + .26*math.Sin(2*phase)))
	}
	return samples
}

func pcms16(samples []int16) []byte {
	out := make([]byte, 2*len(samples))
	for i, v := range samples {
		out[2*i] = byte(uint16(v))
		out[2*i+1] = byte(uint16(v) >> 8)
	}
	return out
}

func newTestSession(t *testing.T, hub *LiveHub, rate int) *liveSession {
	t.Helper()
	id, err := hub.Start(testConfig(), rate)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	s, err := hub.get(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return s
}

func countByStatus(frames []LiveFrame) map[string]int {
	out := map[string]int{}
	for _, f := range frames {
		out[f.Status]++
	}
	return out
}

// 验收 1：桌面浏览器连续供帧的稳定唱音，停录前每次画面里最新音高位置
// 距连续收到的原声末端不超过 250 ms。
func TestLiveContinuousLatencyWithin250ms(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	s := newTestSession(t, hub, rate)
	full := tonePCM()
	const step = 160 // 每 20 ms 一帧设备样点
	for first := 0; first < len(full); first += step {
		end := min(first+step, len(full))
		if err := s.Chunk(first, full[first:end]); err != nil {
			t.Fatalf("chunk at %d: %v", first, err)
		}
		snap := s.Snapshot()
		var latest *LiveFrame
		for i := range snap.Frames {
			if snap.Frames[i].Hz != nil && snap.Frames[i].Status == statusConfirmed {
				latest = &snap.Frames[i]
			}
		}
		if latest == nil {
			continue
		}
		tipSeconds := float64(snap.ReceivedEnd) / rate
		lag := (tipSeconds - latest.Time) * 1000
		if lag > 250 || lag < 0 {
			t.Fatalf("第 %d 样点画面：最新音高滞后 %.1f ms（须在 0–250 ms）", first, lag)
		}
	}
}

// 验收 2：同一份校样分大小不等批次送入，一批迟到；等待期间证据不足的
// 位置显示待定，已确认位置不重复、不挪动。
func TestLiveLateBatchKeepsPendingAndConfirmedStable(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	s := newTestSession(t, hub, rate)
	full := tonePCM()
	// 不等长批次：0–400、400–1000 正常到达；1000–1600 作为迟到批扣留。
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Chunk(0, full[0:400]))
	must(s.Chunk(400, full[400:1000]))
	// 迟到批之后的部分先送达，形成乱序。
	must(s.Chunk(1600, full[1600:2400]))

	waiting := s.Snapshot()
	foundPending := false
	for _, f := range waiting.Frames {
		// 与迟到批 [1000,1600) 相交且尚未终态的窗口必须待定。
		if f.DevStart < 1600 && f.DevEnd > 1000 && f.Status == statusPending {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("等待迟到批时应有待定帧，实际状态：%+v", countByStatus(waiting.Frames))
	}
	// 已确认帧的位置与结论先记录。
	before := map[int]LiveFrame{}
	for _, f := range waiting.Frames {
		if f.Status == statusConfirmed {
			before[f.Index] = f
		}
	}
	if len(before) == 0 {
		t.Fatal("等待阶段应已有确认帧")
	}

	// 迟到批补齐。
	must(s.Chunk(1000, full[1000:1600]))
	after := s.Snapshot()
	seen := map[int]bool{}
	for _, f := range after.Frames {
		if seen[f.Index] {
			t.Fatalf("帧 %d 重复出现", f.Index)
		}
		seen[f.Index] = true
		if old, ok := before[f.Index]; ok {
			if f.Status != old.Status || !samePitch(f, old) || f.DevStart != old.DevStart || f.Time != old.Time {
				t.Fatalf("已确认帧 %d 在迟到批后被挪动或改写：%+v -> %+v", f.Index, old, f)
			}
		}
	}
}

func samePitch(a, b LiveFrame) bool {
	if (a.Hz == nil) != (b.Hz == nil) {
		return false
	}
	if a.Hz == nil {
		return true
	}
	return *a.Hz == *b.Hz && *a.MIDINote == *b.MIDINote && *a.Cents == *b.Cents
}

// 验收 3：明确标出丢失的源帧范围；缺口两侧同名音分成两个音符，且缺声
// 与实际录到的静音分开显示。
func TestLiveMarkedGapSplitsSameNoteAndDiffersFromSilence(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	s := newTestSession(t, hub, rate)
	full := tonePCM()
	gapStart, gapEnd := 1200, 1360 // 落在 A4 段内部，两侧是同名音 A4
	// 先声明失采，再送两侧实采数据。
	if err := s.MarkLoss([]sampleRange{{Start: gapStart, End: gapEnd}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Chunk(0, full[0:gapStart]); err != nil {
		t.Fatal(err)
	}
	if err := s.Chunk(gapEnd, full[gapEnd:]); err != nil {
		t.Fatal(err)
	}
	snap := s.Snapshot()
	gapFrames, silentFrames, voicedFrames := 0, 0, 0
	for _, f := range snap.Frames {
		switch f.Status {
		case statusGap:
			gapFrames++
		case statusSilent:
			silentFrames++
		case statusConfirmed:
			if f.Hz == nil {
				t.Fatalf("确认帧缺少音高时应为静音状态：%+v", f)
			}
			voicedFrames++
		case statusPending:
			t.Fatalf("失采声明后不应再出现待定帧：%+v", f)
		}
	}
	if gapFrames == 0 {
		t.Fatal("缺声帧未标出")
	}
	if silentFrames == 0 {
		t.Fatal("实际静音帧未与缺声分开确认")
	}
	if voicedFrames == 0 {
		t.Fatal("有声帧缺失")
	}
	if len(snap.Gaps) != 1 || snap.Gaps[0].Start != gapStart || snap.Gaps[0].End != gapEnd {
		t.Fatalf("失采区间错误：%+v", snap.Gaps)
	}
	// 缺口两侧的 A4 必须是两个独立音符。
	a4 := []Note{}
	for _, n := range snap.Notes {
		if n.Label == "A4" {
			a4 = append(a4, n)
		}
	}
	if len(a4) < 2 {
		t.Fatalf("缺口两侧同名音未分开，音符：%+v", snap.Notes)
	}
	if !(a4[0].End <= float64(gapStart)/rate && a4[1].Start >= float64(gapEnd)/rate) {
		t.Fatalf("音符边界未绕开缺口：%+v", a4)
	}

	// 已确认失采后，迟到数据不得写进缺口。
	if err := s.Chunk(gapStart, full[gapStart:gapEnd]); err == nil {
		t.Fatal("写入已失采区间应当被拒绝")
	}

	// 停录后最终音符仍须在缺口两侧把同名音分开。
	final, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	finalA4 := []Note{}
	for _, n := range final.Notes {
		if n.Label == "A4" {
			finalA4 = append(finalA4, n)
		}
	}
	if len(finalA4) < 2 {
		t.Fatalf("最终音符未在缺口两侧分开同名音：%+v", final.Notes)
	}
	if !(finalA4[0].End <= float64(gapStart)/rate && finalA4[1].Start >= float64(gapEnd)/rate) {
		t.Fatalf("最终音符边界未绕开缺口：%+v", finalA4)
	}
}

// 验收 4：停录后用实际声音生成最终连续音符，可定位修订边界。
func TestLiveFinalizeProducesNotesAndRevisions(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	s := newTestSession(t, hub, rate)
	full := tonePCM()
	// 先只送前半，制造与最终结果不同的预览。
	if err := s.Chunk(0, full[0:1000]); err != nil {
		t.Fatal(err)
	}
	preview := s.Snapshot()
	if len(preview.Notes) == 0 {
		t.Fatal("练习中应有预览音符")
	}
	if err := s.Chunk(1000, full[1000:]); err != nil {
		t.Fatal(err)
	}
	final, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Notes) != 2 || final.Notes[0].Label != "A4" || final.Notes[1].Label != "G4" {
		t.Fatalf("最终音符错误：%+v", final.Notes)
	}
	if len(final.Revisions) != len(final.Notes) {
		t.Fatalf("修订记录数量 %d 与音符 %d 不符", len(final.Revisions), len(final.Notes))
	}
	changed := false
	for _, rev := range final.Revisions {
		if rev.StartChanged || rev.EndChanged {
			changed = true
		}
	}
	if !changed {
		t.Fatalf("应能定位被修订的边界：%+v", final.Revisions)
	}
	if len(final.WAV) == 0 || len(final.FrameStates) != len(final.Frames) {
		t.Fatal("最终 WAV 或逐帧状态缺失")
	}
	// 结束后拒绝新分片。
	if err := s.Chunk(0, full[0:10]); err == nil {
		t.Fatal("停录后仍接受了音频")
	}
}

// 验收 5：无丢失的一次采集，导出后用普通离线入口重测，逐帧与音符结果一致。
func TestLiveLosslessEqualsOfflineRun(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	s := newTestSession(t, hub, rate)
	full := tonePCM()
	// 大小不等的批次，全部按序到达、无失采。
	bounds := []int{0, 320, 800, 1760, 2000, 4000, 8000, 12000, len(full)}
	for i := 0; i+1 < len(bounds); i++ {
		if err := s.Chunk(bounds[i], full[bounds[i]:bounds[i+1]]); err != nil {
			t.Fatal(err)
		}
	}
	final, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	wav, err := base64.StdEncoding.DecodeString(final.WAV)
	if err != nil {
		t.Fatal(err)
	}
	offline, err := run(request{WAV: wav, A4: 440, Low: 80, High: 900, Threshold: .74, HopMS: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(offline.Frames) != len(final.Frames) {
		t.Fatalf("逐帧数量不一致：离线 %d，实时 %d", len(offline.Frames), len(final.Frames))
	}
	for i := range offline.Frames {
		a, b := offline.Frames[i], final.Frames[i]
		if a.Time != b.Time || a.Confidence != b.Confidence || (a.Hz == nil) != (b.Hz == nil) {
			t.Fatalf("帧 %d 不一致：%+v vs %+v", i, a, b)
		}
		if a.Hz != nil && (*a.Hz != *b.Hz || *a.MIDINote != *b.MIDINote || *a.Cents != *b.Cents) {
			t.Fatalf("帧 %d 音高不一致：%+v vs %+v", i, a, b)
		}
	}
	if len(offline.Notes) != len(final.Notes) {
		t.Fatalf("音符数量不一致：%+v vs %+v", offline.Notes, final.Notes)
	}
	for i := range offline.Notes {
		if offline.Notes[i] != final.Notes[i] {
			t.Fatalf("音符 %d 不一致：%+v vs %+v", i, offline.Notes[i], final.Notes[i])
		}
	}
	if !bytes.Equal(offline.CSV, final.CSV) {
		t.Fatal("逐帧 CSV 不一致")
	}
	if len(final.Gaps) != 0 {
		t.Fatalf("无丢失采集不应有缺口：%+v", final.Gaps)
	}
}

// 验收 6：另开一遍练习后，上一遍的迟到数据不能写进新录音。
func TestLiveSessionsAreIsolated(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 8000
	first := newTestSession(t, hub, rate)
	full := tonePCM()
	if err := first.Chunk(0, full[0:1000]); err != nil {
		t.Fatal(err)
	}
	second := newTestSession(t, hub, rate)
	if second.id == first.id {
		t.Fatal("新会话复用了旧 ID")
	}
	// 新会话从空开始：上一遍的数据不会出现在新录音里。
	if snap := second.Snapshot(); snap.Extent != 0 || len(snap.Frames) != 0 {
		t.Fatalf("新会话混入上一遍数据：%+v", snap)
	}
	// 新会话只收到自己的一小段。
	if err := second.Chunk(0, full[0:400]); err != nil {
		t.Fatal(err)
	}
	snap := second.Snapshot()
	if snap.Extent != 400 {
		t.Fatalf("新录音范围异常，extent=%d", snap.Extent)
	}
	// 旧会话继续收自己的迟到批，互不影响。
	if err := first.Chunk(1000, full[1000:2000]); err != nil {
		t.Fatal(err)
	}
	if first.Snapshot().Extent != 2000 {
		t.Fatal("旧会话的迟到数据被错误拦截")
	}
}

// HTTP 层：完整走一遍实时接口，并校验未知会话返回 404、结束后拒绝分片。
func TestLiveHTTPWorkflow(t *testing.T) {
	handler := Handler()
	post := func(path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)))
		return rec
	}
	start := post("/api/live/start", map[string]any{
		"rate": 8000, "a4": 440, "low": 80, "high": 900, "threshold": .74, "hopMs": 20,
	})
	if start.Code != 200 {
		t.Fatalf("start: %d %s", start.Code, start.Body)
	}
	var started liveStartResponse
	if err := json.NewDecoder(start.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	full := tonePCM()
	chunk := post("/api/live/chunk", map[string]any{
		"id": started.ID, "first": 0, "pcm": base64.StdEncoding.EncodeToString(pcms16(full)),
	})
	if chunk.Code != 200 {
		t.Fatalf("chunk: %d %s", chunk.Code, chunk.Body)
	}
	var snap Snapshot
	if err := json.NewDecoder(chunk.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Frames) == 0 {
		t.Fatal("分片后没有任何帧")
	}
	missing := post("/api/live/snapshot", map[string]any{"id": "deadbeef"})
	if missing.Code != http.StatusNotFound {
		t.Fatalf("未知会话应 404，实际 %d", missing.Code)
	}
	// 失采声明走 HTTP，并与后续分片冲突时返回 422。
	lossSession := post("/api/live/start", map[string]any{
		"rate": 8000, "a4": 440, "low": 80, "high": 900, "threshold": .74, "hopMs": 20,
	})
	var lossID liveStartResponse
	if err := json.NewDecoder(lossSession.Body).Decode(&lossID); err != nil {
		t.Fatal(err)
	}
	lossRec := post("/api/live/loss", map[string]any{
		"id": lossID.ID, "ranges": []map[string]int{{"start": 200, "end": 360}},
	})
	if lossRec.Code != 200 {
		t.Fatalf("loss: %d %s", lossRec.Code, lossRec.Body)
	}
	conflict := post("/api/live/chunk", map[string]any{
		"id": lossID.ID, "first": 200, "pcm": base64.StdEncoding.EncodeToString(pcms16(full[200:360])),
	})
	if conflict.Code != http.StatusUnprocessableEntity {
		t.Fatalf("失采冲突应 422，实际 %d", conflict.Code)
	}
	badJSON := httptest.NewRecorder()
	handler.ServeHTTP(badJSON, httptest.NewRequest(http.MethodPost, "/api/live/start", bytes.NewBufferString("{bad json")))
	if badJSON.Code != http.StatusBadRequest {
		t.Fatalf("坏 JSON 应 400，实际 %d", badJSON.Code)
	}
	finish := post("/api/live/finish", map[string]any{"id": started.ID})
	if finish.Code != 200 {
		t.Fatalf("finish: %d %s", finish.Code, finish.Body)
	}
	var final LiveFinal
	if err := json.NewDecoder(finish.Body).Decode(&final); err != nil {
		t.Fatal(err)
	}
	if len(final.Notes) == 0 || len(final.FrameStates) == 0 {
		t.Fatalf("最终结果不完整：%+v", final)
	}
	rejected := post("/api/live/chunk", map[string]any{
		"id": started.ID, "first": 0, "pcm": base64.StdEncoding.EncodeToString(pcms16(full[:10])),
	})
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("停录后分片应 422，实际 %d", rejected.Code)
	}
}

// 非整除采样率（浏览器常见的 44.1 kHz）下，逐帧重采样仍须与整段离线
// 重采样后取同一切片逐点相等，实时帧与离线帧严格一致。
func TestLive44100RateMatchesOffline(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	const rate = 44100
	id, err := hub.Start(testConfig(), rate)
	if err != nil {
		t.Fatalf("44.1 kHz 应被支持：%v", err)
	}
	s, err := hub.get(id)
	if err != nil {
		t.Fatal(err)
	}
	full := toneAtRate(rate, 2)
	bounds := []int{0, 1234, 5000, 17777, 40000, 60001, len(full)}
	for i := 0; i+1 < len(bounds); i++ {
		if err := s.Chunk(bounds[i], full[bounds[i]:bounds[i+1]]); err != nil {
			t.Fatal(err)
		}
	}
	final, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	wav, err := base64.StdEncoding.DecodeString(final.WAV)
	if err != nil {
		t.Fatal(err)
	}
	offline, err := run(request{WAV: wav, A4: 440, Low: 80, High: 900, Threshold: .74, HopMS: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(offline.Frames) != len(final.Frames) {
		t.Fatalf("44.1 kHz 逐帧数量不一致：离线 %d，实时 %d", len(offline.Frames), len(final.Frames))
	}
	for i := range offline.Frames {
		a, b := offline.Frames[i], final.Frames[i]
		if a.Time != b.Time || a.Confidence != b.Confidence || (a.Hz == nil) != (b.Hz == nil) {
			t.Fatalf("44.1 kHz 帧 %d 不一致：%+v vs %+v", i, a, b)
		}
		if a.Hz != nil && (*a.Hz != *b.Hz || *a.MIDINote != *b.MIDINote) {
			t.Fatalf("44.1 kHz 帧 %d 音高不一致：%+v vs %+v", i, a, b)
		}
	}
}

// toneAtRate 生成任意采样率下的 A4→G4 稳定唱音 PCM，两端和换音处留真实静音。
func toneAtRate(rate, seconds int) []int16 {
	samples := make([]int16, rate*seconds)
	phase := 0.0
	for i := range samples {
		t := float64(i) / float64(rate)
		f := 440.0
		if t > 1 {
			f = 392
		}
		phase += 2 * math.Pi * f * (1 + .004*math.Sin(2*math.Pi*5*t)) / float64(rate)
		envelope := 1.0
		if t < .05 || (t > .90 && t < 1.06) || t > 1.92 {
			envelope = 0
		}
		samples[i] = int16(envelope * 11000 * (math.Sin(phase) + .26*math.Sin(2*phase)))
	}
	return samples
}

func TestLiveRejectsOverlappingChunksAndBadRates(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	if _, err := hub.Start(testConfig(), 4410); err == nil {
		t.Fatal("低于 8 kHz 的采样率应被拒绝")
	}
	if _, err := hub.Start(testConfig(), 96000); err == nil {
		t.Fatal("高于 48 kHz 的采样率应被拒绝")
	}
	s := newTestSession(t, hub, 8000)
	full := tonePCM()
	if err := s.Chunk(0, full[0:400]); err != nil {
		t.Fatal(err)
	}
	if err := s.Chunk(200, full[200:600]); err == nil {
		t.Fatal("重叠分片应被拒绝")
	}
	if err := s.MarkLoss([]sampleRange{{Start: 100, End: 300}}); err == nil {
		t.Fatal("与实采样点重叠的失采声明应被拒绝")
	}
	if err := s.MarkLoss([]sampleRange{{Start: 5000, End: 4000}}); err == nil {
		t.Fatal("反向失采区间应被拒绝")
	}
	// 未声明但始终未到的洞，在停录时自动收口为失采，并与静音区分。
	if err := s.Chunk(800, full[800:1600]); err != nil {
		t.Fatal(err)
	}
	final, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Gaps) != 1 || final.Gaps[0].Start != 400 || final.Gaps[0].End != 800 {
		t.Fatalf("未补空洞收口错误：%+v", final.Gaps)
	}
	hasGap, hasSilent := false, false
	for _, st := range final.FrameStates {
		if st.Status == statusGap {
			hasGap = true
		}
		if st.Status == "silent" {
			hasSilent = true
		}
	}
	if !hasGap || !hasSilent {
		t.Fatalf("缺声/静音未分开：gap=%v silent=%v", hasGap, hasSilent)
	}
}

func TestLiveRejectsOversizeRecording(t *testing.T) {
	hub := &LiveHub{sessions: map[string]*liveSession{}}
	s := newTestSession(t, hub, 8000)
	tooMany := make([]int16, maxLiveSeconds*8000+1)
	if err := s.Chunk(0, tooMany); err == nil {
		t.Fatal("超长录音应被拒绝")
	}
	if _, err := s.Finish(); err == nil {
		t.Fatal(fmt.Sprintf("空会话停录应报错"))
	}
}
