package workbench

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// findFrame 在逐帧结果中定位中心帧等于 frame 的分析帧。
func findFrame(t *testing.T, frames []RehearsalFrame, frame int) RehearsalFrame {
	t.Helper()
	for _, f := range frames {
		if f.Frame == frame {
			return f
		}
	}
	t.Fatalf("分析帧中心 %d 不存在（共 %d 帧）", frame, len(frames))
	return RehearsalFrame{}
}

func requireNote(t *testing.T, f RehearsalFrame, want string) {
	t.Helper()
	if f.MIDINote == nil || f.Note != want {
		t.Fatalf("帧 %d：期望音高 %s，实际 note=%q hz=%v", f.Frame, want, f.Note, f.Hz)
	}
}

func requireNoPitch(t *testing.T, f RehearsalFrame) {
	t.Helper()
	if f.MIDINote != nil {
		t.Fatalf("帧 %d：应无音高，实际 %s", f.Frame, f.Note)
	}
}

// TestProofUniqueAlignment：三次短敲击只支持一个整帧落点，B 必须定为 8000。
func TestProofUniqueAlignment(t *testing.T) {
	s, err := proofSession("unique")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	b := s.clips["B"]
	if b.status != "exact" || b.start != 8000 {
		t.Fatalf("B 应唯一落在 8000，实际 status=%s start=%d", b.status, b.start)
	}
	if b.lo != 8000 || b.hi != 8000 {
		t.Fatalf("唯一落点确认后 B 范围应收窄到 8000，实际 %d..%d", b.lo, b.hi)
	}
	a := s.clips["A"]
	c := s.clips["C"]
	if a.start != 0 || c.start != cStartRehearsal {
		t.Fatalf("A/C 起点错误：A=%d C=%d", a.start, c.start)
	}
	s.mu.Unlock()

	// 先选 A：排练帧 12500 的分析中心帧为 12512，来自 A 的零基帧 12512，音高 A4。
	f := findFrame(t, s.frames, 12512)
	if !f.HasSource || f.ClipID != "A" || f.SourceFrame != 12512 {
		t.Fatalf("默认来源应为 A/12512，实际 %+v", f)
	}
	requireNote(t, f, "A4")
	if math.Abs(f.Time-1.564) > 1e-9 {
		t.Fatalf("1.564 秒分析帧时间错误：%v", f.Time)
	}

	// 重叠处改选 B（B 已有落点，允许覆盖）。
	if err := s.setChoice(8000, 16000, "B"); err != nil {
		t.Fatal(err)
	}
	f = findFrame(t, s.frames, 12512)
	if f.ClipID != "B" || f.SourceFrame != 4512 {
		t.Fatalf("改选 B 后应来自 B/4512，实际 %s/%d", f.ClipID, f.SourceFrame)
	}
	requireNote(t, f, "G4")

	// B 覆盖区接缝后的 A4 与 A 的 A4 相连；G4 只存在于 B 局部 3600..6499。
	g4 := s.notes()
	foundG4 := false
	for _, n := range g4 {
		if n.Label == "G4" {
			foundG4 = true
			if n.Start < 1.45 || n.End > 1.82 {
				t.Fatalf("G4 区间异常：%+v", n)
			}
		}
	}
	if !foundG4 {
		t.Fatal("改选 B 后稳定 G4 没有进入结果")
	}

	// 改回 A：A4 再次跨过接缝。
	if err := s.setChoice(8000, 16000, "A"); err != nil {
		t.Fatal(err)
	}
	f = findFrame(t, s.frames, 12512)
	if f.ClipID != "A" || f.Note != "A4" {
		t.Fatalf("改回 A 后应恢复 A4，实际 %s/%s", f.ClipID, f.Note)
	}
}

