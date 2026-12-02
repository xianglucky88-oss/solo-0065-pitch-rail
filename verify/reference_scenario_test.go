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

type frameJSON struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
}

type referenceSegmentJSON struct {
	Label string  `json:"label"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	MIDI  int     `json:"midi"`
	Hz    float64 `json:"hz"`
}

type noteJSON struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`
	MIDI   int     `json:"midi"`
	RefHz  float64 `json:"refHz"`
}

type referenceResultJSON struct {
	Frames       []frameJSON            `json:"frames"`
	Notes        []noteJSON             `json:"notes"`
	CSV          []byte                 `json:"csv"`
	A4           float64                `json:"a4"`
	Rate         int                    `json:"rate"`
	Channels     int                    `json:"channels"`
	Duration     float64                `json:"duration"`
	Reference    []referenceSegmentJSON `json:"reference"`
	ReferenceWAV []byte                 `json:"referenceWav"`
}

// tuningFixture renders a 44.1 kHz mono recording matching the described
// verification material: sustained A4 with noticeable intonation wobble, a
// short rest, then sustained G4. It is independent of the app's demo.
func tuningFixture(t *testing.T) []byte {
	t.Helper()
	const rate = 44100
	const duration = 2.4
	const detune = .004
	n := int(duration * rate)
	samples := make([]int16, n)
	phase := 0.0
	for i := 0; i < n; i++ {
		tt := float64(i) / rate
		f := 0.0
		switch {
		case tt >= .20 && tt <= 1.10:
			f = 440
		case tt >= 1.30 && tt <= 2.20:
			f = 392
		}
		if f == 0 {
			continue
		}
		fade := .03
		env := 1.0
		if tt < .20+fade {
			env = math.Min(env, (tt-.20)/fade)
		}
		if tt > 1.10-fade && tt <= 1.10 {
			env = math.Min(env, (1.10-tt)/fade)
		}
		if tt >= 1.30 && tt < 1.30+fade {
			env = math.Min(env, (tt-1.30)/fade)
		}
		if tt > 2.20-fade && tt <= 2.20 {
			env = math.Min(env, (2.20-tt)/fade)
		}
		env = math.Max(0, env)
		inst := f * (1 + detune*math.Sin(2*math.Pi*4.5*tt))
		phase += 2 * math.Pi * inst / rate
		samples[i] = int16(env * 11000 * math.Sin(phase))
	}
	return encodeMonoWAV(samples, rate)
}

