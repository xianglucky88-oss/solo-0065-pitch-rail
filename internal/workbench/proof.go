package workbench

import "math"

// 单声部复核模式的单声道校样。所有校样都按验收口径渲染：
// A4=440 Hz、基频搜索 180–700 Hz、帧间隔 20 ms。
//
// 主校样 main：440 Hz 单唱（带强 880/1320 分音）持续 0.7 s 后，
// 加入 523 Hz 伴唱（带随其进出的 1046 Hz 分音）持续 1.3 s，
// 中段两声交换强弱，两组分音始终可辨；最后回到 0.7 s 原单唱。
//
// 三组对照：
//   control-strength：全程只有 440 及其强分音，仅整体强弱变化；
//   control-blip：523 伴唱只持续 20 ms，但混入声可辨；
//   control-timbre：中段只多出 660 Hz，且与一次整体音色变化同进同出，
//                   660 没有单独进出，单声源/双声源无法分清。

const (
	proofRate      = 44100
	proofDuration  = 2.8
	proofA4        = 440.0
	proofLow       = 180.0
	proofHigh      = 700.0
	proofHopMS     = 20
	proofThreshold = 0.72
)

// ProofMarker 是校样里已知的事件区间（秒），用于验收边界误差。
type ProofMarker struct {
	Name  string  `json:"name"`
	Label string  `json:"label"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// ProofInfo 是校样元数据（不含音频字节）。
type ProofInfo struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Kind     string        `json:"kind"` // main | control
	Summary  string        `json:"summary"`
	Duration float64       `json:"duration"`
	Rate     int           `json:"rate"`
	A4       float64       `json:"a4"`
	Low      float64       `json:"low"`
	High     float64       `json:"high"`
	HopMS    int           `json:"hopMs"`
	Markers  []ProofMarker `json:"markers"`
	Expect   string        `json:"expect"`
}

type proofPartial struct {
	freq float64
	amp  float64
}

type proofLayer struct {
	start, end float64
	ramp       float64
	partials   []proofPartial
	// gain 是随时间变化的额外增益（如强弱交换），返回 0 表示静音。
	gain func(t float64) float64
}

type proofSpec struct {
	info   ProofInfo
	layers []proofLayer
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

// edgeEnvelope 给出 [start,end] 区间内带线性淡入淡出的包络。
func edgeEnvelope(t, start, end, ramp float64) float64 {
	if t < start || t > end {
		return 0
	}
	g := 1.0
	if ramp > 0 {
		if t < start+ramp {
			g = (t - start) / ramp
		}
		if t > end-ramp {
			g = math.Min(g, (end-t)/ramp)
		}
	}
	return clamp01(g)
}

// smoothCrossfade 在 [a,b] 上从 0 平滑过渡到 1（smoothstep）。
func smoothCrossfade(t, a, b float64) float64 {
	if t <= a {
		return 0
	}
	if t >= b {
		return 1
	}
	x := (t - a) / (b - a)
	return x * x * (3 - 2*x)
}

func proofParams() request {
	return request{
		A4:        proofA4,
		Low:       proofLow,
		High:      proofHigh,
		Threshold: proofThreshold,
		HopMS:     proofHopMS,
	}
}

// ProofList 返回四份校样的元数据，顺序即验收顺序。
func ProofList() []ProofInfo {
	return []ProofInfo{
		mainProof().info,
		controlStrengthProof().info,
		controlBlipProof().info,
		controlTimbreProof().info,
	}
}

// ProofRequest 渲染指定校样并返回可直接 POST /api/run 的请求。
func ProofRequest(id string) (request, ProofInfo, error) {
	spec, ok := proofSpecs()[id]
	if !ok {
		return request{}, ProofInfo{}, fmtProofNotFound(id)
	}
	samples := renderProof(spec)
	req := proofParams()
	req.WAV = wave(samples, proofRate)
	return req, spec.info, nil
}

func fmtProofNotFound(id string) error {
	return &proofNotFoundError{id: id}
}

type proofNotFoundError struct{ id string }

func (e *proofNotFoundError) Error() string { return "未知校样：" + e.id }

func proofSpecs() map[string]proofSpec {
	return map[string]proofSpec{
		"main":             mainProof(),
		"control-strength": controlStrengthProof(),
		"control-blip":     controlBlipProof(),
		"control-timbre":   controlTimbreProof(),
	}
}

// mainProof：主校样。时间轴（秒）：
//
//	0.00–0.70  仅 440 单唱（≥0.5 s）
//	0.70–2.00  523 伴唱 + 1046 分音（1.30 s，≥0.4 s）
//	           1.31–1.39 两声强弱交换
//	2.00–2.80  回到 440 单唱（0.80 s，≥0.5 s）
func mainProof() proofSpec {
	const d = proofDuration
	swap := func(t float64) float64 { return smoothCrossfade(t, 1.31, 1.39) }
	solo := proofLayer{
		start: 0, end: d, ramp: 0.015,
		partials: []proofPartial{{440, 0.50}, {880, 0.32}, {1320, 0.22}},
		gain:     func(t float64) float64 { return 1 - 0.45*swap(t) }, // 交换后单唱减弱但仍可辨
	}
	backing := proofLayer{
		start: 0.70, end: 2.00, ramp: 0.015,
		partials: []proofPartial{{523, 0.42}, {1046, 0.26}},
		gain:     func(t float64) float64 { return 0.62 + 0.38*swap(t) }, // 交换后伴唱变强
	}
	info := ProofInfo{
		ID:       "main",
		Title:    "主校样 · 440 单唱混入 523 伴唱（中段强弱交换）",
		Kind:     "main",
		Summary:  "前后为 A4 可信单唱；0.70–2.00 s 为已确认双声，整段退出单唱评分并可点听。",
		Duration: d, Rate: proofRate, A4: proofA4, Low: proofLow, High: proofHigh, HopMS: proofHopMS,
		Markers: []ProofMarker{
			{Name: "solo-before", Label: "进入前单唱", Start: 0, End: 0.70},
			{Name: "backing", Label: "523 伴唱进出区间", Start: 0.70, End: 2.00},
			{Name: "strength-swap", Label: "强弱交换", Start: 1.31, End: 1.39},
			{Name: "solo-after", Label: "退出后单唱", Start: 2.00, End: d},
		},
		Expect: "前后两段分别报 A4 与单声音分；伴唱整段判为已确认双声，边界误差 ≤50 ms；双声段可点听到段末停止。",
	}
	return proofSpec{info: info, layers: []proofLayer{solo, backing}}
}

// controlStrengthProof：对照一。全程只有 440 及其强分音，
// 1.10–1.22 s 整体强弱变化（所有分音等比变化，不引入新频率）。
func controlStrengthProof() proofSpec {
	const d = proofDuration
	strength := func(t float64) float64 {
		g := 1.0
		if t > 1.10 {
			g = 1 - 0.45*clamp01((t-1.10)/0.12)
		}
		return g
	}
	solo := proofLayer{
		start: 0, end: d, ramp: 0.02,
		partials: []proofPartial{{440, 0.50}, {880, 0.32}, {1320, 0.22}},
		gain:     strength,
	}
	info := ProofInfo{
		ID:       "control-strength",
		Title:    "对照一 · 纯 440 单唱（仅强弱变化）",
		Kind:     "control",
		Summary:  "全程只有 440/880/1320；强弱变化不改变声源数量，稳定段仍按单唱计分。",
		Duration: d, Rate: proofRate, A4: proofA4, Low: proofLow, High: proofHigh, HopMS: proofHopMS,
		Markers: []ProofMarker{
			{Name: "strength-change", Label: "整体强弱变化", Start: 1.10, End: 1.22},
		},
		Expect: "全部稳定帧判为可信单唱并报 A4 音分；不得出现双声或待核段。",
	}
	return proofSpec{info: info, layers: []proofLayer{solo}}
}

// controlBlipProof：对照二。523 伴唱（含 1046）只出现 20 ms，
// 振幅足够大以保证可辨；时长不足以确认双声，只在混入附近标待核。
func controlBlipProof() proofSpec {
	const d = proofDuration
	solo := proofLayer{
		start: 0, end: d, ramp: 0.015,
		partials: []proofPartial{{440, 0.50}, {880, 0.32}, {1320, 0.22}},
	}
	blip := proofLayer{
		start: 1.30, end: 1.32, ramp: 0.004,
		partials: []proofPartial{{523, 0.55}, {1046, 0.32}},
	}
	info := ProofInfo{
		ID:       "control-blip",
		Title:    "对照二 · 523 伴唱仅 20 ms（可辨混入）",
		Kind:     "control",
		Summary:  "20 ms 的混入声可被听到，但证据不足以确认双声；仅混入附近标待核，前后单唱照常计分。",
		Duration: d, Rate: proofRate, A4: proofA4, Low: proofLow, High: proofHigh, HopMS: proofHopMS,
		Markers: []ProofMarker{
			{Name: "blip", Label: "20 ms 混入", Start: 1.30, End: 1.32},
		},
		Expect: "混入附近出现且仅出现待核段（不确认双声）；前后稳定单唱分别计 A4 音分。",
	}
	return proofSpec{info: info, layers: []proofLayer{solo, blip}}
}

// controlTimbreProof：对照三。前后是清楚的 440 单唱；
// 中段 [0.70,2.00] 进入一次整体音色变化，该状态下只能辨出
// 440、660、880、1320。660 与音色变化同信封、没有单独进出；
// 这组频率同时是 220 Hz 的谐波列，无法区分一个声源还是两个。
func controlTimbreProof() proofSpec {
	const d = proofDuration
	mix := func(t float64) float64 {
		return smoothCrossfade(t, 0.70, 0.74) * (1 - smoothCrossfade(t, 1.96, 2.00))
	}
	// 原单唱音色：中段随整体音色变化一起淡出。
	base := proofLayer{
		start: 0, end: d, ramp: 0.02,
		partials: []proofPartial{{440, 0.50}, {880, 0.30}, {1320, 0.22}},
		gain:     func(t float64) float64 { return 1 - 0.10*mix(t) },
	}
	// 中段新音色状态：440/660/880/1320 作为一个整体出现/消失，
	// 660 没有自己独立的起止包络。
	middle := proofLayer{
		start: 0, end: d,
		partials: []proofPartial{{440, 0.46}, {660, 0.34}, {880, 0.38}, {1320, 0.30}},
		gain:     mix,
	}
	info := ProofInfo{
		ID:       "control-timbre",
		Title:    "对照三 · 中段整体音色变化（440/660/880/1320）",
		Kind:     "control",
		Summary:  "660 随一次音色变化整体出现，无单独进出；单声源（220 谐波列）与双声源无法分清，中段保留待核。",
		Duration: d, Rate: proofRate, A4: proofA4, Low: proofLow, High: proofHigh, HopMS: proofHopMS,
		Markers: []ProofMarker{
			{Name: "timbre-middle", Label: "中段音色变化", Start: 0.70, End: 2.00},
		},
		Expect: "中段整段判为待核而非双声；前后清楚的 440 单唱仍报 A4 并计分。",
	}
	return proofSpec{info: info, layers: []proofLayer{base, middle}}
}

func renderProof(spec proofSpec) []int16 {
	rate := spec.info.Rate
	n := int(math.Round(spec.info.Duration * float64(rate)))
	buf := make([]float64, n)
	for _, layer := range spec.layers {
		for i := 0; i < n; i++ {
			t := float64(i) / float64(rate)
			g := edgeEnvelope(t, layer.start, layer.end, layer.ramp)
			if layer.gain != nil {
				g *= layer.gain(t)
			}
			if g <= 0 {
				continue
			}
			var s float64
			for _, p := range layer.partials {
				s += p.amp * math.Sin(2*math.Pi*p.freq*t)
			}
			buf[i] += g * s
		}
	}
	// 全局峰值归一到 0.9，保证 PCM16 不削波且各校样电平一致。
	peak := 0.0
	for _, v := range buf {
		if a := math.Abs(v); a > peak {
			peak = a
		}
	}
	scale := 1.0
	if peak > 0 {
		scale = 0.9 / peak
	}
	out := make([]int16, n)
	for i, v := range buf {
		x := v * scale
		if x > 1 {
			x = 1
		}
		if x < -1 {
			x = -1
		}
		out[i] = int16(math.Round(x * 32767))
	}
	return out
}
