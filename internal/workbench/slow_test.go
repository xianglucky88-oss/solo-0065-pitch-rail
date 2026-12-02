package workbench

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// slowTestDecodeMono parses a PCM16 WAV and returns its mono int16 frames and rate.
func slowTestDecodeMono(t *testing.T, wavBytes []byte) ([]int16, int) {
	t.Helper()
	c, err := chunks(wavBytes)
	if err != nil {
		t.Fatalf("chunks: %v", err)
	}
	f, err := format(c)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	le := binary.LittleEndian
	n := len(c.data) / (2 * f.channels)
	out := make([]int16, n)
	if f.channels == 1 {
		for i := range out {
			out[i] = int16(le.Uint16(c.data[2*i:]))
		}
	} else {
		for i := range out {
			l := int(int16(le.Uint16(c.data[2*(2*i):])))
			r := int(int16(le.Uint16(c.data[2*(2*i+1):])))
			out[i] = int16(math.Round(float64(l+r) / 2))
		}
	}
	return out, f.rate
}

// slowTestMeasureFreq scans a Hann-windowed DFT magnitude over [lo,hi] and
// returns the strongest frequency in Hz.
func slowTestMeasureFreq(seg []int16, rate int, lo, hi float64) float64 {
	bestF, bestMag := lo, -1.0
	n := len(seg)
	for f := lo; f <= hi+1e-9; f += 0.05 {
		var re, im float64
		for i, s := range seg {
			w := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n)))
			x := float64(s) / 32768.0 * w
			ang := 2 * math.Pi * f * float64(i) / float64(rate)
			re += x * math.Cos(ang)
			im -= x * math.Sin(ang)
		}
		if mag := math.Hypot(re, im); mag > bestMag {
			bestMag, bestF = mag, f
		}
	}
	return bestF
}

func slowTestCentsOff(measured, target float64) float64 {
	return 1200 * math.Log2(measured/target)
}

func slowTestRMS(seg []int16) float64 {
	var sum float64
	for _, s := range seg {
		x := float64(s) / 32768.0
		sum += x * x
	}
	return math.Sqrt(sum / float64(len(seg)))
}

func slowTestMaxAbs(seg []int16) int {
	m := 0
	for _, s := range seg {
		v := int(s)
		if v < 0 {
			v = -v
		}
		if v > m {
			m = v
		}
	}
	return m
}

// slowTestFirstOnset returns the first frame index (in samples) at which a
// 10 ms analysis window exceeds the RMS threshold, scanning from fromSample.
func slowTestFirstOnset(x []int16, rate, fromSample int, threshold float64) int {
	win := rate / 100 // 10 ms
	hop := rate / 200 // 5 ms
	for at := fromSample; at+win <= len(x); at += hop {
		if slowTestRMS(x[at:at+win]) > threshold {
			return at
		}
	}
	return -1
}

func slowTestMaxAdjDiff(x []int16, cut, halfWindow int) int {
	lo := slowTestMax(0, cut-halfWindow)
	hi := slowTestMin(len(x)-1, cut+halfWindow)
	best := 0
	for n := lo; n < hi; n++ {
		d := slowTestAbs(int(x[n+1]) - int(x[n]))
		if d > best {
			best = d
		}
	}
	return best
}

func slowTestAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func slowTestMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func slowTestMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestSlowDraftAcceptance mirrors every quantitative clause of the task brief
// for the canonical 0.5–2.5 s / 1.5x trial.
func TestSlowDraftAcceptance(t *testing.T) {
	demo := slowDemoRequest()
	src, rate := slowTestDecodeMono(t, demo.WAV)
	if rate != 44100 || len(src) != 176400 {
		t.Fatalf("fixture: rate=%d frames=%d", rate, len(src))
	}

	const a, b, ratio = 22050, 110250, 1.5
	resp, err := buildSlowDraft(StretchRequest{WAV: demo.WAV, StartFrame: a, EndFrame: b, Ratio: ratio})
	if err != nil {
		t.Fatalf("buildSlowDraft: %v", err)
	}
	out, outRate := slowTestDecodeMono(t, resp.WAV)
	if outRate != 44100 {
		t.Fatalf("output rate = %d", outRate)
	}
	if resp.OutputFrames != 220500 || len(out) != 220500 {
		t.Fatalf("output frames = response %d / decoded %d, want 220500", resp.OutputFrames, len(out))
	}
	if resp.StretchFrames != 132300 || resp.SelectedFrames != 88200 {
		t.Fatalf("counts: selected=%d stretch=%d", resp.SelectedFrames, resp.StretchFrames)
	}

	k := resp.StretchFrames
	// Unselected PCM is preserved sample-by-sample (mono path).
	if !bytes.Equal(slowTestInt16Bytes(out[:a]), slowTestInt16Bytes(src[:a])) {
		t.Fatal("prefix PCM not preserved verbatim")
	}
	if !bytes.Equal(slowTestInt16Bytes(out[a+k:]), slowTestInt16Bytes(src[b:])) {
		t.Fatal("suffix PCM not preserved verbatim")
	}

	// Pitch preservation: two sustained tones far from junctions/changes.
	checkTone := func(name string, seg []int16, target float64) {
		t.Helper()
		f := slowTestMeasureFreq(seg, rate, target-12, target+12)
		cents := slowTestCentsOff(f, target)
		t.Logf("%s: measured %.3f Hz (%.2f cents vs %.1f)", name, f, cents, target)
		if math.Abs(cents) > 5 {
			t.Fatalf("%s pitch drift %.2f cents > 5 (measured %.3f)", name, cents, f)
		}
	}
	// 445 Hz inside the stretched head: output 0.70–1.40 s.
	checkTone("445 stretched", out[30870:61740], 445)
	// 445 Hz in the untouched prefix: output 0.10–0.40 s.
	checkTone("445 prefix", out[4410:17640], 445)
	// 392 Hz inside the stretched middle: output 2.15–3.30 s.
	checkTone("392 stretched", out[94815:145530], 392)
	// 392 Hz in the untouched suffix tail: output 3.62–3.86 s.
	checkTone("392 suffix", out[159642:170226], 392)

	// Middle of the mapped silence (source 1.2–1.5 s -> output ~1.55–2.0 s).
	sil := out[72765:83790] // 1.65–1.90 s
	if m := slowTestMaxAbs(sil); m > 8 {
		t.Fatalf("silence middle not quiet: maxAbs=%d rms=%.5f", m, slowTestRMS(sil))
	}

	// Junction continuity at both selection boundaries.
	const half10ms = 441
	dLeft := slowTestMaxAdjDiff(src, a, half10ms)
	crossLeft := slowTestAbs(int(out[a]) - int(out[a-1]))
	ratioLeft := float64(crossLeft) / float64(dLeft)
	t.Logf("left junction: cross=%d localMax=%d ratio=%.3f", crossLeft, dLeft, ratioLeft)
	if ratioLeft > 1.2 {
		t.Fatalf("left junction discontinuity ratio %.3f > 1.2", ratioLeft)
	}
	dRight := slowTestMaxAdjDiff(src, b, half10ms)
	crossRight := slowTestAbs(int(out[a+k]) - int(out[a+k-1]))
	ratioRight := float64(crossRight) / float64(dRight)
	t.Logf("right junction: cross=%d localMax=%d ratio=%.3f", crossRight, dRight, ratioRight)
	if ratioRight > 1.2 {
		t.Fatalf("right junction discontinuity ratio %.3f > 1.2", ratioRight)
	}

	// Event timing in the draft.
	onset392 := slowTestFirstOnset(out, rate, 80000, 0.05) // scan from ~1.81 s
	t392 := float64(onset392) / float64(rate)
	t.Logf("392 onset in draft at %.4f s (want ~2.0)", t392)
	if onset392 < 0 || math.Abs(t392-2.0) > 0.05 {
		t.Fatalf("392 onset %.3f s not near 2.0 s", t392)
	}
	onsetNext := slowTestFirstOnset(out, rate, 180000, 0.05) // scan from ~4.08 s
	tNext := float64(onsetNext) / float64(rate)
	t.Logf("next phrase onset in draft at %.4f s (want 4.3)", tNext)
	if onsetNext < 0 || math.Abs(tNext-4.3) > 0.02 {
		t.Fatalf("next phrase onset %.3f s not near 4.3 s", tNext)
	}
}

// TestSlowDraftEndFramePlusOne moves the end cut one frame later and checks
// the half-up frame accounting and inclusion of the formerly excluded frame.
func TestSlowDraftEndFramePlusOne(t *testing.T) {
	demo := slowDemoRequest()
	src, _ := slowTestDecodeMono(t, demo.WAV)
	const a, b2, ratio = 22050, 110251, 1.5
	resp, err := buildSlowDraft(StretchRequest{WAV: demo.WAV, StartFrame: a, EndFrame: b2, Ratio: ratio})
	if err != nil {
		t.Fatalf("buildSlowDraft: %v", err)
	}
	if resp.SelectedFrames != 88201 || resp.StretchFrames != 132302 {
		t.Fatalf("counts: selected=%d stretch=%d (want 88201/132302)", resp.SelectedFrames, resp.StretchFrames)
	}
	if resp.OutputFrames != 220501 {
		t.Fatalf("output frames = %d, want 220501", resp.OutputFrames)
	}
	out, _ := slowTestDecodeMono(t, resp.WAV)
	if len(out) != 220501 {
		t.Fatalf("decoded frames = %d", len(out))
	}
	k := resp.StretchFrames
	// The formerly excluded end frame src[110250] is now the last selected
	// frame and must be pinned as the final stretched sample.
	if out[a+k-1] != src[110250] {
		t.Fatalf("newly included end frame not anchored: out=%d src=%d", out[a+k-1], src[110250])
	}
	// The preserved suffix now starts at source frame 110251.
	if out[a+k] != src[110251] {
		t.Fatalf("suffix shifted incorrectly: out=%d src=%d", out[a+k], src[110251])
	}
	if !bytes.Equal(slowTestInt16Bytes(out[a+k:]), slowTestInt16Bytes(src[b2:])) {
		t.Fatal("suffix PCM not preserved for +1 cut")
	}
}