func encodeMonoWAV(samples []int16, rate int) []byte {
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

func postReferenceRun(t *testing.T, wav []byte, a4 float64) referenceResultJSON {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"wav":       base64.StdEncoding.EncodeToString(wav),
		"a4":        a4,
		"low":       80.0,
		"high":      900.0,
		"threshold": .74,
		"hopMs":     20,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("POST /api/run: HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out referenceResultJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func decodeRefSamples(t *testing.T, wav []byte) ([]int16, int) {
	t.Helper()
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("reference WAV container invalid")
	}
	le := binary.LittleEndian
	rate := int(le.Uint32(wav[24:]))
	if le.Uint16(wav[20:]) != 1 || le.Uint16(wav[22:]) != 1 || le.Uint16(wav[34:]) != 16 {
		t.Fatalf("reference WAV must be mono PCM16")
	}
	size := int(le.Uint32(wav[40:]))
	out := make([]int16, size/2)
	for i := range out {
		out[i] = int16(le.Uint16(wav[44+i*2:]))
	}
	return out, rate
}

func rmsRange(samples []int16, rate int, t0, t1 float64) float64 {
	sum := 0.0
	n := 0
	for i := int(t0 * float64(rate)); i < int(t1*float64(rate)) && i < len(samples); i++ {
		v := float64(samples[i]) / 32768
		sum += v * v
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(n))
}

func TestTuningReferenceFollows44kRecording(t *testing.T) {
	wav := tuningFixture(t)
	out := postReferenceRun(t, wav, 440)

	if out.Rate != 44100 || out.Channels != 1 || math.Abs(out.Duration-2.4) > 1e-9 {
		t.Fatalf("context: rate=%d channels=%d duration=%.4f", out.Rate, out.Channels, out.Duration)
	}
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("notes = %+v", out.Notes)
	}
	if len(out.Reference) != 2 {
		t.Fatalf("reference segments = %+v", out.Reference)
	}
	a, g := out.Reference[0], out.Reference[1]
	if a.Label != "A4" || g.Label != "G4" {
		t.Fatalf("reference labels = %q %q", a.Label, g.Label)
	}
	if a.End > 1.30 || g.Start < 1.10 {
		t.Errorf("reference overlaps the rest: A4 ends %.3f, G4 starts %.3f", a.End, g.Start)
	}
	// The reference follows the heard sound: it must not start before the
	// audible lead-in is over nor run past the audible tail into silence.
	if !(a.Start > .19 && a.Start < .23 && a.End > 1.07 && a.End < 1.12) {
		t.Errorf("A4 reference %.4f-%.4f does not follow the audible A4 (0.20-1.10)", a.Start, a.End)
	}
	if !(g.Start > 1.29 && g.Start < 1.33 && g.End > 2.17 && g.End < 2.23) {
		t.Errorf("G4 reference %.4f-%.4f does not follow the audible G4 (1.30-2.20)", g.Start, g.End)
	}
	// Targets are the current tuning grid, never the performance's
	// instantaneous cent deviation.
	if math.Abs(a.Hz-440) > .01 || math.Abs(g.Hz-391.995) > .01 {
		t.Errorf("targets = %.4f / %.4f under A4=440", a.Hz, g.Hz)
	}
	for _, n := range out.Notes {
		if n.MIDI != 69 && n.MIDI != 67 {
			t.Errorf("note %s midi %d", n.Label, n.MIDI)
		}
		if math.Abs(n.RefHz-targetFor(n.MIDI, 440)) > .01 {
			t.Errorf("note %s refHz %.3f", n.Label, n.RefHz)
		}
	}

	ref, rate := decodeRefSamples(t, out.ReferenceWAV)
	if rate != out.Rate {
		t.Fatalf("reference rate %d != source rate %d", rate, out.Rate)
	}
	if len(ref) != int(out.Duration*float64(rate)) {
		t.Fatalf("reference length %d samples != original %d", len(ref), int(out.Duration*float64(rate)))
	}
	// Lead-in, rest and tail are sample-for-sample silent.
	for _, r := range [][2]float64{{0, .19}, {1.12, 1.28}, {2.22, 2.4}} {
		if rms := rmsRange(ref, rate, r[0], r[1]); rms != 0 {
			t.Errorf("reference not silent in %v: RMS %.5f", r, rms)
		}
	}
	for _, r := range [][2]float64{{.25, 1.05}, {1.35, 2.15}} {
		if rms := rmsRange(ref, rate, r[0], r[1]); rms < .05 {
			t.Errorf("reference missing tone in %v: RMS %.5f", r, rms)
		}
	}
	maxDelta := 0
	for i := 1; i < len(ref); i++ {
		d := int(ref[i]) - int(ref[i-1])
		if d < 0 {
			d = -d
		}
		if d > maxDelta {
			maxDelta = d
		}
	}
	if maxDelta > 900 {
		t.Errorf("reference has a discontinuity: max sample step %d", maxDelta)
	}

	alt := postReferenceRun(t, wav, 442)
	if len(alt.Reference) != 2 {
		t.Fatalf("A4=442 segments = %+v", alt.Reference)
	}
	if math.Abs(alt.Reference[0].Start-a.Start) > 1e-9 || math.Abs(alt.Reference[1].End-g.End) > 1e-9 {
		t.Errorf("A4 change moved reference spans: %.6f-%.6f vs %.6f-%.6f",
			alt.Reference[0].Start, alt.Reference[1].End, a.Start, g.End)
	}
	if math.Abs(alt.Reference[0].Hz-442) > .01 || math.Abs(alt.Reference[1].Hz-targetFor(67, 442)) > .02 {
		t.Errorf("A4=442 targets = %.4f / %.4f", alt.Reference[0].Hz, alt.Reference[1].Hz)
	}
	altRef, _ := decodeRefSamples(t, alt.ReferenceWAV)
	if bytes.Equal(out.ReferenceWAV, alt.ReferenceWAV) {
		t.Errorf("A4 change did not change the rendered reference")
	}
	if len(altRef) != len(ref) {
		t.Errorf("A4 change altered reference length")
	}

	repeat := postReferenceRun(t, wav, 440)
	if !bytes.Equal(out.ReferenceWAV, repeat.ReferenceWAV) {
		t.Errorf("reference is not deterministic for the same recording")
	}
}

func targetFor(midi int, a4 float64) float64 {
	return a4 * math.Pow(2, float64(midi-69)/12)
}

func TestReferenceEmptyWithoutEvidence(t *testing.T) {
	silent := encodeMonoWAV(make([]int16, 44100), 44100)
	out := postReferenceRun(t, silent, 440)
	if len(out.Reference) != 0 {
		t.Fatalf("silent recording produced reference: %+v", out.Reference)
	}
	ref, _ := decodeRefSamples(t, out.ReferenceWAV)
	for _, v := range ref {
		if v != 0 {
			t.Fatalf("silent recording produced non-silent reference sample")
		}
	}
}

