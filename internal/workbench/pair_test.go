package workbench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlignPhraseIsUnique(t *testing.T) {
	res, err := runPair(phraseDemo())
	if err != nil {
		t.Fatal(err)
	}
	if res.Pending || len(res.Selected.Matches) != 3 {
		t.Fatalf("phrase pairing: %+v", res)
	}
	take, two := res.Takes[0], res.Takes[1]
	if len(take.Notes) != 4 || len(two.Notes) != 3 {
		t.Fatalf("notes: %+v / %+v", take.Notes, two.Notes)
	}
	// Order is preserved and the earlier A4 of take 1 has no partner while the
	// E5 and the later A4 each do.
	want := []noteMatch{{1, 0}, {2, 1}, {3, 2}}
	for i, m := range res.Selected.Matches {
		if m != want[i] {
			t.Fatalf("match %d: %+v", i, m)
		}
	}
	if len(res.Selected.OmittedA) != 1 || res.Selected.OmittedA[0] != 0 || len(res.Selected.OmittedB) != 0 {
		t.Fatalf("omissions: %+v", res.Selected)
	}
	if take.Notes[1].Label != "E5" || two.Notes[0].Label != "E5" {
		t.Fatalf("E5 anchor: %+v / %+v", take.Notes, two.Notes)
	}
	// Each take keeps its own baseline: the same A4 shows +12 against 440 Hz
	// and -8 against 442 Hz, each within 5 cents of the true offset.
	firstA4, laterA4 := take.Notes[0].Bias, take.Notes[2].Bias
	laterB4 := two.Notes[1].Bias
	if d := laterA4 - 12; d < -5 || d > 5 {
		t.Fatalf("first take A4: %+v", laterA4)
	}
	if d := laterB4 - (-8); d < -5 || d > 5 {
		t.Fatalf("second take A4: %+v", laterB4)
	}
	if d := firstA4 - 12; d < -5 || d > 5 {
		t.Fatalf("first take earlier A4: %+v", firstA4)
	}
	if !(laterB4 < 0 && laterA4 > 0) {
		t.Fatalf("baselines were mixed: %v %v", laterA4, laterB4)
	}
	if two.Notes[1].End-two.Notes[1].Start <= take.Notes[2].End-take.Notes[2].Start {
		t.Fatalf("later A4 not stretched in take 2: %+v", two.Notes[1])
	}
	if two.Notes[2].Start-two.Notes[1].End <= take.Notes[3].Start-take.Notes[2].End {
		t.Fatalf("rest before cadence not lengthened: %+v", two.Notes)
	}
}

func TestAlignControlIsPending(t *testing.T) {
	res, err := runPair(controlDemo())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pending || len(res.Options) < 2 {
		t.Fatalf("control should stay pending: %+v", res.Options)
	}
	if len(res.Pairs) != 0 || res.Selected != nil {
		t.Fatalf("pending result must not present a chosen pairing: %+v", res.Pairs)
	}
	a := res.Takes[0].Notes
	if len(a) != 3 || a[0].Label != "A4" || a[1].Label != "A4" {
		t.Fatalf("control take 1: %+v", a)
	}
	if d := a[0].Bias - a[1].Bias; d < -5 || d > 5 {
		t.Fatalf("the two A4s should sound the same: %+v", a)
	}
	b := res.Takes[1].Notes
	if len(b) != 2 || b[0].Label != "A4" {
		t.Fatalf("control take 2: %+v", b)
	}
	// Both readings pair the same single A4 with a different first-take A4 and
	// keep the cadence fixed, so the durations and rests fit either story.
	if res.Options[0].Matches[1] != res.Options[1].Matches[1] {
		t.Fatalf("cadence should be fixed: %+v", res.Options)
	}
	if res.Options[0].Matches[0].A == res.Options[1].Matches[0].A {
		t.Fatalf("both readings pair the same A4: %+v", res.Options)
	}
}

func TestMappingResolvesAndValidates(t *testing.T) {
	res, err := runPair(controlDemo())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Options) != 2 {
		t.Fatalf("want two readings, got %+v", res.Options)
	}
	chosen := res.Options[1].Matches
	mapping := make([][2]int, len(chosen))
	for i, m := range chosen {
		mapping[i] = [2]int{m.A, m.B}
	}
	out, err := runPair(pairRequest{Takes: controlDemo().Takes, Mapping: mapping})
	if err != nil {
		t.Fatal(err)
	}
	if out.Pending || len(out.Pairs) != len(mapping) || out.Pairs[0].A != chosen[0].A {
		t.Fatalf("mapping not honoured: %+v", out)
	}
	if _, err := runPair(pairRequest{Takes: controlDemo().Takes, Mapping: [][2]int{{1, 1}, {0, 0}}}); err == nil {
		t.Fatal("out-of-order mapping accepted")
	}
	if _, err := runPair(pairRequest{Takes: controlDemo().Takes, Mapping: [][2]int{{0, 0}, {0, 1}}}); err == nil {
		t.Fatal("repeated note accepted")
	}
	if _, err := runPair(pairRequest{Takes: controlDemo().Takes, Mapping: [][2]int{{9, 0}}}); err == nil {
		t.Fatal("out-of-range note accepted")
	}
}

func TestPairHTTP(t *testing.T) {
	sample, err := json.Marshal(phraseDemo())
	if err != nil {
		t.Fatal(err)
	}
	check := func(path string) {
		response := httptest.NewRecorder()
		Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != 200 {
			t.Fatalf("%s: HTTP %d", path, response.Code)
		}
		var req pairRequest
		if err := json.Unmarshal(response.Body.Bytes(), &req); err != nil || len(req.Takes) != 2 {
			t.Fatalf("%s: %v", path, err)
		}
	}
	check("/api/pair/demo")
	check("/api/pair/control")
	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/pair", strings.NewReader(string(sample))))
	if response.Code != 200 {
		t.Fatalf("pair: HTTP %d %s", response.Code, response.Body)
	}
	var out pairResult
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Pending || len(out.Pairs) != 3 {
		t.Fatalf("unexpected pair result: %+v", out)
	}
	bad := httptest.NewRecorder()
	Handler().ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/pair", strings.NewReader(`{"takes":[]}`)))
	if bad.Code != 422 {
		t.Fatalf("empty takes: HTTP %d", bad.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(sample, &body); err != nil {
		t.Fatal(err)
	}
	body["unexpected"] = true
	unknown, _ := json.Marshal(body)
	bad = httptest.NewRecorder()
	Handler().ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/pair", strings.NewReader(string(unknown))))
	if bad.Code != 400 {
		t.Fatalf("unknown field: HTTP %d", bad.Code)
	}
}
