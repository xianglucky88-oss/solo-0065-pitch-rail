package verify_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"example.com/pitch-rail/internal/workbench"
)

type tFrame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	Channel    string   `json:"channel"`
	Source     int      `json:"source"`
	Review     bool     `json:"review"`
	Flag       string   `json:"flag"`
}

type tReviewRange struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Channel string  `json:"channel"`
	Kind    string  `json:"kind"`
	Message string  `json:"message"`
}

type tChannelEvidence struct {
	Channel    string  `json:"channel"`
	Source     int     `json:"source"`
	FrameCount int     `json:"frameCount"`
	Support    int     `json:"support"`
	Confidence float64 `json:"confidence"`
	RMS        float64 `json:"rms"`
	Available  bool    `json:"available"`
}

type tEvidence struct {
	Channel  string  `json:"channel"`
	Source   int     `json:"source"`
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Rate     int     `json:"rate"`
	Channels int     `json:"channels"`
}

type tNote struct {
	Label        string             `json:"label"`
	Start        float64            `json:"start"`
	End          float64            `json:"end"`
	Bias         float64            `json:"bias"`
	Spread       float64            `json:"spread"`
	Frames       int                `json:"frames"`
	Channel      string             `json:"channel"`
	Mic          string             `json:"mic"`
	Source       int                `json:"source"`
	Review       bool               `json:"review"`
	ReviewRanges []tReviewRange     `json:"reviewRanges"`
	Evidence     *tEvidence         `json:"evidence"`
	Channels     []tChannelEvidence `json:"channels"`
}

