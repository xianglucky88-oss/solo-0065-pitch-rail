package workbench

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
)

// Slow-practice (慢练) time-stretch contract.
//
// The source recording is addressed by its own PCM16 sample frames at the
// original sample rate. A selection is the half-open frame range [StartFrame,
// EndFrame): the first cut frame is included, the last cut frame is excluded.
// Only that range is stretched; frames before and after are copied verbatim.
// The selected output frame count is round-half-up of selectedFrames*ratio.

type StretchRequest struct {
	WAV        []byte  `json:"wav"`
	StartFrame int     `json:"startFrame"`
	EndFrame   int     `json:"endFrame"`
	Ratio      float64 `json:"ratio"`
}

type TimeMap struct {
	Rate           int     `json:"rate"`
	Channels       int     `json:"channels"`
	SourceFrames   int     `json:"sourceFrames"`
	StartFrame     int     `json:"startFrame"`
	EndFrame       int     `json:"endFrame"`
	SelectedFrames int     `json:"selectedFrames"`
	Ratio          float64 `json:"ratio"`
	StretchFrames  int     `json:"stretchFrames"`
	OutputFrames   int     `json:"outputFrames"`
}

type StretchResponse struct {
	WAV []byte `json:"wav"`
	TimeMap
}

// roundHalfUp rounds to the nearest integer, with halves rounding away from
// zero (0.5 -> 1). This is the "半帧向上取整" rule of the slow draft.
func roundHalfUp(x float64) int {
	return int(math.Floor(x + 0.5))
}

const (
	minStretchRatio = 1.25
	maxStretchRatio = 2.0
)

// buildSlowDraft parses the source WAV, keeps the unselected PCM verbatim and
// synthesizes a pitch-preserving stretched selection, returning a mono PCM16
// WAV at the original sample rate together with the frame mapping used by the
// UI for source<->product seeking.
func buildSlowDraft(req StretchRequest) (StretchResponse, error) {
	if req.Ratio < minStretchRatio-1e-9 || req.Ratio > maxStretchRatio+1e-9 {
		return StretchResponse{}, fmt.Errorf("慢练倍率需在 %.2f 到 %.2f 倍之间", minStretchRatio, maxStretchRatio)
	}
	c, err := chunks(req.WAV)
	if err != nil {
		return StretchResponse{}, err
	}
	f, err := format(c)
	if err != nil {
		return StretchResponse{}, err
	}
	le := binary.LittleEndian
	stride := 2 * f.channels
	frames := len(c.data) / stride
	if req.StartFrame < 0 || req.EndFrame > frames || req.StartFrame >= req.EndFrame {
		return StretchResponse{}, fmt.Errorf("切点帧无效：需满足 0 ≤ 起始帧 < 结束帧 ≤ %d（起始帧含、结束帧不含）", frames)
	}
	a, b := req.StartFrame, req.EndFrame
	n := b - a
	k := roundHalfUp(float64(n) * req.Ratio)
	if k < 1 {
		k = 1
	}

	// Mono source frames. Mono inputs are reinterpreted bit-for-bit so the
	// unselected regions survive sample-by-sample; stereo inputs are mixed
	// with the same signed averaging used by the pitch analysis path.
	mono := make([]int16, frames)
	if f.channels == 1 {
		for i := 0; i < frames; i++ {
			mono[i] = int16(le.Uint16(c.data[2*i:]))
		}
	} else {
		for i := 0; i < frames; i++ {
			left := int(int16(le.Uint16(c.data[2*(2*i):])))
			right := int(int16(le.Uint16(c.data[2*(2*i+1):])))
			mono[i] = int16(math.Round(float64(left+right) / 2))
		}
	}

	selected := make([]float64, n)
	for i := range selected {
		selected[i] = float64(mono[a+i]) / 32768.0
	}
	stretched := stretchSelectedWSOLA(selected, f.rate, req.Ratio, k)

	total := a + k + (frames - b)
	out := make([]int16, total)
	copy(out[:a], mono[:a])
	for i := 0; i < k; i++ {
		q := int(math.Round(stretched[i] * 32768))
		if q > 32767 {
			q = 32767
		}
		if q < -32768 {
			q = -32768
		}
		out[a+i] = int16(q)
	}
	copy(out[a+k:], mono[b:])

	return StretchResponse{
		WAV: wave(out, f.rate),
		TimeMap: TimeMap{
			Rate:           f.rate,
			Channels:       1,
			SourceFrames:   frames,
			StartFrame:     a,
			EndFrame:       b,
			SelectedFrames: n,
			Ratio:          req.Ratio,
			StretchFrames:  k,
			OutputFrames:   total,
		},
	}, nil
}

