package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 任务主叙述：同一份初始估计 → 甲从长音尾端划出短音，乙订正远处音名 →
// 两项互不相交，必须能一起接收。
func TestApprovalFlow_CleanMergeReceivesBoth(t *testing.T) {
	sc, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}
	mr, err := mergeDrafts(MergeRequest{Drafts: []Draft{sc.DraftA, sc.DraftB}, WAV: sc.WAV})
	if err != nil {
		t.Fatalf("clean merge: %v", err)
	}
	if !mr.Ready || len(mr.Conflicts) != 0 {
		t.Fatalf("clean merge should be ready without conflicts: ready=%v conflicts=%d", mr.Ready, len(mr.Conflicts))
	}
	if len(mr.Accepted) != 3 {
		t.Fatalf("expected 3 merged intervals (long remainder, tail split, distant renamed), got %d: %+v", len(mr.Accepted), mr.Accepted)
	}
	var tail, longRemainder, distant *ApprovedSegment
	for i := range mr.Accepted {
		s := &mr.Accepted[i]
		switch {
		case absFloat(s.Start-sc.SplitAt) <= 1e-6 && absFloat(s.End-sc.ConflictRange.End) <= 1e-6:
			tail = s
		case absFloat(s.End-sc.SplitAt) <= 1e-6 && s.Label == "A4":
			longRemainder = s
		case s.Label == "G♯4":
			distant = s
		}
	}
	if tail == nil || longRemainder == nil || distant == nil {
		t.Fatalf("missing expected segments: tail=%v long=%v distant=%v", tail, longRemainder, distant)
	}
	if tail.End-tail.Start < 0.15 || tail.Frames < 4 {
		t.Fatalf("split tail should be a real short note with valid frames: %+v", tail)
	}
	if tail.Cents == nil || absFloat(*tail.Cents) > 10 {
		t.Fatalf("tail cents should be computed vs A4 and near zero, got %v", tail.Cents)
	}
	if distant.Cents == nil {
		t.Fatal("corrected distant note must have approved cents")
	}
	// 原估计是 G4(392Hz)，正确目标是 G♯4 → 音分应约 -100。
	if *distant.Cents > -80 || *distant.Cents < -120 {
		t.Fatalf("distant cents vs G♯4 target should be about -100, got %.2f", *distant.Cents)
	}
	if distant.Frames != approvalScenarioValidFrames(sc, 1) {
		t.Fatalf("distant should attribute all %d valid frames, got %d", approvalScenarioValidFrames(sc, 1), distant.Frames)
	}
}

func approvalScenarioValidFrames(sc Scenario, idx int) int {
	n := sc.Notes[idx]
	c := 0
	for _, f := range sc.Pack.Frames {
		if f.Hz != nil && f.Time >= n.Start-1e-6 && f.Time <= n.End+1e-6 {
			c++
		}
	}
	return c
}