// TestProofMissingAndSilence：缺录时间轴照常推进、音符不能跨过；C 开头静音有来源。
func TestProofMissingAndSilence(t *testing.T) {
	s, err := proofSession("unique")
	if err != nil {
		t.Fatal(err)
	}

	// 24000..24799 缺录：B 在 24000 结束，C 24800 才开始。
	if s.timeline != cStartRehearsal+len(s.clips["C"].samples) {
		t.Fatalf("时间轴长度异常：%d", s.timeline)
	}
	missing := findFrame(t, s.frames, 24352) // 3.044s 中心
	if missing.HasSource || missing.ClipID != "" || missing.SourceFrame != -1 {
		t.Fatalf("3.044s 应可核对为缺录，实际 %+v", missing)
	}
	requireNoPitch(t, missing)

	// 3.144s 中心 25152：C 局部 352，录到的静音，无音高但有来源。
	silent := findFrame(t, s.frames, 25152)
	if !silent.HasSource || silent.ClipID != "C" || silent.SourceFrame != 352 {
		t.Fatalf("3.144s 应定位 C/352 静音，实际 %+v", silent)
	}
	requireNoPitch(t, silent)
	if !silent.Silent {
		t.Fatalf("C/352 应标记为录到的静音：%+v", silent)
	}

	// 静音之后 C 的 A4 能被分析出来。
	after := findFrame(t, s.frames, 25952) // C 局部 1152，已在 A4 段
	requireNote(t, after, "A4")
	if after.ClipID != "C" || after.SourceFrame != 1152 {
		t.Fatalf("C 段 A4 来源错误：%+v", after)
	}

	// 音符不能跨过缺录：不存在同时覆盖缺录前后的音符区间。
	for _, n := range s.notes() {
		if n.Start < 3.0 && n.End > 3.05 {
			t.Fatalf("音符跨过了缺录段：%+v", n)
		}
	}

	// 试听混音沿原时间轴推进：缺录处为零，C 静音处也为零，时间轴长度不缩水。
	pcm := s.mixdown()
	if len(pcm) != s.timeline {
		t.Fatalf("混音长度 %d != 时间轴 %d", len(pcm), s.timeline)
	}
	for i := 24000; i < 24800; i++ {
		if pcm[i] != 0 {
			t.Fatalf("缺录帧 %d 应为零", i)
		}
	}
	if nonzero := countNonzero(pcm[24800:25600]); nonzero != 0 {
		t.Fatalf("C 开头 800 帧静音应全零，实际 %d 个非零", nonzero)
	}
}

func countNonzero(pcm []int16) int {
	n := 0
	for _, v := range pcm {
		if v != 0 {
			n++
		}
	}
	return n
}

func windowEnergy(pcm []int16) int64 {
	var e int64
	for _, v := range pcm {
		e += int64(v) * int64(v)
	}
	return e
}

// TestProofPeriodicAmbiguity：严格每 8 帧重复时多个落点可解释同一段原声，B 待核。
func TestProofPeriodicAmbiguity(t *testing.T) {
	s, err := proofSession("periodic")
	if err != nil {
		t.Fatal(err)
	}
	b := s.clips["B"]
	if b.status != "pending" || b.start != -1 {
		t.Fatalf("周期对照下 B 应待核，实际 status=%s start=%d", b.status, b.start)
	}
	if len(b.candidates) < 2 {
		t.Fatalf("应存在多个可解释落点，实际 %+v", b.candidates)
	}
	// 待核确认前不能拿它覆盖其他录音。
	if err := s.setChoice(12000, 13000, "B"); err == nil {
		t.Fatal("待核片段 B 不应允许改选覆盖 A")
	}

	// 排练帧 12500 仍取 A（B 没有落点，不提供帧）。
	f := findFrame(t, s.frames, 12512)
	if f.ClipID != "A" || f.Note != "A4" {
		t.Fatalf("B 待核时 12512 应仍取 A/A4，实际 %+v", f)
	}

	// A 结束（16000）到 C 开头（24800）之前没有可用原声：全部缺录。
	for center := 16000 + frameSize/2; center < 24800-frameSize/2; center += proofHop {
		fr := findFrame(t, s.frames, center)
		if fr.HasSource {
			t.Fatalf("帧 %d 在 A 结束后、C 开始前不应有来源", center)
		}
	}

	// 确认 B 从 8008 开始（必须落在可能范围内）。
	if err := s.confirm("B", 8008); err != nil {
		t.Fatal(err)
	}
	if s.clips["B"].status != "exact" || s.clips["B"].start != 8008 {
		t.Fatalf("确认后 B 应锁定 8008，实际 %+v", s.clips["B"])
	}
	// 范围外的落点必须拒绝。
	if err := s.confirm("B", 8000); err == nil {
		t.Fatal("重复确认已锁定片段应报错")
	}

	// 选用 B 后，排练帧 12500 取 B 局部 4492，1.564s 下载行标 B/4504。
	if err := s.setChoice(8008, 24008, "B"); err != nil {
		t.Fatal(err)
	}
	f = findFrame(t, s.frames, 12512)
	if f.ClipID != "B" || f.SourceFrame != 4504 {
		t.Fatalf("确认 8008 并选用 B 后应来自 B/4504，实际 %s/%d", f.ClipID, f.SourceFrame)
	}
	requireNote(t, f, "G4")
	if local := 12500 - 8008; local != 4492 {
		t.Fatalf("排练帧 12500 的 B 局部帧应为 4492，实际 %d", local)
	}

	// 缺录从 24008 开始，C 仍从 24800 开始。
	firstGap := -1
	for rehearsal := 16000; rehearsal < cStartRehearsal; rehearsal++ {
		id, _, has := s.frameSource(rehearsal)
		if has {
			if id == "B" && rehearsal >= 24008 {
				t.Fatalf("B 在 %d 不应再提供帧", rehearsal)
			}
			continue
		}
		firstGap = rehearsal
		break
	}
	if firstGap != 24008 {
		t.Fatalf("缺录应从 24008 开始，实际 %d", firstGap)
	}
	if _, local, has := s.frameSource(24800); !has || local != 0 {
		t.Fatal("C 仍应从 24800 开始提供局部帧 0")
	}
}