func TestDemoCarriesReference(t *testing.T) {
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/demo", nil))
	var req map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	wavB64, _ := req["wav"].(string)
	wav, err := base64.StdEncoding.DecodeString(wavB64)
	if err != nil {
		t.Fatal(err)
	}
	out := postReferenceRun(t, wav, req["a4"].(float64))
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("demo notes: %+v", out.Notes)
	}
	if len(out.Reference) != 2 || out.Rate != 44100 {
		t.Fatalf("demo reference/rate: %+v rate %d", out.Reference, out.Rate)
	}
	ref, _ := decodeRefSamples(t, out.ReferenceWAV)
	if rms := rmsRange(ref, out.Rate, .94, 1.03); rms != 0 {
		t.Errorf("demo rest not silent: RMS %.5f", rms)
	}
}

// zeroCrossingHz estimates the frequency of a steady reference span so we can
// prove the reference carries the tuning-grid target rather than the
// performance's own intonation wobble.
func zeroCrossingHz(samples []int16, rate int, t0, t1 float64) float64 {
	from := int(t0 * float64(rate))
	to := int(t1 * float64(rate))
	if to > len(samples) {
		to = len(samples)
	}
	if from < 1 || to <= from+1 {
		return 0
	}
	crossings := 0
	for i := from + 1; i < to; i++ {
		if samples[i-1] < 0 && samples[i] >= 0 {
			crossings++
		}
	}
	return float64(crossings) / ((float64(to - from)) / float64(rate))
}

func TestReferenceCarriesOnlyTheTuningGrid(t *testing.T) {
	wav := tuningFixture(t)
	out := postReferenceRun(t, wav, 440)
	ref, rate := decodeRefSamples(t, out.ReferenceWAV)
	if hz := zeroCrossingHz(ref, rate, .30, 1.00); math.Abs(hz-440) > 1 {
		t.Errorf("A4 reference frequency %.2f Hz, want the 440 target without the performance's wobble", hz)
	}
	if hz := zeroCrossingHz(ref, rate, 1.40, 2.10); math.Abs(hz-391.995) > 1 {
		t.Errorf("G4 reference frequency %.2f Hz, want the 391.995 target", hz)
	}
	alt := postReferenceRun(t, wav, 442)
	altRef, _ := decodeRefSamples(t, alt.ReferenceWAV)
	if hz := zeroCrossingHz(altRef, rate, .30, 1.00); math.Abs(hz-442) > 1 {
		t.Errorf("A4=442 reference frequency %.2f Hz from the same source span", hz)
	}
}

// continuousFixture is A4 running directly into G4 with no rest between the
// notes (a legato change of fingering). The reference must not punch a hole
// into still-audible sound at the junction.
func continuousFixture(t *testing.T) []byte {
	t.Helper()
	const rate = 44100
	const duration = 2.2
	n := int(duration * rate)
	samples := make([]int16, n)
	phase := 0.0
	for i := 0; i < n; i++ {
		tt := float64(i) / rate
		f := 0.0
		switch {
		case tt >= .20 && tt < 1.20:
			f = 440
		case tt >= 1.20 && tt <= 2.10:
			f = 392
		}
		if f == 0 {
			continue
		}
		env := 1.0
		if tt < .23 {
			env = (tt - .20) / .03
		}
		if tt > 2.07 {
			env = (2.10 - tt) / .03
		}
		env = math.Max(0, env)
		inst := f * (1 + .003*math.Sin(2*math.Pi*4.5*tt))
		phase += 2 * math.Pi * inst / rate
		samples[i] = int16(env * 11000 * math.Sin(phase))
	}
	return encodeMonoWAV(samples, rate)
}

func TestReferenceAtLegatoJunctionStaysAudible(t *testing.T) {
	wav := continuousFixture(t)
	out := postReferenceRun(t, wav, 440)
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("notes = %+v", out.Notes)
	}
	if len(out.Reference) != 2 {
		t.Fatalf("reference segments = %+v", out.Reference)
	}
	a, g := out.Reference[0], out.Reference[1]
	gap := g.Start - a.End
	if gap > .06 {
		t.Errorf("legato junction reference lost %.3f s of audible sound (A4 ends %.3f, G4 starts %.3f)", gap, a.End, g.Start)
	}
	ref, rate := decodeRefSamples(t, out.ReferenceWAV)
	if rms := rmsRange(ref, rate, 1.13, 1.13+0.01); rms < .02 {
		t.Errorf("reference has a hole at the legato junction: RMS %.5f", rms)
	}
	// The junction must be click-free even though two note buffers meet here.
	step := 0
	for i := int(1.10 * float64(rate)); i < int(1.32*float64(rate)); i++ {
		d := int(ref[i]) - int(ref[i-1])
		if d < 0 {
			d = -d
		}
		if d > step {
			step = d
		}
	}
	if step > 900 {
		t.Errorf("legato junction discontinuity: max sample step %d", step)
	}
}