// 冲突变体：乙改的正是甲划出的尾段 → 给出共同受影响范围；未裁决前该段
// 不形成核准值，其他区间仍可用；裁决后才生成该段核准值，音分按所选目标算。
func TestApprovalFlow_ConflictGatedUntilChoice(t *testing.T) {
	sc, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}
	mr, err := mergeDrafts(MergeRequest{Drafts: []Draft{sc.DraftA, sc.ConflictDraftB}, WAV: sc.WAV})
	if err != nil {
		t.Fatalf("conflict merge: %v", err)
	}
	if mr.Ready || len(mr.Conflicts) != 1 {
		t.Fatalf("expected exactly one pending conflict, ready=%v conflicts=%d", mr.Ready, len(mr.Conflicts))
	}
	c := mr.Conflicts[0]
	if absFloat(c.Range.Start-sc.ConflictRange.Start) > 1e-6 || absFloat(c.Range.End-sc.ConflictRange.End) > 1e-6 {
		t.Fatalf("conflict range must be the common affected range %+v, got %+v", sc.ConflictRange, c.Range)
	}
	if c.Kind != ConflictLabel || len(c.Options) != 2 {
		t.Fatalf("unexpected conflict: %+v", c)
	}
	// 未裁决：冲突范围内不得出现任何已成立区间。
	for _, s := range mr.Accepted {
		if s.Start < c.Range.End-1e-6 && s.End > c.Range.Start+1e-6 {
			t.Fatalf("conflict range must stay empty before decision, but segment %+v overlaps", s)
		}
	}
	// 其他已核准区间仍可用：长音剩余段 A4 与远处 G4。
	labels := map[string]bool{}
	for _, s := range mr.Accepted {
		labels[s.Label] = true
		if s.Cents == nil {
			t.Fatalf("other interval %s should keep computed cents", s.Label)
		}
	}
	if !labels["A4"] || !labels["G4"] || len(mr.Accepted) != 2 {
		t.Fatalf("other approved intervals must remain usable: %+v", mr.Accepted)
	}

	// 选择甲：尾段维持 A4 核准值。
	resA, err := mergeDrafts(MergeRequest{
		Drafts: []Draft{sc.DraftA, sc.ConflictDraftB}, WAV: sc.WAV,
		Resolutions: []Resolution{{ConflictID: c.ID, Choice: "a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !resA.Ready || len(resA.Conflicts) != 0 || len(resA.Resolved) != 1 {
		t.Fatalf("choice a should resolve: ready=%v conflicts=%d resolved=%d", resA.Ready, len(resA.Conflicts), len(resA.Resolved))
	}
	resolvedA := resA.Resolved[0]
	if resolvedA.Label != "A4" || resolvedA.Status != "resolved" || resolvedA.Cents == nil || absFloat(*resolvedA.Cents) > 10 {
		t.Fatalf("choice a segment wrong: %+v", resolvedA)
	}

	// 选择乙：尾段核准为 A♯4，音分相对 A♯4 目标约 -100。
	resB, err := mergeDrafts(MergeRequest{
		Drafts: []Draft{sc.DraftA, sc.ConflictDraftB}, WAV: sc.WAV,
		Resolutions: []Resolution{{ConflictID: c.ID, Choice: "b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolvedB := resB.Resolved[0]
	if resolvedB.Label != "A♯4" || resolvedB.Cents == nil || *resolvedB.Cents < -120 || *resolvedB.Cents > -80 {
		t.Fatalf("choice b segment wrong: %+v", resolvedB)
	}
	// 最终表包含全部三段。
	if len(resB.Accepted) != 3 {
		t.Fatalf("final accepted should have 3 segments, got %d", len(resB.Accepted))
	}
}

// 源录音样点不同，即便文件同名也不能套用旧稿。
func TestApprovalFlow_SourceFingerprintBindsSamples(t *testing.T) {
	demoReq := demo()
	info1, err := sourceInfoFromWAV(demoReq.WAV, "lesson.wav")
	if err != nil {
		t.Fatal(err)
	}
	other := wave(make([]int16, 8000), 8000) // 1 秒静音、同名
	info2, err := sourceInfoFromWAV(other, "lesson.wav")
	if err != nil {
		t.Fatal(err)
	}
	if info1.Name == info2.Name && info1.Fingerprint == info2.Fingerprint {
		t.Fatal("same filename with different samples must produce different fingerprints")
	}
	if info1.Fingerprint == info2.Fingerprint {
		t.Fatal("fingerprints must differ for different samples")
	}
	// 同样样点、不同文件名 → 视为同一源录音。
	info3, err := sourceInfoFromWAV(append([]byte(nil), demoReq.WAV...), "别的名字.wav")
	if err != nil {
		t.Fatal(err)
	}
	if info3.Fingerprint != info1.Fingerprint {
		t.Fatal("identical samples should share fingerprint regardless of filename")
	}

	sc, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}
	_, err = mergeDrafts(MergeRequest{Drafts: []Draft{sc.DraftA, sc.DraftB}, WAV: other})
	var mismatch *sourceMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected SOURCE_MISMATCH error, got %v", err)
	}

	// HTTP 层应返回 422 与 code=SOURCE_MISMATCH。
	body, _ := json.Marshal(MergeRequest{Drafts: []Draft{sc.DraftA, sc.DraftB}, WAV: other})
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/review/merge", bytes.NewReader(body)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch HTTP status = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["code"] != "SOURCE_MISMATCH" {
		t.Fatalf("expected code SOURCE_MISMATCH, got %s", payload["code"])
	}
}

// 最终归属区间内没有有效估计帧时，核准音分留空（null），帧数为 0。
func TestApprovalFlow_CentsBlankWithoutFrames(t *testing.T) {
	sc, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}
	// 演示录音 0.90–1.06s 为静音缺口，取其中一段完全落在零样点区。
	seg, err := enrichSegment(SegmentInput{Label: "A4", Start: 0.925, End: 1.015}, sc.Pack.Frames, sc.Pack.Params, sc.Pack.Source.Duration, 0)
	if err != nil {
		t.Fatal(err)
	}
	if seg.Cents != nil {
		t.Fatalf("cents must be null without valid frames, got %.2f", *seg.Cents)
	}
	if seg.Frames != 0 {
		t.Fatalf("valid frames must be 0, got %d (all=%d)", seg.Frames, seg.AllFrames)
	}
	// 对照：同一缺口上的自定义冲突裁决经合并后也应留空。
	mr, err := mergeDrafts(MergeRequest{
		Drafts: []Draft{sc.DraftA, sc.ConflictDraftB}, WAV: sc.WAV,
		Resolutions: []Resolution{{ConflictID: "conflict-1", Choice: "custom", Label: "C5", Start: 0.925, End: 1.015}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range mr.Resolved {
		if s.Label == "C5" {
			found = true
			if s.Cents != nil || s.Frames != 0 {
				t.Fatalf("custom silent resolution must have blank cents: %+v", s)
			}
		}
	}
	if !found {
		t.Fatal("custom resolution segment missing")
	}
}

// 两份稿子若不是从同一份初始估计生成，合并必须拒绝。
func TestApprovalFlow_MergeRejectsDifferentBase(t *testing.T) {
	sc, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}
	sc.DraftB.Frames = sc.DraftB.Frames[:8]
	_, err = mergeDrafts(MergeRequest{Drafts: []Draft{sc.DraftA, sc.DraftB}, WAV: sc.WAV})
	var baseErr *baseMismatchError
	if !errors.As(err, &baseErr) {
		t.Fatalf("expected BASE_MISMATCH, got %v", err)
	}
}

func TestApprovalFlow_ParseNoteLabel(t *testing.T) {
	cases := map[string]int{
		"A4": 69, "G4": 67, "C♯4": 61, "C#4": 61, "Db4": 61,
		"Bb3": 58, "A♯4": 70, "C0": 12, "B7": 107,
	}
	for label, want := range cases {
		got, err := parseNoteLabel(label)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got != want {
			t.Fatalf("%s => midi %d, want %d", label, got, want)
		}
	}
	if _, err := parseNoteLabel("H4"); err == nil {
		t.Fatal("invalid note label accepted")
	}
}

// HTTP 端到端：场景接口、建稿、音分重算、合并裁决。
func TestApprovalFlow_HTTPEndToEnd(t *testing.T) {
	h := Handler()
	// GET scenario
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/review/scenario", nil))
	if rec.Code != 200 {
		t.Fatalf("scenario: %d %s", rec.Code, rec.Body.String())
	}
	var sc Scenario
	if err := json.NewDecoder(rec.Body).Decode(&sc); err != nil {
		t.Fatal(err)
	}
	if len(sc.DraftA.Segments) != 3 || len(sc.ConflictDraftB.Segments) != 3 {
		t.Fatalf("scenario drafts segments: A=%d CB=%d", len(sc.DraftA.Segments), len(sc.ConflictDraftB.Segments))
	}

	// POST /api/review/draft
	draftReq := DraftRequest{
		Teacher: "接口测试老师", Name: "lesson.wav", Pack: &sc.Pack,
		Segments: []SegmentInput{{Label: "A4", Start: sc.SplitAt, End: sc.ConflictRange.End, Kind: "split"}},
	}
	body, _ := json.Marshal(draftReq)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/review/draft", bytes.NewReader(body)))
	if rec2.Code != 200 {
		t.Fatalf("draft: %d %s", rec2.Code, rec2.Body.String())
	}
	var draft Draft
	if err := json.NewDecoder(rec2.Body).Decode(&draft); err != nil {
		t.Fatal(err)
	}
	if draft.Format != DraftFormat || len(draft.Segments) != 1 || draft.Segments[0].Cents == nil {
		t.Fatalf("bad draft: %+v", draft)
	}

	// POST /api/review/enrich 对空帧区间返回 null 音分
	enrichBody, _ := json.Marshal(EnrichRequest{
		Params: sc.Pack.Params, Frames: sc.Pack.Frames, Duration: sc.Pack.Source.Duration,
		Segments: []SegmentInput{{Label: "C5", Start: 0.925, End: 1.015}},
	})
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, "/api/review/enrich", bytes.NewReader(enrichBody)))
	if rec3.Code != 200 {
		t.Fatalf("enrich: %d %s", rec3.Code, rec3.Body.String())
	}
	var enriched struct {
		Segments []ApprovedSegment `json:"segments"`
	}
	if err := json.NewDecoder(rec3.Body).Decode(&enriched); err != nil {
		t.Fatal(err)
	}
	if len(enriched.Segments) != 1 || enriched.Segments[0].Cents != nil {
		t.Fatalf("silent segment should have null cents: %+v", enriched.Segments)
	}

	// 合并 + 裁决走 HTTP
	mergeBody, _ := json.Marshal(MergeRequest{
		WAV: sc.WAV, Drafts: []Draft{sc.DraftA, sc.ConflictDraftB},
		Resolutions: []Resolution{{ConflictID: "conflict-1", Choice: "b"}},
	})
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, httptest.NewRequest(http.MethodPost, "/api/review/merge", bytes.NewReader(mergeBody)))
	if rec4.Code != 200 {
		t.Fatalf("merge resolve: %d %s", rec4.Code, rec4.Body.String())
	}
	var mr MergeResult
	if err := json.NewDecoder(rec4.Body).Decode(&mr); err != nil {
		t.Fatal(err)
	}
	if !mr.Ready || len(mr.Accepted) != 3 || len(mr.Resolved) != 1 {
		t.Fatalf("resolved merge over HTTP wrong: ready=%v accepted=%d resolved=%d", mr.Ready, len(mr.Accepted), len(mr.Resolved))
	}
}

// 非法 JSON / 未知字段仍被拒绝，保持接口严格性。
func TestApprovalFlow_HTTPRejectsBadRequest(t *testing.T) {
	h := Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/review/merge", bytes.NewBufferString(`{"drafts":[],"bogus":1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("strict decode: HTTP %d", rec.Code)
	}
}
