package workbench

import (
	"math"
	"strconv"
)

// 推弦复核模式使用独立的细帧分析：不受常规音高图 hopMs（10–40 ms）影响，
// 用更短的分析窗与更密的帧保留快速弯音与 12 ms 级间隔。
const (
	reviewWindow       = 64  // 8 ms @8 kHz：兼顾 G4/A4 的周期数与弯音时间分辨率
	reviewHop          = 8   // 1 ms 帧移
	reviewBlock        = 16  // 2 ms 能量块，事件边界对齐到该网格
	reviewConfGate     = .45 // 细帧自相关可信度门槛（比常规模式宽松）
	reviewMinOverlap   = 24  // 相关滞后至少留下的重叠样点数，避免少量样点造成假峰
	reviewMinExcursion = 60  // 相对推弦前稳定音的最小偏移（音分），低于此视为普通长音/颤音
	reviewFlankLow     = .25 // 侧翼直线拟合取峰高的 25%–75% 中段
	reviewFlankHigh    = .75
)

// ReviewReport 是推弦复核模式的完整结果，同时挂在 /api/run 的 review 字段，
// 也由 POST /api/bend-review 直接返回。
type ReviewReport struct {
	Enabled  bool          `json:"enabled"`
	A4       float64       `json:"a4"`
	Rate     int           `json:"rate"`
	Duration float64       `json:"duration"`
	WindowMS float64       `json:"windowMs"`
	HopMS    float64       `json:"hopMs"`
	Frames   []ReviewFrame `json:"frames"`
	Events   []ReviewEvent `json:"events"`
	Bends    []BendReview  `json:"bends"`
	Summary  ReviewSummary `json:"summary"`
}

// ReviewFrame 是复核细帧。Cents 是相对请求基准 A4 的连续（不按半音折回）音分，
// G4 在 A4=440 时约为 -200，推到 A4 时约为 0，便于直接画弯音轮廓。
type ReviewFrame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	RMS        float64  `json:"rms"`
	Voiced     bool     `json:"voiced"`
}

// ReviewEvent 是按能量（静音间隔）切出的一次发声。推弦宿主是“一个”持续音，
// 即使内部包含一次推弦；另起的短音即使音高等于推弦最高点也是独立事件。
type ReviewEvent struct {
	ID           string   `json:"id"`
	Role         string   `json:"role"` // bend-host | short-note | reattack | note
	Kind         string   `json:"kind"` // sustained | short
	Label        string   `json:"label"`
	MIDI         int      `json:"midi"`
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	Hz           float64  `json:"hz"`
	BiasCents    float64  `json:"biasCents"`
	SpreadCents  float64  `json:"spreadCents"`
	StableFrames int      `json:"stableFrames"`
	BendIDs      []string `json:"bendIds"`
	PlayStart    float64  `json:"playStart"`
	PlayEnd      float64  `json:"playEnd"`
}

// BendReview 描述一次连续推弦的三个原录音位置与相对推弦前稳定音的最高偏移。
type BendReview struct {
	ID                string  `json:"id"`
	EventID           string  `json:"eventId"`
	Direction         string  `json:"direction"` // up（本版验收校样为上推）
	Start             float64 `json:"start"`     // 推弦起点（秒）
	Peak              float64 `json:"peak"`      // 最高点（秒）
	End               float64 `json:"end"`       // 回到原音的位置（秒）
	StartMS           float64 `json:"startMs"`
	PeakMS            float64 `json:"peakMs"`
	EndMS             float64 `json:"endMs"`
	UpMS              float64 `json:"upMs"`
	DownMS            float64 `json:"downMs"`
	BaseHz            float64 `json:"baseHz"`
	BaseLabel         string  `json:"baseLabel"`
	BaseMIDI          int     `json:"baseMidi"`
	PeakHz            float64 `json:"peakHz"`
	PeakLabel         string  `json:"peakLabel"`
	PeakMIDI          int     `json:"peakMidi"`
	MaxOffsetCents    float64 `json:"maxOffsetCents"`    // 最高点相对推弦前稳定音
	MeasuredPeakCents float64 `json:"measuredPeakCents"` // 细帧直接测得的最大偏移（未做拐角重建）
	StableBiasCents   float64 `json:"stableBiasCents"`   // 推弦前稳定段相对目标音的平均音分
	StableSpreadCents float64 `json:"stableSpreadCents"`
	StableFrames      int     `json:"stableFrames"`
	ListenStart       float64 `json:"listenStart"` // 复听区间两端 = 起点 / 回原位
	ListenEnd         float64 `json:"listenEnd"`
	Confidence        float64 `json:"confidence"`
}