// TestListenResumesAtSameRehearsalFrame：暂停位置确认改选后，仍从同一排练位置继续听，
// 且试听、音高结果与逐帧下载使用同一版选源。
func TestListenResumesAtSameRehearsalFrame(t *testing.T) {
	s, err := proofSession("unique")
	if err != nil {
		t.Fatal(err)
	}
	const pauseFrame = 12500
	before := s.mixdown()[pauseFrame:]

	if err := s.setChoice(8000, 16000, "B"); err != nil {
		t.Fatal(err)
	}
	after := s.mixdown()[pauseFrame:]
	if len(before) != len(after) {
		t.Fatalf("改选前后试听长度必须一致：%d != %d", len(before), len(after))
	}
	// 同一排练位置：改选前读 A 的 12500（A4），改选后读 B 的 4500（G4 段内）。
	// 比较暂停位置起一个短窗口的能量，两段音高不同，波形必然不同。
	const window = 320
	if windowEnergy(before[:window]) == windowEnergy(after[:window]) {
		t.Fatal("改选后暂停位置的窗口波形应随来源变化")
	}
	if id, local, ok := s.frameSource(pauseFrame); !ok || id != "B" || local != 4500 {
		t.Fatalf("改选后排练帧 12500 应解析到 B/4500，实际 %s/%d ok=%v", id, local, ok)
	}
	// 同版选源下，逐帧分析中心 12512 与试听样本来自同一段。
	f := findFrame(t, s.frames, 12512)
	if f.ClipID != "B" || f.SourceFrame != 4512 || f.Note != "G4" {
		t.Fatalf("同版选源下分析帧应为 B/4512/G4：%+v", f)
	}
}

