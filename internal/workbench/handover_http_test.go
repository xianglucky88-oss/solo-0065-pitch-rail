package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func postJSON(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)))
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(dst); err != nil {
		t.Fatalf("decode response (HTTP %d): %v; body=%s", rec.Code, err, rec.Body.String()[:min(300, rec.Body.Len())])
	}
}

func TestHandoverHTTPLifecycle(t *testing.T) {
	handler := Handler()
	bundle, err := BuildScenario()
	if err != nil {
		t.Fatal(err)
	}

	// 场景夹具端点。
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/handover/scenario", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scenario: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var scenarioDTO ScenarioBundle
	decodeBody(t, rec, &scenarioDTO)
	if scenarioDTO.MainComplete == nil || len(scenarioDTO.MainComplete.Windows) != 3 {
		t.Fatalf("scenario bundle incomplete: %+v", scenarioDTO.MainComplete)
	}

	// 发件：构建主件。
	buildReq := BuildRequest{
		WAV:        bundle.WAV,
		A4:         bundle.Settings.A4,
		Low:        bundle.Settings.Low,
		High:       bundle.Settings.High,
		Threshold:  bundle.Settings.Threshold,
		HopMS:      bundle.Settings.HopMS,
		Selections: bundle.Selections,
	}
	rec = postJSON(t, handler, "/api/handover/build", buildReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("build: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var built BuildResponse
	decodeBody(t, rec, &built)
	if built.Handover.Format != HandoverFormat || len(built.Handover.Windows) != 3 || len(built.Windows) != 3 {
		t.Fatalf("unexpected build response: %+v", built.Handover)
	}

	// 接手复查完整主件：三窗就绪。
	rec = postJSON(t, handler, "/api/handover/review", built.Handover)
	if rec.Code != http.StatusOK {
		t.Fatalf("review complete: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var review Review
	decodeBody(t, rec, &review)
	if review.ReadyCount != 3 || review.Plan.Breakpoint != nil {
		t.Fatalf("complete review should have 3 ready and no breakpoint: %+v", review)
	}

	// 缺共用帧主件：前两窗缺证，第三窗就绪，断点 54000。
	rec = postJSON(t, handler, "/api/handover/review", bundle.MainMissingShared)
	if rec.Code != http.StatusOK {
		t.Fatalf("review missing-shared: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var missingReview Review
	decodeBody(t, rec, &missingReview)
	if missingReview.Windows[0].Status != WindowMissingSamples ||
		len(missingReview.Windows[0].Missing) != 1 || missingReview.Windows[0].Missing[0] != 54000 {
		t.Fatalf("window1 should miss [54000]: %+v", missingReview.Windows[0])
	}
	if missingReview.Windows[1].Status != WindowMissingSamples ||
		missingReview.Windows[2].Status != WindowReady {
		t.Fatalf("window2 missing / window3 ready expected: %+v", missingReview.Windows)
	}
	if missingReview.Plan.Breakpoint == nil || *missingReview.Plan.Breakpoint != 54000 {
		t.Fatalf("breakpoint should be 54000: %+v", missingReview.Plan.Breakpoint)
	}

	// 错批恢复件：409 batch-mismatch。
	rec = postJSON(t, handler, "/api/handover/apply", applyRecoveryRequest{
		Handover: *bundle.MainMissingShared,
		Recovery: *bundle.RecoveryWrong,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("wrong batch apply: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var mismatch map[string]string
	decodeBody(t, rec, &mismatch)
	if mismatch["code"] != "batch-mismatch" {
		t.Fatalf("expected batch-mismatch code, got %+v", mismatch)
	}

	// 正确恢复件：200 且三窗恢复。
	rec = postJSON(t, handler, "/api/handover/apply", applyRecoveryRequest{
		Handover: *bundle.MainMissingShared,
		Recovery: *bundle.RecoveryShared,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("correct apply: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var applied applyRecoveryResponse
	decodeBody(t, rec, &applied)
	if applied.Report == nil || len(applied.Report.Applied) != 1 || applied.Report.Applied[0] != 54000 {
		t.Fatalf("unexpected apply report: %+v", applied.Report)
	}
	if applied.Review.ReadyCount != 3 {
		t.Fatalf("after recovery all windows ready: %+v", applied.Review.Windows)
	}
	for i, wr := range applied.Review.Windows {
		if wr.Result == nil || wr.Result.Hz == nil {
			t.Fatalf("window %d has no recomputed voiced result", i+1)
		}
	}

	// 单独点听：第三窗（401）返回原格式 WAV；缺证的第 71 帧返回 409。
	rec = postJSON(t, handler, "/api/handover/audition", auditionRequest{
		Handover: *bundle.MainMissingShared, FrameIndex: 401,
	})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "audio/wav" {
		t.Fatalf("audition w3: HTTP %d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("RIFF")) || rec.Body.Len() != 44+(302747-300629)*4 {
		t.Fatalf("audition w3 WAV size/header wrong: len=%d", rec.Body.Len())
	}
	rec = postJSON(t, handler, "/api/handover/audition", auditionRequest{
		Handover: *bundle.MainMissingShared, FrameIndex: 71,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("audition missing window should be 409, got %d", rec.Code)
	}

	// 恢复件构建端点。
	rec = postJSON(t, handler, "/api/handover/recovery", RecoveryRequest{
		WAV: bundle.WAV, BatchID: bundle.MainComplete.BatchID, Positions: []int{54000},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("recovery build: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var rec2 Recovery
	decodeBody(t, rec, &rec2)
	if len(rec2.Frames) != 1 || rec2.Frames[0].Position != 54000 || len(rec2.Frames[0].PCM) == 0 {
		t.Fatalf("bad recovery: %+v", rec2)
	}

	// 非法 JSON / 未知格式由复查端点拒绝。
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/handover/review",
		bytes.NewBufferString(`{"format":"nope"}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad handover review: HTTP %d", rec.Code)
	}
}

func TestHandoverUIAssetsServed(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/handover.js", "/review_player.js", "/play_plan.js", "/pcm_codec.js", "/track_view.js", "/handover_api.js"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d len=%d", path, rec.Code, rec.Body.Len())
		}
	}
}