// stretchSelectedWSOLA performs waveform-similarity overlap-add time scaling.
//
// Grains are unmodified excerpts of the source (no resampling), so the pitch
// is preserved. Synthesis grains are placed on a schedule that spans exactly
// k output samples; the head and tail grains are pinned to the real first and
// last selected source frames, which makes both selection junctions continuous
// with the verbatim outside PCM. Interior grain positions are refined by
// WSOLA similarity search to keep phase coherent across grain boundaries.
func stretchSelectedWSOLA(src []float64, rate int, ratio float64, k int) []float64 {
	n := len(src)
	out := make([]float64, k)
	if k == n || n < 2 {
		copy(out, src[:min(n, k)])
		if k > n {
			// Only reachable for degenerate rounding; repeat the tail.
			for i := n; i < k; i++ {
				out[i] = src[n-1]
			}
		}
		return out
	}

	// Grain length around 20 ms (even, bounded). Short grains keep the
	// event placement of the OLA schedule within a few milliseconds and
	// suit monophonic practice material.
	L := int(math.Round(float64(rate) * 0.02))
	if L < 64 {
		L = 64
	}
	if L > 1024 {
		L = 1024
	}
	if L > n {
		L = n
	}
	if L%2 != 0 {
		L--
	}
	if L < 2 {
		L = 2
	}
	H := L / 2 // nominal synthesis hop (50% overlap)

	// Number of grains on the endpoint-pinned schedule:
	// grain 0 starts at output 0 / source 0; the last grain starts at
	// output k-L / source n-L so its final samples are the real tail.
	grainCount := int(math.Round(float64(k-L)/float64(H))) + 1
	if grainCount < 2 {
		grainCount = 2
	}
	if grainCount > 4096 {
		grainCount = 4096
	}

	window := make([]float64, L)
	for j := 0; j < L; j++ {
		window[j] = 0.5 * (1 - math.Cos(2*math.Pi*float64(j)/float64(L)))
	}
	num := make([]float64, k)
	acc := make([]float64, k)

	searchRadius := L / 4
	if searchRadius < 8 {
		searchRadius = 8
	}

	prevQ := 0
	prevP := 0
	for g := 0; g < grainCount; g++ {
		tau := float64(g) / float64(grainCount-1)
		p := int(math.Round(tau * float64(k-L)))
		if p < 0 {
			p = 0
		}
		if p > k-L {
			p = k - L
		}
		qNom := int(math.Round(tau * float64(n-L)))
		q := qNom
		fixed := g == 0 || g == grainCount-1
		if !fixed {
			q = wsolaBestShift(src, L, p-prevP, prevQ, qNom, searchRadius)
		}
		if q < 0 {
			q = 0
		}
		if q > n-L {
			q = n - L
		}
		for j := 0; j < L; j++ {
			m := p + j
			if m >= k {
				break
			}
			w := window[j]
			num[m] += w * src[q+j]
			acc[m] += w
		}
		prevQ = q
		prevP = p
	}

	for m := 0; m < k; m++ {
		if acc[m] > 1e-12 {
			out[m] = num[m] / acc[m]
		}
	}
	// Pin the exact endpoint samples to the cut-frame waveforms so the
	// product cross-junction differences are the original cut straddle
	// sample differences (the junction contract).
	out[0] = src[0]
	out[k-1] = src[n-1]
	_ = ratio
	return out
}