func TestSlowDraftValidation(t *testing.T) {
	demo := slowDemoRequest()
	cases := []StretchRequest{
		{WAV: demo.WAV, StartFrame: 22050, EndFrame: 110250, Ratio: 1.24},
		{WAV: demo.WAV, StartFrame: 22050, EndFrame: 110250, Ratio: 2.01},
		{WAV: demo.WAV, StartFrame: 110250, EndFrame: 22050, Ratio: 1.5},
		{WAV: demo.WAV, StartFrame: -1, EndFrame: 100, Ratio: 1.5},
		{WAV: demo.WAV, StartFrame: 0, EndFrame: 176401, Ratio: 1.5},
		{WAV: demo.WAV[:44], StartFrame: 0, EndFrame: 100, Ratio: 1.5},
	}
	for i, req := range cases {
		if _, err := buildSlowDraft(req); err == nil {
			t.Fatalf("case %d accepted invalid request", i)
		}
	}
	// Round-half-up contract.
	if got := roundHalfUp(88201 * 1.5); got != 132302 {
		t.Fatalf("roundHalfUp(132301.5)=%d want 132302", got)
	}
	if got := roundHalfUp(88200 * 1.5); got != 132300 {
		t.Fatalf("roundHalfUp(132300)=%d want 132300", got)
	}
}

func TestSlowHTTPWorkflow(t *testing.T) {
	handler := Handler()
	demo := slowDemoRequest()
	body, err := json.Marshal(StretchRequest{
		WAV:        demo.WAV,
		StartFrame: *demo.StartFrame,
		EndFrame:   *demo.EndFrame,
		Ratio:      *demo.Ratio,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/stretch", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("/api/stretch: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var resp StretchResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.OutputFrames != 220500 || resp.Channels != 1 || resp.Rate != 44100 {
		t.Fatalf("unexpected response map: %+v", resp.TimeMap)
	}
	if len(resp.WAV) < 44 || string(resp.WAV[:4]) != "RIFF" {
		t.Fatal("response wav missing RIFF header")
	}
	// GET /api/slow-demo serves the trial preset with base64 wav.
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/slow-demo", nil))
	if rec2.Code != 200 {
		t.Fatalf("/api/slow-demo: HTTP %d", rec2.Code)
	}
	var preset request
	if err := json.NewDecoder(rec2.Body).Decode(&preset); err != nil {
		t.Fatal(err)
	}
	if preset.StartFrame == nil || *preset.StartFrame != 22050 || preset.EndFrame == nil || *preset.EndFrame != 110250 {
		t.Fatalf("slow demo preset missing cuts: %+v", preset)
	}
	// Bad JSON -> 400, invalid cuts -> 422.
	bad := httptest.NewRecorder()
	handler.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "/api/stretch", bytes.NewBufferString(`{not json`)))
	if bad.Code != 400 {
		t.Fatalf("bad json: HTTP %d", bad.Code)
	}
	invalid, _ := json.Marshal(StretchRequest{WAV: demo.WAV, StartFrame: 1, EndFrame: 0, Ratio: 1.5})
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, "/api/stretch", bytes.NewReader(invalid)))
	if rec3.Code != 422 {
		t.Fatalf("invalid cuts: HTTP %d %s", rec3.Code, rec3.Body.String())
	}
}

// TestSlowDemoAnalysisTable ensures the source pitch analysis of the trial
// still yields the expected note entries (A4 for the sharp 445, G4 for 392).
func TestSlowDemoAnalysisTable(t *testing.T) {
	out, err := run(slowDemoRequest())
	if err != nil {
		t.Fatal(err)
	}
	labels := []string{}
	for _, n := range out.Notes {
		labels = append(labels, n.Label)
		t.Logf("note %s %.3f–%.3f bias=%.2f cents", n.Label, n.Start, n.End, n.Bias)
	}
	foundG4, foundA4 := false, false
	for _, l := range labels {
		if l == "G4" {
			foundG4 = true
		}
		if l == "A4" {
			foundA4 = true
		}
	}
	if !foundG4 || !foundA4 {
		t.Fatalf("pitch table missing G4/A4: %v", labels)
	}
}

// slowTestInt16Bytes reinterprets an int16 slice as little-endian bytes for equality.
func slowTestInt16Bytes(x []int16) []byte {
	b := make([]byte, 2*len(x))
	for i, v := range x {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return b
}