type tMark struct {
	Kind    string  `json:"kind"`
	Channel string  `json:"channel"`
	Source  int     `json:"source"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Time    float64 `json:"time"`
	Note    string  `json:"note"`
	Message string  `json:"message"`
	Review  bool    `json:"review"`
}

type tResult struct {
	Frames   []tFrame `json:"frames"`
	Notes    []tNote  `json:"notes"`
	CSV      []byte   `json:"csv"`
	Channels int      `json:"channels"`
	Rate     int      `json:"rate"`
	Duration float64  `json:"duration"`
	Marks    []tMark  `json:"marks"`
}

// lcg is a deterministic pseudo-random source so fixtures are reproducible.
type lcg struct{ seed uint32 }

// next returns a uniform value in [0,1).
func (g *lcg) next() float64 {
	g.seed = g.seed*1103515245 + 12345
	return float64(g.seed>>16) / 65536.0
}

// signed returns a uniform value in [-scale, scale).
func (g *lcg) signed(scale float64) float64 { return (g.next()*2 - 1) * scale }

func encodeStereoWAV(left, right []int16, rate int) []byte {
	frames := len(left)
	ch := 2
	dataLen := frames * ch * 2
	b := make([]byte, 44+dataLen)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 2)
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint32(b[28:], uint32(rate*ch*2))
	le.PutUint16(b[32:], uint16(ch*2))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(dataLen))
	for i := 0; i < frames; i++ {
		le.PutUint16(b[44+(i*2)*2:], uint16(left[i]))
		le.PutUint16(b[44+(i*2+1)*2:], uint16(right[i]))
	}
	return b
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

// trialFixture synthesises the task's verification recording independently of
// the app's own demo generator.
func trialFixture(t *testing.T, rate int, variant string) []byte {
	t.Helper()
	const duration = 4.0
	n := int(duration * rate)
	left := make([]int16, n)
	right := make([]int16, n)
	g := &lcg{seed: 777}

	render := func(dst []float64, t0, t1, freq float64) {
		fade := 0.05
		phase := 0.0
		for i := int(t0 * float64(rate)); i < int(t1*float64(rate)) && i < n; i++ {
			tt := float64(i) / float64(rate)
			freq := freq * (1 + .003*math.Sin(2*math.Pi*4.5*tt))
			phase += 2 * math.Pi * freq / float64(rate)
			env := 1.0
			switch {
			case tt < t0+fade:
				u := (tt - t0) / fade
				env = 0.5 - 0.5*math.Cos(math.Pi*u)
			case tt > t1-fade:
				u := (t1 - tt) / fade
				env = 0.5 - 0.5*math.Cos(math.Pi*u)
			}
			dst[i] = env * 12000 * (math.Sin(phase) + .3*math.Sin(2*phase))
		}
	}
	lTone := make([]float64, n)
	rTone := make([]float64, n)
	render(lTone, .20, 1.90, 440)
	render(rTone, .20, 1.90, 440)
	render(lTone, 2.10, 3.90, 392)
	render(rTone, 2.10, 3.90, 392)

	for i := 0; i < n; i++ {
		tt := float64(i) / float64(rate)
		lv := lTone[i] + g.signed(20)
		// Mostly exact equal-amplitude opposite phase.
		rv := -rTone[i] + g.signed(20)
		if variant == "dead-right" && tt >= 2.00 {
			// Right mic lost normal signal before the G4 segment and never
			// recovers: broadband noise only.
			rv = g.signed(900)
		}
		if variant == "noise-both" {
			lv = g.signed(12000)
			rv = g.signed(12000)
		}
		left[i] = int16(clampTest(lv))
		right[i] = int16(clampTest(rv))
	}

	if variant == "click-left" || variant == "dead-right" {
		// Short pop in the middle of the A4 segment on the left channel.
		clickAt := int(1.05 * float64(rate))
		clickLen := int(0.015 * float64(rate))
		for k := 0; k < clickLen; k++ {
			decay := 1 - 0.85*float64(k)/float64(clickLen)
			v := 30000 * decay * (g.next()*2 - 1)
			idx := clickAt + k
			if idx < n {
				left[idx] = int16(clampTest(float64(left[idx]) + v))
			}
		}
	}
	return encodeStereoWAV(left, right, rate)
}

func clampTest(v float64) int {
	if v < -32768 {
		return -32768
	}
	if v > 32767 {
		return 32767
	}
	return int(v)
}

func postRun(t *testing.T, wav []byte, hopMS int) tResult {
	t.Helper()
	body := map[string]any{
		"wav":       base64.StdEncoding.EncodeToString(wav),
		"a4":        440.0,
		"low":       80.0,
		"high":      900.0,
		"threshold": 0.74,
		"hopMs":     hopMS,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewReader(raw)))
	if rec.Code != 200 {
		t.Fatalf("POST /api/run: HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var out tResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func medianHz(frames []tFrame, lo, hi float64) (float64, int) {
	var hs []float64
	midis := map[int]int{}
	for _, f := range frames {
		if f.Time >= lo && f.Time <= hi && f.Hz != nil {
			hs = append(hs, *f.Hz)
			if f.MIDINote != nil {
				midis[*f.MIDINote]++
			}
		}
	}
	if len(hs) == 0 {
		return 0, 0
	}
	// simple median via insertion sort copy
	cp := append([]float64(nil), hs...)
	for i := 1; i < len(cp); i++ {
		for j := i; j > 0 && cp[j] < cp[j-1]; j-- {
			cp[j], cp[j-1] = cp[j-1], cp[j]
		}
	}
	med := cp[len(cp)/2]
	bestMidi, bestN := 0, 0
	for m, n := range midis {
		if n > bestN {
			bestMidi, bestN = m, n
		}
	}
	return med, bestMidi
}

func TestStereoAntiPhaseTrialScenario(t *testing.T) {
	for _, rate := range []int{8000, 44100} {
		rate := rate
		t.Run(strconv.Itoa(rate), func(t *testing.T) {
			wav := trialFixture(t, rate, "dead-right")
			out := postRun(t, wav, 20)

			if out.Channels != 2 || out.Rate != rate {
				t.Fatalf("context: channels=%d rate=%d", out.Channels, out.Rate)
			}
			if len(out.Notes) != 2 {
				t.Fatalf("notes = %d (%+v); marks=%+v", len(out.Notes), out.Notes, out.Marks)
			}
			if out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
				t.Fatalf("labels = %q, %q", out.Notes[0].Label, out.Notes[1].Label)
			}
			nA, nG := out.Notes[0], out.Notes[1]
			if !(nA.Start < 0.6 && nA.End > 1.5) {
				t.Errorf("A4 interval out of expected segment: %.2f–%.2f", nA.Start, nA.End)
			}
			if !(nG.Start > 1.8 && nG.Start < 2.5 && nG.End > 3.5) {
				t.Errorf("G4 interval out of expected segment: %.2f–%.2f", nG.Start, nG.End)
			}

			medA, midiA := medianHz(out.Frames, 0.4, 1.7)
			medG, midiG := medianHz(out.Frames, 2.3, 3.7)
			if midiA != 69 || math.Abs(medA-440) > 6 {
				t.Errorf("A4 pitch lost: median %.2f Hz midi %d", medA, midiA)
			}
			if midiG != 67 || math.Abs(medG-392) > 6 {
				t.Errorf("G4 pitch lost: median %.2f Hz midi %d", medG, midiG)
			}

			// The second stable note must stand on the still-valid left mic,
			// and its attribution must be computed for this note (not carried
			// over from A4).
			if nG.Channel != "left" || nG.Source != 0 {
				t.Errorf("G4 attribution = %q source %d, want left/0; evidence=%+v channels=%+v",
					nG.Channel, nG.Source, nG.Evidence, nG.Channels)
			}
			if nG.Evidence == nil || nG.Evidence.Channel != "left" || math.Abs(nG.Evidence.Start-nG.Start) > 1e-9 {
				t.Errorf("G4 evidence descriptor wrong: %+v", nG.Evidence)
			}
			var gRight *tChannelEvidence
			for i := range nG.Channels {
				if nG.Channels[i].Channel == "right" {
					gRight = &nG.Channels[i]
				}
				if nG.Channels[i].Channel == nG.Channel && !nG.Channels[i].Available {
					t.Errorf("G4 chosen channel %s not marked available: %+v", nG.Channel, nG.Channels[i])
				}
			}
			if gRight == nil || gRight.Available || gRight.Support != 0 {
				t.Errorf("dead right channel in G4 evidence should be unavailable with 0 support: %+v", gRight)
			}

			// A4 is supported by a real channel; the click spot must be flagged.
			if nA.Channel != "left" && nA.Channel != "right" {
				t.Errorf("A4 channel = %q", nA.Channel)
			}
			if nA.Evidence == nil || nA.Evidence.Channel != nA.Channel {
				t.Errorf("A4 evidence mismatch: %+v", nA.Evidence)
			}
			var click *tMark
			clickCount := 0
			for i := range out.Marks {
				m := &out.Marks[i]
				if m.Kind == "click" {
					clickCount++
					if m.Channel == "left" && m.Review {
						click = m
					}
					if m.Channel != "left" {
						t.Errorf("unexpected click mark on %s: %+v", m.Channel, m)
					}
				}
			}
			if clickCount != 1 {
				t.Errorf("want exactly 1 click mark, got %d: %+v", clickCount, out.Marks)
			}
			if click == nil {
				t.Errorf("missing left click review mark; marks=%+v", out.Marks)
			} else if !(click.Time > 0.6 && click.Time < 1.5) {
				t.Errorf("click mark time %.2f outside A4 middle", click.Time)
			}
			if !nA.Review || len(nA.ReviewRanges) != 1 || nA.ReviewRanges[0].Kind != "click" || nA.ReviewRanges[0].Channel != "left" {
				t.Errorf("A4 note should carry exactly the left click review range: review=%v ranges=%+v", nA.Review, nA.ReviewRanges)
			}

			// Channel-loss mark for R ending at EOF.
			var lost *tMark
			for i := range out.Marks {
				m := &out.Marks[i]
				if m.Kind == "channel-lost" && m.Channel == "right" {
					lost = m
				}
			}
			if lost == nil {
				t.Errorf("missing right channel-lost mark; marks=%+v", out.Marks)
			} else if lost.Start < 1.7 || lost.Start > 2.3 || math.Abs(lost.End-out.Duration) > 0.15 {
				t.Errorf("channel-lost timing wrong: %+v duration=%.2f", lost, out.Duration)
			}

			// No microphone flapping inside a note: every frame in the A4
			// interval carries the note's stable attribution.
			for _, f := range out.Frames {
				if f.Time >= nA.Start-0.05 && f.Time <= nA.End+0.05 && f.Hz != nil {
					if f.Channel != nA.Channel {
						t.Errorf("A4 frame at %.3f channel %q != note %q (flapping)", f.Time, f.Channel, nA.Channel)
					}
				}
				if f.Time >= nG.Start-0.05 && f.Time <= nG.End+0.05 && f.Hz != nil {
					if f.Channel != "left" {
						t.Errorf("G4 frame at %.3f channel %q != left (flapping)", f.Time, f.Channel)
					}
				}
			}

			// CSV keeps the documented header and now carries attribution.
			if !bytes.HasPrefix(out.CSV, []byte("seconds,hz,confidence,note,cents,channel,flag\n")) {
				t.Errorf("CSV header changed: %q", string(out.CSV[:min(80, len(out.CSV))]))
			}
		})
	}
}

func TestStereoNoiseOnlyNeverPicksPitch(t *testing.T) {
	wav := trialFixture(t, 8000, "noise-both")
	out := postRun(t, wav, 20)
	if len(out.Notes) != 0 {
		t.Fatalf("noise-only stereo produced notes: %+v", out.Notes)
	}
	voiced := 0
	for _, f := range out.Frames {
		if f.Hz != nil {
			voiced++
		}
	}
	if voiced != 0 {
		t.Fatalf("noise-only stereo produced %d voiced frames", voiced)
	}
}

func TestDemoEndpointIsStereoTrialAndPasses(t *testing.T) {
	rec := httptest.NewRecorder()
	workbench.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/demo", nil))
	if rec.Code != 200 {
		t.Fatalf("demo HTTP %d", rec.Code)
	}
	var req map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	wavB64, _ := req["wav"].(string)
	wav, err := base64.StdEncoding.DecodeString(wavB64)
	if err != nil {
		t.Fatal(err)
	}
	out := postRun(t, wav, int(req["hopMs"].(float64)))
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("demo scenario notes: %+v", out.Notes)
	}
	if out.Notes[1].Channel != "left" {
		t.Fatalf("demo G4 channel = %q", out.Notes[1].Channel)
	}
	hasClick := false
	for _, m := range out.Marks {
		if m.Kind == "click" {
			hasClick = true
		}
	}
	if !hasClick {
		t.Fatalf("demo missing click mark: %+v", out.Marks)
	}
}

func TestAntiPhaseSumWouldCancelButChannelsDoNot(t *testing.T) {
	// Sanity check on the fixture itself: on clean A4 windows (away from the
	// click at 1.05 s) the mono mix is ~silent because L ≈ -R, while each
	// channel contains the tone.
	wav := trialFixture(t, 8000, "click-left")
	data := wav[44:]
	mixRMS, lRMS, rRMS := channelMixRMS(data, 8000, 0.35, 0.95)
	mixRMS2, lRMS2, rRMS2 := channelMixRMS(data, 8000, 1.20, 1.80)
	if mixRMS > 0.01 || mixRMS2 > 0.01 {
		t.Errorf("anti-phase mix RMS not cancelled: window1 mix=%.4f (L=%.3f R=%.3f), window2 mix=%.4f (L=%.3f R=%.3f)",
			mixRMS, lRMS, rRMS, mixRMS2, lRMS2, rRMS2)
	}
	if lRMS < 0.1 || rRMS < 0.1 || lRMS2 < 0.1 || rRMS2 < 0.1 {
		t.Errorf("channel tones missing: w1 L=%.3f R=%.3f; w2 L=%.3f R=%.3f", lRMS, rRMS, lRMS2, rRMS2)
	}
	out := postRun(t, wav, 20)
	if len(out.Notes) != 2 || out.Notes[0].Label != "A4" || out.Notes[1].Label != "G4" {
		t.Fatalf("anti-phase fixture analysis: %+v", out.Notes)
	}
}

func channelMixRMS(data []byte, rate int, t0, t1 float64) (mix, left, right float64) {
	var mixSq, lSq, rSq float64
	n := 0
	for i := int(t0 * float64(rate)); i < int(t1*float64(rate)); i++ {
		l := float64(int16(binary.LittleEndian.Uint16(data[(i*2)*2:])))
		r := float64(int16(binary.LittleEndian.Uint16(data[(i*2+1)*2:])))
		m := (l + r) / 2
		mixSq += m * m
		lSq += l * l
		rSq += r * r
		n++
	}
	return math.Sqrt(mixSq/float64(n)) / 32768,
		math.Sqrt(lSq/float64(n)) / 32768,
		math.Sqrt(rSq/float64(n)) / 32768
}

func TestMonoToneStillWorksAndAttributedMono(t *testing.T) {
	rate := 8000
	n := 2 * rate
	samples := make([]int16, n)
	phase := 0.0
	for i := 0; i < n; i++ {
		phase += 2 * math.Pi * 440 / float64(rate)
		env := 1.0
		tt := float64(i) / float64(rate)
		if tt < 0.05 || tt > 1.95 {
			env = 0
		}
		samples[i] = int16(env * 12000 * math.Sin(phase))
	}
	out := postRun(t, encodeMonoWAV(samples, rate), 20)
	if out.Channels != 1 || len(out.Notes) != 1 || out.Notes[0].Label != "A4" {
		t.Fatalf("mono tone: channels=%d notes=%+v", out.Channels, out.Notes)
	}
	note := out.Notes[0]
	if note.Channel != "mono" || note.Source != 0 || note.Evidence == nil || note.Evidence.Channel != "mono" {
		t.Fatalf("mono attribution wrong: channel=%q evidence=%+v", note.Channel, note.Evidence)
	}
	if len(note.Channels) != 1 || !note.Channels[0].Available || note.Channels[0].Support < 30 {
		t.Fatalf("mono channel evidence wrong: %+v", note.Channels)
	}
}