type ReviewSummary struct {
	BendCount      int `json:"bendCount"`
	EventCount     int `json:"eventCount"`
	ShortNoteCount int `json:"shortNoteCount"`
	ReattackCount  int `json:"reattackCount"`
}

type fineFrame struct {
	t      float64
	hz     float64
	conf   float64
	rms    float64
	voiced bool
}

type soundGroup struct {
	startSample int
	endSample   int
	start       float64
	end         float64
}

func analyzeReview(samples []float64, r request) ReviewReport {
	rep := ReviewReport{
		Enabled:  true,
		A4:       r.A4,
		Rate:     analysisRate,
		Duration: float64(len(samples)) / analysisRate,
		WindowMS: float64(reviewWindow) / analysisRate * 1000,
		HopMS:    float64(reviewHop) / analysisRate * 1000,
		Frames:   []ReviewFrame{},
		Events:   []ReviewEvent{},
		Bends:    []BendReview{},
	}
	frames := trackReviewFrames(samples, r)
	rep.Frames = make([]ReviewFrame, 0, len(frames))
	for _, f := range frames {
		rf := ReviewFrame{Time: f.t, Confidence: f.conf, RMS: f.rms, Voiced: f.voiced}
		if f.voiced {
			hz := f.hz
			cents := 1200 * math.Log2(hz/r.A4)
			rf.Hz = &hz
			rf.Cents = &cents
		}
		rep.Frames = append(rep.Frames, rf)
	}

	groups := soundGroups(samples)
	bendSeq := 0
	for gi, g := range groups {
		eventID := fmtID("ev", gi+1)
		groupFrames := framesInGroup(frames, g)
		ev := ReviewEvent{
			ID:        eventID,
			BendIDs:   []string{},
			Start:     g.start,
			End:       g.end,
			PlayStart: g.start,
			PlayEnd:   g.end,
		}

		if bend, ok := fitBend(groupFrames, g, r); ok {
			bendSeq++
			bend.ID = fmtID("bend", bendSeq)
			bend.EventID = eventID
			ev.BendIDs = append(ev.BendIDs, bend.ID)
			rep.Bends = append(rep.Bends, bend)
			ev.Role = "bend-host"
			ev.Kind = "sustained"
			ev.Hz = bend.BaseHz
			ev.MIDI = bend.BaseMIDI
			ev.Label = bend.BaseLabel
			// 宿主音的稳定统计排除整个弯音段（含分析窗余量），且只取分析窗
			// 完全落在本发声组内的帧，避免组尾跨静音的边界帧污染音准。
			half := reviewWindowSec() / 2
			stable := framesWhere(groupFrames, func(f fineFrame) bool {
				if !f.voiced || f.t-half < g.start-1e-9 || f.t+half > g.end+1e-9 {
					return false
				}
				return f.t < bend.Start-half || f.t > bend.End+half
			})
			ev.BiasCents, ev.SpreadCents, ev.StableFrames = centsStats(stable, temperedHz(bend.BaseMIDI, r.A4))
		} else {
			hz, midi, label, stable := groupStablePitch(groupFrames, g, r)
			ev.Hz, ev.MIDI, ev.Label = hz, midi, label
			ev.Kind = "short"
			if g.end-g.start < 0.060 {
				ev.Role = "short-note"
			} else {
				ev.Role = "note"
			}
			ev.BiasCents, ev.SpreadCents, ev.StableFrames = centsStats(stable, temperedHz(midi, r.A4))
		}
		rep.Events = append(rep.Events, ev)
	}

	// 末尾重新起奏的同音高事件标记为 reattack（与前面的事件之间有静音间隔）。
	for i := range rep.Events {
		ev := &rep.Events[i]
		if ev.Role != "note" {
			continue
		}
		for j := 0; j < i; j++ {
			prev := rep.Events[j]
			if prev.MIDI == ev.MIDI && ev.Start >= prev.End {
				ev.Role = "reattack"
				ev.Kind = "sustained"
				break
			}
		}
	}

	rep.Summary = ReviewSummary{
		BendCount:  len(rep.Bends),
		EventCount: len(rep.Events),
	}
	for _, ev := range rep.Events {
		switch ev.Role {
		case "short-note":
			rep.Summary.ShortNoteCount++
		case "reattack":
			rep.Summary.ReattackCount++
		}
	}
	return rep
}

