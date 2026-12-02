package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCalibrationHTTPWorkflow(t *testing.T) {
	handler := Handler()
	req := calibratedRequest(t)
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	if response.Code != 200 {
		t.Fatalf("calibrated run: HTTP %d %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.Calibrated || len(out.Anchors) != 3 {
		t.Fatalf("响应缺少校正信息: %+v", out)
	}
	if len(out.Frames) == 0 || out.Frames[0].SourceStart != 0 {
		t.Fatalf("帧未携带原 WAV 样点: %+v", out.Frames[:1])
	}
	if len(out.Notes) == 0 {
		t.Fatal("未检测到音符")
	}
	for _, n := range out.Notes {
		if n.SourceStart < 0 || n.SourceStart >= 16000 {
			t.Fatalf("音符试听样点越界: %+v", n)
		}
	}

	// 无法用于校正的记录必须返回明确错误，不能静默外推。
	bad := req
	bad.Anchors = []Anchor{{0, 0}, {7900, 1.0}, {12000, 1.6}}
	raw, _ := json.Marshal(bad)
	rejected := httptest.NewRecorder()
	handler.ServeHTTP(rejected, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(raw)))
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("未覆盖片尾的记录应被拒绝，HTTP %d", rejected.Code)
	}
	var errBody map[string]string
	if err := json.NewDecoder(rejected.Body).Decode(&errBody); err != nil || errBody["error"] == "" {
		t.Fatalf("拒绝响应缺少原因说明: %s", rejected.Body)
	}

	// 关闭校时后同一源文件按原标称口径分析：没有 anchors，帧时间为标称秒。
	off := req
	off.Calibrated = false
	off.Anchors = nil
	raw, _ = json.Marshal(off)
	nominal := httptest.NewRecorder()
	handler.ServeHTTP(nominal, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(raw)))
	if nominal.Code != 200 {
		t.Fatalf("nominal run: HTTP %d %s", nominal.Code, nominal.Body)
	}
	var nominalOut result
	if err := json.NewDecoder(nominal.Body).Decode(&nominalOut); err != nil {
		t.Fatal(err)
	}
	if nominalOut.Calibrated || nominalOut.Anchors != nil || nominalOut.NominalHz != 8000 {
		t.Fatalf("关闭校时后的响应口径错误: %+v", nominalOut)
	}
}
