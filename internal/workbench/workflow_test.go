package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPWorkflow(t *testing.T) {
	handler := Handler()
	for _, path := range []string{"/", "/app.js", "/api/demo"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != 200 || response.Body.Len() == 0 {
			t.Fatalf("%s: HTTP %d", path, response.Code)
		}
	}
	sample, err := json.Marshal(demo())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(sample)))
	if response.Code != 200 {
		t.Fatalf("run: HTTP %d %s", response.Code, response.Body)
	}
	var out result
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Frames) < 65 || len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" || !bytes.HasPrefix(out.CSV, []byte("seconds,hz,")) {
		t.Fatalf("unexpected notes: %+v", out.Notes)
	}
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewBufferString(`{"unexpected":true}`)))
	if bad.Code != 400 {
		t.Fatalf("invalid input: HTTP %d", bad.Code)
	}
}

func TestSilenceAndCorruptWave(t *testing.T) {
	r := demo()
	r.WAV = wave(make([]int16, 8000), 8000)
	out, err := run(r)
	if err != nil || len(out.Notes) != 0 {
		t.Fatalf("silence: %v %+v", err, out.Notes)
	}
	r.WAV = r.WAV[:22]
	if _, err := run(r); err == nil {
		t.Fatal("truncated WAV accepted")
	}
}