func reviewWindowSec() float64 { return float64(reviewWindow) / analysisRate }

func fmtID(prefix string, n int) string {
	return prefix + "-" + strconv.Itoa(n)
}

// trackReviewFrames 在 8 kHz 样点上用短窗密帧做自相关音高跟踪。
func trackReviewFrames(samples []float64, r request) []fineFrame {
	lo := int(math.Floor(analysisRate / r.High))
	hi := int(math.Ceil(analysisRate / r.Low))
	if lo < 1 {
		lo = 1
	}
	// 短窗下长滞后只剩极少重叠样点，相关峰不可信；把搜索上界限制在
	// “窗长 - 最小重叠”以内（G4/A4 的滞后约 18–21，远在界内）。
	searchHi := hi
	if cap := reviewWindow - reviewMinOverlap; searchHi > cap {
		searchHi = cap
	}
	out := make([]fineFrame, 0, len(samples)/reviewHop+1)
	for at := 0; at+reviewWindow <= len(samples); at += reviewHop {
		chunk := samples[at : at+reviewWindow]
		x, rms := centered(chunk)
		f := fineFrame{t: float64(at+reviewWindow/2) / analysisRate, rms: rms}
		if rms >= .012 {
			scores := correlations(x, lo, hi)
			k := pickPeak(scores, lo, searchHi)
			if k != 0 {
				f.conf = scores[k]
				hz := analysisRate / refine(scores, k)
				if f.conf >= reviewConfGate && hz >= r.Low && hz <= r.High {
					f.hz = hz
					f.voiced = true
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// soundGroups 用 2 ms 能量块找发声区间；高于自适应门槛的连续块为一组，
// 静音块天然把一次推弦宿主、独立短音和末尾重起音分开。
func soundGroups(samples []float64) []soundGroup {
	blocks := len(samples) / reviewBlock
	if blocks == 0 {
		return nil
	}
	blockRMS := make([]float64, blocks)
	peak := 0.0
	for b := 0; b < blocks; b++ {
		sum := 0.0
		for _, v := range samples[b*reviewBlock : (b+1)*reviewBlock] {
			sum += v * v
		}
		blockRMS[b] = math.Sqrt(sum / reviewBlock)
		if blockRMS[b] > peak {
			peak = blockRMS[b]
		}
	}
	gate := math.Max(.012, .04*peak)
	var groups []soundGroup
	in := false
	startBlock := 0
	for b := 0; b < blocks; b++ {
		active := blockRMS[b] > gate
		switch {
		case active && !in:
			in = true
			startBlock = b
		case !active && in:
			in = false
			groups = append(groups, makeGroup(startBlock, b, samples))
		}
	}
	if in {
		groups = append(groups, makeGroup(startBlock, blocks, samples))
	}
	return groups
}

func makeGroup(startBlock, endBlock int, samples []float64) soundGroup {
	s0, s1 := startBlock*reviewBlock, endBlock*reviewBlock
	if s1 > len(samples) {
		s1 = len(samples)
	}
	return soundGroup{startSample: s0, endSample: s1, start: float64(s0) / analysisRate, end: float64(s1) / analysisRate}
}

func framesInGroup(frames []fineFrame, g soundGroup) []fineFrame {
	out := make([]fineFrame, 0, len(frames))
	for _, f := range frames {
		if f.t >= g.start && f.t <= g.end {
			out = append(out, f)
		}
	}
	return out
}

// groupStablePitch 返回组内窗完全落在组内的可信帧、其中位频率与音名。
func groupStablePitch(frames []fineFrame, g soundGroup, r request) (float64, int, string, []fineFrame) {
	half := reviewWindowSec() / 2
	var stable []fineFrame
	var hs []float64
	for _, f := range frames {
		if !f.voiced {
			continue
		}
		if f.t-half >= g.start-1e-9 && f.t+half <= g.end+1e-9 {
			stable = append(stable, f)
			hs = append(hs, f.hz)
		}
	}
	if len(hs) == 0 {
		for _, f := range frames {
			if f.voiced {
				stable = append(stable, f)
				hs = append(hs, f.hz)
			}
		}
	}
	if len(hs) == 0 {
		return 0, 0, "", nil
	}
	hz := medianFloat(hs)
	midi, _ := tuning(hz, r.A4)
	return hz, midi, noteName(midi), stable
}

// fitBend 在一个能量组内识别一次上推弦，并用两翼直线外推重建三个拐角：
// 短窗密帧的音分轮廓近似真实音分曲线的窗内平均，斜坡中段（距拐角超过半窗）
// 不受拐角平滑影响，两条侧翼直线与稳定音水平线的交点即起点/回原位，
// 两线交点即最高拐角，因此峰值幅度也不受峰顶被窗展宽压低的影响。
func fitBend(frames []fineFrame, g soundGroup, r request) (BendReview, bool) {
	v := make([]fineFrame, 0, len(frames))
	var initial []float64
	for _, f := range frames {
		if !f.voiced {
			continue
		}
		v = append(v, f)
		if f.t <= g.start+0.045 {
			initial = append(initial, f.hz)
		}
	}
	if len(v) < 8 {
		return BendReview{}, false
	}
	if len(initial) < 3 {
		for _, f := range v[:minInt(20, len(v))] {
			initial = append(initial, f.hz)
		}
	}
	baseHz := medianFloat(initial)
	if baseHz <= 0 {
		return BendReview{}, false
	}
	c := make([]float64, len(v))
	maxC := -1e9
	pidx := 0
	for i, f := range v {
		c[i] = 1200 * math.Log2(f.hz/baseHz)
		if c[i] > maxC {
			maxC = c[i]
			pidx = i
		}
	}
	if maxC < reviewMinExcursion {
		return BendReview{}, false
	}
	pCoarse := v[pidx].t
	enter := math.Max(22, .15*maxC)
	sIdx := pidx
	for sIdx > 0 && c[sIdx] > enter {
		sIdx--
	}
	eIdx := pidx
	for eIdx < len(v)-1 && c[eIdx] > enter {
		eIdx++
	}
	sCoarse, eCoarse := v[sIdx].t, v[eIdx].t
	lowBand, highBand := reviewFlankLow*maxC, reviewFlankHigh*maxC

	upSlope, upInt, nUp := lineFitMS(v, c, func(i int) bool {
		t := v[i].t
		return t >= sCoarse-.015 && t <= pCoarse+.004 && c[i] >= lowBand && c[i] <= highBand
	})
	dnSlope, dnInt, nDn := lineFitMS(v, c, func(i int) bool {
		t := v[i].t
		return t >= pCoarse-.004 && t <= eCoarse+.015 && c[i] >= lowBand && c[i] <= highBand
	})
	if nUp < 3 || nDn < 3 || upSlope <= 0 || dnSlope >= 0 {
		return BendReview{}, false
	}

	// c(ms) = slope*xMs + intercept；与 c=0（相对基音）相交得到起、回位置。
	start := (-upInt / upSlope) / 1000
	end := (-dnInt / dnSlope) / 1000
	peakMs := (dnInt - upInt) / (upSlope - dnSlope)
	peak := peakMs / 1000
	peakOffset := upSlope*peakMs + upInt

	if !(start >= g.start-.02 && start <= peak+.005 && peak <= end+.005 && end <= g.end+.02) {
		return BendReview{}, false
	}
	// 合理的推弦时长：每段至少 3 ms、总长不超过组时长。
	if peak-start < .003 || end-peak < .003 || end-start > g.end-g.start+.02 {
		return BendReview{}, false
	}
	if peakOffset < .6*maxC || peakOffset > 1.5*maxC {
		return BendReview{}, false
	}

	baseMIDI, _ := tuning(baseHz, r.A4)
	peakHz := baseHz * math.Pow(2, peakOffset/1200)
	peakMIDI, _ := tuning(peakHz, r.A4)
	halfWin := reviewWindowSec() / 2
	// 推弦前稳定段：时间上早于起点半个窗，保证帧窗完全位于弯音之前。
	preFrames := framesWhere(frames, func(f fineFrame) bool {
		return f.voiced && f.t <= start-halfWin && f.t >= g.start-halfWin
	})
	preBias, preSpread, nPre := centsStats(preFrames, temperedHz(baseMIDI, r.A4))
	confSum, confN := 0.0, 0
	for _, f := range frames {
		if f.voiced && f.t >= start && f.t <= end {
			confSum += f.conf
			confN++
		}
	}
	conf := 0.0
	if confN > 0 {
		conf = confSum / float64(confN)
	}

	return BendReview{
		Direction:         "up",
		Start:             roundMS(start),
		Peak:              roundMS(peak),
		End:               roundMS(end),
		StartMS:           math.Round(start*10000) / 10,
		PeakMS:            math.Round(peak*10000) / 10,
		EndMS:             math.Round(end*10000) / 10,
		UpMS:              math.Round((peak-start)*10000) / 10,
		DownMS:            math.Round((end-peak)*10000) / 10,
		BaseHz:            roundHz(baseHz),
		BaseLabel:         noteName(baseMIDI),
		BaseMIDI:          baseMIDI,
		PeakHz:            roundHz(peakHz),
		PeakLabel:         noteName(peakMIDI),
		PeakMIDI:          peakMIDI,
		MaxOffsetCents:    math.Round(peakOffset*10) / 10,
		MeasuredPeakCents: math.Round(maxC*10) / 10,
		StableBiasCents:   math.Round(preBias*10) / 10,
		StableSpreadCents: math.Round(preSpread*10) / 10,
		StableFrames:      nPre,
		ListenStart:       roundMS(start),
		ListenEnd:         roundMS(end),
		Confidence:        math.Round(conf*1000) / 1000,
	}, true
}

func framesWhere(frames []fineFrame, keep func(fineFrame) bool) []fineFrame {
	out := make([]fineFrame, 0, len(frames))
	for _, f := range frames {
		if keep(f) {
			out = append(out, f)
		}
	}
	return out
}

func centsStats(frames []fineFrame, targetHz float64) (mean, std float64, n int) {
	if targetHz <= 0 || len(frames) == 0 {
		return 0, 0, 0
	}
	cents := make([]float64, len(frames))
	sum := 0.0
	for i, f := range frames {
		cents[i] = 1200 * math.Log2(f.hz/targetHz)
		sum += cents[i]
	}
	n = len(frames)
	mean = sum / float64(n)
	var variance float64
	for _, c := range cents {
		d := c - mean
		variance += d * d
	}
	std = math.Sqrt(variance / float64(n))
	return mean, std, n
}

func temperedHz(midi int, a4 float64) float64 {
	return a4 * math.Pow(2, float64(midi-69)/12)
}

// lineFitMS 对选中帧拟合 c = slope*timeMS + intercept。
func lineFitMS(frames []fineFrame, c []float64, keep func(i int) bool) (slope, intercept float64, n int) {
	var sx, sy, sxx, sxy float64
	for i := range frames {
		if !keep(i) {
			continue
		}
		x := frames[i].t * 1000
		y := c[i]
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
		n++
	}
	if n < 2 {
		return 0, 0, n
	}
	den := float64(n)*sxx - sx*sx
	if math.Abs(den) < 1e-9 {
		return 0, 0, n
	}
	slope = (float64(n)*sxy - sx*sy) / den
	intercept = (sy - slope*sx) / float64(n)
	return slope, intercept, n
}

func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	insertionSort(sorted)
	return sorted[len(sorted)/2]
}

func insertionSort(a []float64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func roundMS(t float64) float64 { return math.Round(t*1000) / 1000 }
func roundHz(h float64) float64 { return math.Round(h*100) / 100 }