// wsolaBestShift chooses the analysis start q near qNom whose overlap with
// the previous grain's tail is the most similar (smallest squared error).
func wsolaBestShift(src []float64, L, hop, prevQ, qNom, radius int) int {
	n := len(src)
	overlap := L - hop
	if overlap <= 0 {
		return clampInt(qNom, 0, n-L)
	}
	lo := qNom - radius
	hi := qNom + radius
	if lo < 0 {
		lo = 0
	}
	if hi > n-L {
		hi = n - L
	}
	bestQ := qNom
	bestError := math.Inf(1)
	for q := lo; q <= hi; q++ {
		err := 0.0
		// Previous grain window offset `hop` aligns with candidate offset 0.
		for u := 0; u < overlap; u++ {
			d := src[prevQ+hop+u] - src[q+u]
			err += d * d
		}
		if err < bestError {
			bestError = err
			bestQ = q
		}
	}
	return bestQ
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func stretchHTTP(w http.ResponseWriter, r *http.Request) {
	var req StretchRequest
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(&req); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			reply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "JSON 超过 16 MiB"})
			return
		}
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		reply(w, http.StatusBadRequest, map[string]string{"error": "请求必须只有一个 JSON 对象"})
		return
	}
	out, err := buildSlowDraft(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}

// slowAliasRequest accepts the canonical field names plus common aliases so
// external scripts/students' tooling can address the same contract.
type slowAliasRequest struct {
	WAV         []byte  `json:"wav"`
	Audio       []byte  `json:"audio"`
	WAVBase64   string  `json:"wavBase64"`
	StartFrame  *int    `json:"startFrame"`
	EndFrame    *int    `json:"endFrame"`
	Start       *int    `json:"start"`
	End         *int    `json:"end"`
	StartSample *int    `json:"startSample"`
	EndSample   *int    `json:"endSample"`
	CutStart    *int    `json:"cutStart"`
	CutEnd      *int    `json:"cutEnd"`
	Ratio       float64 `json:"ratio"`
	Speed       float64 `json:"speed"`
	Factor      float64 `json:"factor"`
	Stretch     float64 `json:"stretch"`
}

func (a slowAliasRequest) canonical() (StretchRequest, error) {
	wav := a.WAV
	if len(wav) == 0 && len(a.Audio) > 0 {
		wav = a.Audio
	}
	if len(wav) == 0 && a.WAVBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(a.WAVBase64)
		if err != nil {
			return StretchRequest{}, fmt.Errorf("wavBase64 不是合法 base64：%v", err)
		}
		wav = decoded
	}
	start := 0
	for _, p := range []*int{a.StartFrame, a.Start, a.StartSample, a.CutStart} {
		if p != nil {
			start = *p
			break
		}
	}
	end := 0
	for _, p := range []*int{a.EndFrame, a.End, a.EndSample, a.CutEnd} {
		if p != nil {
			end = *p
			break
		}
	}
	ratio := a.Ratio
	if ratio == 0 {
		ratio = a.Speed
	}
	if ratio == 0 {
		ratio = a.Factor
	}
	if ratio == 0 {
		ratio = a.Stretch
	}
	if ratio == 0 {
		ratio = 1.5
	}
	return StretchRequest{WAV: wav, StartFrame: start, EndFrame: end, Ratio: ratio}, nil
}

type slowAliasResponse struct {
	StretchResponse
	Frames    int     `json:"frames"`
	Start     int     `json:"start"`
	End       int     `json:"end"`
	Speed     float64 `json:"speed"`
	WAVBase64 []byte  `json:"wavBase64"`
}

func slowAliasHTTP(w http.ResponseWriter, r *http.Request) {
	var alias slowAliasRequest
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	if err := json.NewDecoder(body).Decode(&alias); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	req, err := alias.canonical()
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out, err := buildSlowDraft(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(w, http.StatusOK, slowAliasResponse{
		StretchResponse: out,
		Frames:          out.OutputFrames,
		Start:           out.StartFrame,
		End:             out.EndFrame,
		Speed:           out.Ratio,
		WAVBase64:       out.WAV,
	})
}

// slowWavHTTP returns the draft directly as audio/wav bytes (same engine).
func slowWavHTTP(w http.ResponseWriter, r *http.Request) {
	var alias slowAliasRequest
	body := http.MaxBytesReader(w, r.Body, 16<<20)
	if err := json.NewDecoder(body).Decode(&alias); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "无效请求：" + err.Error()})
		return
	}
	req, err := alias.canonical()
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out, err := buildSlowDraft(req)
	if err != nil {
		reply(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Sample-Rate", fmt.Sprintf("%d", out.Rate))
	w.Header().Set("X-Source-Frames", fmt.Sprintf("%d", out.SourceFrames))
	w.Header().Set("X-Output-Frames", fmt.Sprintf("%d", out.OutputFrames))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out.WAV)
}