// TestRehearsalHTTP 走完整 HTTP 流程，包括试听与逐帧 CSV 来源列。
func TestRehearsalHTTP(t *testing.T) {
	handler := Handler()

	// 建立唯一落点校样。
	body := strings.NewReader(`{"mode":"unique"}`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rehearsal/proof", body))
	if rec.Code != 200 {
		t.Fatalf("proof: HTTP %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Session string         `json:"session"`
		State   rehearsalState `json:"state"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	id := created.Session
	if got := created.State.Clips; len(got) != 3 || got[1].Start != 8000 {
		t.Fatalf("片段状态异常：%+v", got)
	}

	post := func(path, payload string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)))
		return r
	}

	// 暂停在排练帧 12500 改选 B，随后从同一排练位置继续听。
	r := post(fmt.Sprintf("/api/rehearsal/%s/choice", id), `{"from":8000,"to":16000,"clip":"B"}`)
	if r.Code != 200 {
		t.Fatalf("choice: HTTP %d %s", r.Code, r.Body)
	}
	var state rehearsalState
	if err := json.NewDecoder(r.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	row := findFrame(t, state.Frames, 12512)
	if row.ClipID != "B" || row.SourceFrame != 4512 || row.Note != "G4" {
		t.Fatalf("改选后 1.564s 行应为 B/4512/G4：%+v", row)
	}

	listen := httptest.NewRecorder()
	handler.ServeHTTP(listen, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/rehearsal/%s/listen?frame=12500", id), nil))
	if listen.Code != 200 || !bytes.HasPrefix(listen.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("listen: HTTP %d", listen.Code)
	}
	// 从 12500 起渲染，长度 = 时间轴 - 12500，WAV 数据帧数可由容器解析。
	got, err := chunks(listen.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if wantFrames := state.Timeline - 12500; len(got.data)/2 != wantFrames {
		t.Fatalf("试听片段帧数 %d != %d", len(got.data)/2, wantFrames)
	}

	// 逐帧 CSV：1.564 行标 B/4512；3.044 缺录无源；3.144 标 C/352。
	csvRec := httptest.NewRecorder()
	handler.ServeHTTP(csvRec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/rehearsal/%s/frames.csv", id), nil))
	if csvRec.Code != 200 {
		t.Fatalf("csv: HTTP %d", csvRec.Code)
	}
	records, err := csv.NewReader(csvRec.Body).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := records[0]
	if strings.Join(header, ",") != "frame,seconds,clip,srcFrame,hz,note,cents,confidence,status" {
		t.Fatalf("CSV 表头错误：%v", header)
	}
	lookup := map[string][]string{}
	for _, rec := range records[1:] {
		lookup[rec[1]] = rec
	}
	row1564 := lookup["1.564"]
	if row1564[2] != "B" || row1564[3] != "4512" || row1564[5] != "G4" {
		t.Fatalf("1.564 CSV 行错误：%v", row1564)
	}
	row3044 := lookup["3.044"]
	if row3044[2] != "" || row3044[3] != "" || row3044[8] != "missing" {
		t.Fatalf("3.044 应为缺录无源：%v", row3044)
	}
	row3144 := lookup["3.144"]
	if row3144[2] != "C" || row3144[3] != "352" || row3144[5] != "" || row3144[8] != "silence" {
		t.Fatalf("3.144 应为 C/352 静音：%v", row3144)
	}
}

// TestRehearsalHTTPPeriodic 覆盖待核确认的 HTTP 路径与 8008 落点。
func TestRehearsalHTTPPeriodic(t *testing.T) {
	handler := Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rehearsal/proof", strings.NewReader(`{"mode":"periodic"}`)))
	if rec.Code != 200 {
		t.Fatalf("proof periodic: HTTP %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Session string         `json:"session"`
		State   rehearsalState `json:"state"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.State.Clips[1].Status != "pending" || created.State.Clips[1].Start != -1 {
		t.Fatalf("B 应待核：%+v", created.State.Clips[1])
	}
	id := created.Session
	post := func(path, payload string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)))
		return r
	}
	if r := post(fmt.Sprintf("/api/rehearsal/%s/confirm", id), `{"clip":"B","start":9000}`); r.Code != 422 {
		t.Fatalf("范围外确认应被拒绝，实际 HTTP %d", r.Code)
	}
	r := post(fmt.Sprintf("/api/rehearsal/%s/confirm", id), `{"clip":"B","start":8008}`)
	if r.Code != 200 {
		t.Fatalf("confirm: HTTP %d %s", r.Code, r.Body)
	}
	r = post(fmt.Sprintf("/api/rehearsal/%s/choice", id), `{"from":8008,"to":24008,"clip":"B"}`)
	if r.Code != 200 {
		t.Fatalf("choice: HTTP %d %s", r.Code, r.Body)
	}
	var state rehearsalState
	if err := json.NewDecoder(r.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	row := findFrame(t, state.Frames, 12512)
	if row.ClipID != "B" || row.SourceFrame != 4504 || row.Note != "G4" {
		t.Fatalf("8008 落点后 1.564s 应为 B/4504/G4：%+v", row)
	}
}
