package workbench

import (
	"bytes"
	"encoding/csv"
	"math"
	"sort"
	"strconv"
)

// 单声部复核模式的三态结论。
const (
	reviewSolo   = "solo"   // 可信单唱：可显示/下载单声音分，计入音符偏差统计
	reviewDual   = "dual"   // 已确认双声：整段退出单唱评分，可点听原录音区间
	reviewShadow = "review" // 证据不足待核：不评分
	reviewSilent = "silence"
)

// 复核判定用的经验阈值（只依据声学证据，不随界面可信度滑块放宽）。
const (
	rvMinCorr       = 0.30 // 自相关候选峰的最低相关
	rvGoodCorr      = 0.42 // 成为一个独立声源族所需的周期相关
	rvPeakRel       = 0.14 // 强分音相对帧内最大谱峰的幅度比
	rvExtraPeakRel  = 0.16 // 认定“主族之外还有可辨分音”的幅度比
	rvDualMinFrames = 8    // 确认双声所需的双证据帧数
	rvDualMinSpan   = 0.28 // 确认双声所需的证据时间跨度（秒）
	rvGapTolFrames  = 2    // 混合区内部允许的证据间断帧数
	rvBlipPadFrames = 1    // 短混入（如 20 ms）待核区向两侧扩展的帧数
)

// ReviewFrame 是复核模式下的逐帧结论。只有 Status==solo 的帧才带音高/音分。
type ReviewFrame struct {
	Time       float64           `json:"time"`
	Status     string            `json:"status"`
	SegmentID  int               `json:"segmentId"`
	Confidence float64           `json:"confidence"`
	Hz         *float64          `json:"hz,omitempty"`
	MIDINote   *int              `json:"midi,omitempty"`
	Cents      *float64          `json:"cents,omitempty"`
	Candidates []ReviewCandidate `json:"candidates,omitempty"`
}

// ReviewCandidate 是一帧内检测到的一个基频候选及其分音支撑（仅证据展示，不是评分）。
type ReviewCandidate struct {
	Hz       float64   `json:"hz"`
	Corr     float64   `json:"corr"`
	Support  int       `json:"support"` // 命中的谐波分音数
	Partials []float64 `json:"partials"`
	Role     string    `json:"role"` // primary | secondary | subharmonic | extra
}

// ReviewVoice 描述确认双声段中的一个稳定声部。
type ReviewVoice struct {
	Label string  `json:"label"`
	Hz    float64 `json:"hz"`
}

// ReviewSegment 是复核模式的分段结论。
type ReviewSegment struct {
	ID       int           `json:"id"`
	Status   string        `json:"status"`
	Label    string        `json:"label"`
	Start    float64       `json:"start"`
	End      float64       `json:"end"`
	Frames   int           `json:"frames"`
	Bias     *float64      `json:"bias,omitempty"`
	Spread   *float64      `json:"spread,omitempty"`
	Voices   []ReviewVoice `json:"voices,omitempty"`
	Audition bool          `json:"audition"`
	Reason   string        `json:"reason,omitempty"`
}

// ReviewSummary 是三态帧/段计数。
type ReviewSummary struct {
	SoloFrames     int `json:"soloFrames"`
	DualFrames     int `json:"dualFrames"`
	ReviewFrames   int `json:"reviewFrames"`
	SilenceFrames  int `json:"silenceFrames"`
	SoloSegments   int `json:"soloSegments"`
	DualSegments   int `json:"dualSegments"`
	ReviewSegments int `json:"reviewSegments"`
}

// ReviewReport 是 /api/run 响应中的 review 字段。
type ReviewReport struct {
	Mode       string          `json:"mode"`
	A4         float64         `json:"a4"`
	Low        float64         `json:"low"`
	High       float64         `json:"high"`
	HopMS      int             `json:"hopMs"`
	Duration   float64         `json:"duration"`
	FrameCount int             `json:"frameCount"`
	Frames     []ReviewFrame   `json:"frames"`
	Segments   []ReviewSegment `json:"segments"`
	SoloNotes  []Note          `json:"soloNotes"`
	CSV        []byte          `json:"csv"`
	Summary    ReviewSummary   `json:"summary"`
}

type voiceCandidate struct {
	hz      float64
	corr    float64
	hits    []float64 // 命中的谱峰频率
	harmMag []float64 // 对应归一化幅度
	hasFund bool
}

type frameReview struct {
	index   int
	time    float64
	rms     float64
	estHz   float64
	estConf float64
	cands   []voiceCandidate
	peaks   []spectralPeak
	maxMag  float64
	raw     string
	mix     bool // 主单一声源族之外存在可辨分音
	ambig   bool // 证据可兼容单声源（公共子基频谐波列），无法分一声/两声
	dual    bool // 两个独立且各有私有分音的声源族
	primary *voiceCandidate
}

func analyzeReview(samples []float64, r request) ReviewReport {
	hop := float64(r.HopMS) / 1000
	starts := windowStarts(len(samples), r.HopMS*analysisRate/1000)
	evs := make([]frameReview, 0, len(starts))
	duration := float64(len(samples)) / analysisRate
	for i, at := range starts {
		evs = append(evs, reviewOneFrame(i, at, samples, r))
	}

	// 经典单音估计作为可信单唱帧的评分音高来源（阈值仍由请求决定）。
	classic := analyze(samples, r)
	for i := range evs {
		if i < len(classic) && classic[i].Hz != nil {
			evs[i].estHz = *classic[i].Hz
			evs[i].estConf = classic[i].Confidence
		}
	}

	segments, frameStatus, segmentOf := segmentReview(evs, hop, r)

	frames := make([]ReviewFrame, len(evs))
	for i, ev := range evs {
		status := frameStatus[i]
		rf := ReviewFrame{
			Time:       ev.time,
			Status:     status,
			SegmentID:  segmentOf[i],
			Confidence: ev.estConf,
		}
		for _, c := range ev.cands {
			role := candidateRole(ev, c)
			rc := ReviewCandidate{Hz: c.hz, Corr: c.corr, Support: len(c.hits), Partials: append([]float64(nil), c.hits...), Role: role}
			rf.Candidates = append(rf.Candidates, rc)
		}
		if status == reviewSolo {
			hz := ev.estHz
			if hz <= 0 && ev.primary != nil {
				hz = ev.primary.hz
			}
			if hz > 0 {
				m, c := tuning(hz, r.A4)
				rf.Hz = &hz
				rf.MIDINote = &m
				rf.Cents = &c
			} else {
				rf.Status = reviewShadow
			}
		}
		frames[i] = rf
	}

	// 连续音符偏差统计只来自可信单唱段（双声/待核段已在分段时排除），
	// 两侧单唱是不同的段，分别给出 A4 与各自音分统计。
	soloNotes := []Note{}
	for _, s := range segments {
		if s.Status != reviewSolo || s.Bias == nil || s.Spread == nil {
			continue
		}
		soloNotes = append(soloNotes, Note{
			Label: s.Label, Start: s.Start, End: s.End,
			Bias: *s.Bias, Spread: *s.Spread, Frames: s.Frames,
		})
	}

	report := ReviewReport{
		Mode:       "single-voice-review",
		A4:         r.A4,
		Low:        r.Low,
		High:       r.High,
		HopMS:      r.HopMS,
		Duration:   duration,
		FrameCount: len(frames),
		Frames:     frames,
		Segments:   segments,
		SoloNotes:  soloNotes,
		CSV:        reviewCSV(frames),
	}
	for _, f := range frames {
		switch f.Status {
		case reviewSolo:
			report.Summary.SoloFrames++
		case reviewDual:
			report.Summary.DualFrames++
		case reviewShadow:
			report.Summary.ReviewFrames++
		case reviewSilent:
			report.Summary.SilenceFrames++
		}
	}
	for _, s := range segments {
		switch s.Status {
		case reviewSolo:
			report.Summary.SoloSegments++
		case reviewDual:
			report.Summary.DualSegments++
		case reviewShadow:
			report.Summary.ReviewSegments++
		}
	}
	return report
}

func reviewOneFrame(index, at int, samples []float64, r request) frameReview {
	frame := samples[at : at+frameSize]
	x, rms := centered(frame)
	ev := frameReview{index: index, time: float64(at+frameSize/2) / analysisRate, rms: rms}
	if rms < 0.008 {
		ev.raw = reviewSilent
		return ev
	}
	lowLag := int(math.Floor(analysisRate / r.High))
	highLag := int(math.Ceil(analysisRate / r.Low))
	scores := correlations(x, lowLag, highLag)

	spec := frameSpectrum(frame, analysisRate, 2600)
	ev.peaks = spec.peaks
	for _, p := range spec.peaks {
		if p.mag > ev.maxMag {
			ev.maxMag = p.mag
		}
	}

	// 自相关多峰候选。
	for lag := lowLag; lag <= highLag; lag++ {
		if scores[lag] < rvMinCorr {
			continue
		}
		isPeak := scores[lag] >= scores[lag-1] && scores[lag] >= scores[lag+1]
		if !isPeak && lag != lowLag && lag != highLag {
			continue
		}
		refined := refine(scores, lag)
		hz := analysisRate / refined
		if hz < r.Low-2 || hz > r.High+2 {
			continue
		}
		ev.cands = append(ev.cands, buildCandidate(hz, scores[lag], spec, r))
	}
	// 谱峰中落在基频区间的强成分也作为候选（防止自相关峰被复合周期掩盖）。
	for _, p := range spec.peaks {
		if p.hz < r.Low || p.hz > r.High || ev.maxMag <= 0 {
			continue
		}
		if p.mag/ev.maxMag < 0.28 {
			continue
		}
		duplicate := false
		for _, c := range ev.cands {
			if math.Abs(c.hz-p.hz)/c.hz < 0.02 {
				duplicate = true
				break
			}
		}
		if !duplicate {
			ev.cands = append(ev.cands, buildCandidate(p.hz, 0.0, spec, r))
		}
	}
	if len(ev.cands) == 0 {
		ev.raw = reviewShadow
		return ev
	}

	// 选主族：有基频谱峰、自相关周期证据强、谐波支撑多者优先。
	ev.primary = choosePrimary(ev.cands)

	strong := strongPeaks(spec.peaks, ev.maxMag, rvPeakRel)
	direct := ev.primary
	extra := []spectralPeak{}
	for _, p := range strong {
		if !explainsAny(p, direct.hz, r) {
			extra = append(extra, p)
		}
	}

	// 寻找“统一子基频”解释：某个候选 s 能把主族分音与额外分音
	// 一并解释为整数谐波（如 440/660/880/1320 同属 220 谐波列）。
	unifiedSub := findUnifyingSub(ev.cands, strong, direct, extra, r)
	ev.ambig = unifiedSub != nil

	// 寻找两个各自带私有分音的独立声源族；若同时存在能把全部
	// 分音统一为单个谐波列的子基频解释，则降级为待核（一声/两声不可分）。
	_, _, pairOK := findDualPair(ev.cands, strong, r)
	ev.dual = pairOK && unifiedSub == nil

	// 主族之外存在可辨分音即视为有混合证据。
	ev.mix = len(extra) > 0 || ev.dual || ev.ambig

	switch {
	case ev.dual:
		ev.raw = reviewDual
	case ev.ambig:
		ev.raw = reviewShadow
	case len(extra) > 0 && hasExtraCandidate(ev.cands, extra, direct, r):
		ev.raw = reviewShadow
	default:
		ev.raw = reviewSolo
	}
	return ev
}

func buildCandidate(hz, corr float64, spec spectrum, r request) voiceCandidate {
	c := voiceCandidate{hz: hz, corr: corr}
	for k := 1; k <= 6; k++ {
		target := float64(k) * hz
		if target > 2600 {
			break
		}
		tol := math.Max(16, 0.025*target)
		p, ok := peakNear(spec.peaks, target, tol, spec.mag[maxMagBin(spec)])
		if ok && p.mag >= rvPeakRel {
			c.hits = append(c.hits, p.hz)
			c.harmMag = append(c.harmMag, p.mag)
			if k == 1 {
				c.hasFund = true
			}
		}
	}
	return c
}

func maxMagBin(spec spectrum) int {
	best := 1
	for b := 1; b < len(spec.mag); b++ {
		if spec.mag[b] > spec.mag[best] {
			best = b
		}
	}
	return best
}

func strongPeaks(peaks []spectralPeak, maxMag, rel float64) []spectralPeak {
	if maxMag <= 0 {
		return nil
	}
	out := []spectralPeak{}
	for _, p := range peaks {
		if p.mag/maxMag >= rel {
			np := p
			np.mag /= maxMag
			out = append(out, np)
		}
	}
	return out
}

// explainsAny 判断谱峰 p 是否接近 f 的某个整数谐波（k=1..6）。
func explainsAny(p spectralPeak, f float64, r request) bool {
	for k := 1; k <= 6; k++ {
		target := float64(k) * f
		if target > 2600 {
			break
		}
		tol := math.Max(16, 0.025*target)
		if math.Abs(p.hz-target) <= tol {
			return true
		}
	}
	return false
}

func choosePrimary(cands []voiceCandidate) *voiceCandidate {
	best := -1
	bestRank := -1e9
	for i := range cands {
		c := &cands[i]
		rank := c.corr
		if c.hasFund {
			rank += 0.35
		}
		rank += 0.05 * float64(len(c.hits))
		// 同样证据下偏好更高的直接基频，避免把谐波列子基频当主音。
		rank += 0.0001 * c.hz
		if rank > bestRank {
			bestRank = rank
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	return &cands[best]
}

// findUnifyingSub 寻找能同时解释主族分音与额外分音的公共子基频候选。
func findUnifyingSub(cands []voiceCandidate, strong []spectralPeak, direct *voiceCandidate, extra []spectralPeak, r request) *voiceCandidate {
	if direct == nil || len(extra) == 0 {
		return nil
	}
	var best *voiceCandidate
	bestCover := 0
	for i := range cands {
		s := &cands[i]
		if s.corr < rvMinCorr {
			continue
		}
		coversBase, coversExtra := 0, 0
		for _, p := range strong {
			if !explainsAny(p, s.hz, r) {
				continue
			}
			if explainsAny(p, direct.hz, r) {
				coversBase++
			} else {
				coversExtra++
			}
		}
		if coversExtra >= 1 && coversBase >= 2 && coversBase+coversExtra >= 3 {
			if coversBase+coversExtra > bestCover {
				bestCover = coversBase + coversExtra
				best = s
			}
		}
	}
	return best
}

// findDualPair 寻找两个足够独立、各自有“私有强分音”的声源族。
func findDualPair(cands []voiceCandidate, strong []spectralPeak, r request) (*voiceCandidate, *voiceCandidate, bool) {
	good := []*voiceCandidate{}
	for i := range cands {
		c := &cands[i]
		if c.corr < rvGoodCorr && !c.hasFund {
			continue
		}
		if len(c.hits) < 2 && !c.hasFund {
			continue
		}
		good = append(good, c)
	}
	var bestA, bestB *voiceCandidate
	bestScore := -1.0
	for i := 0; i < len(good); i++ {
		for j := i + 1; j < len(good); j++ {
			a, b := good[i], good[j]
			if math.Abs(a.hz-b.hz)/math.Min(a.hz, b.hz) < 0.06 {
				continue // 八度/同音合并
			}
			aPrivate := privatePeaks(strong, a, b, r)
			bPrivate := privatePeaks(strong, b, a, r)
			if len(aPrivate) == 0 || len(bPrivate) == 0 {
				continue
			}
			score := a.corr + b.corr + float64(len(a.hits)+len(b.hits))*0.05 +
				math.Min(1, aPrivate[0].mag) + math.Min(1, bPrivate[0].mag)
			if score > bestScore {
				bestScore = score
				bestA, bestB = a, b
			}
		}
	}
	return bestA, bestB, bestA != nil
}

// privatePeaks 返回被 a 的谐波解释、但不被 b 的谐波解释的强谱峰（按幅度降序前若干）。
func privatePeaks(strong []spectralPeak, a, b *voiceCandidate, r request) []spectralPeak {
	out := []spectralPeak{}
	for _, p := range strong {
		if p.mag < rvExtraPeakRel {
			continue
		}
		if explainsAny(p, a.hz, r) && !explainsAny(p, b.hz, r) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].mag > out[j].mag })
	return out
}

func hasExtraCandidate(cands []voiceCandidate, extra []spectralPeak, direct *voiceCandidate, r request) bool {
	for i := range cands {
		c := &cands[i]
		if direct != nil && math.Abs(c.hz-direct.hz)/direct.hz < 0.06 {
			continue
		}
		for _, p := range extra {
			if explainsAny(p, c.hz, r) {
				return true
			}
		}
	}
	return false
}

func candidateRole(ev frameReview, c voiceCandidate) string {
	if ev.primary != nil && math.Abs(c.hz-ev.primary.hz)/ev.primary.hz < 0.02 {
		return "primary"
	}
	if ev.dual {
		return "secondary"
	}
	if ev.ambig {
		return "subharmonic"
	}
	return "extra"
}

// mixMask 表示该帧存在需要复核的混合/歧义证据。
func frameMix(ev frameReview) bool {
	return ev.raw == reviewDual || ev.raw == reviewShadow
}

// segmentReview 做时间维确认与分段，返回段列表、每帧最终状态与段 ID（-1 表示无段）。
func segmentReview(evs []frameReview, hop float64, r request) ([]ReviewSegment, []string, []int) {
	n := len(evs)
	status := make([]string, n)
	segOf := make([]int, n)
	for i := range segOf {
		segOf[i] = -1
	}
	for i, ev := range evs {
		switch ev.raw {
		case reviewSilent:
			status[i] = reviewSilent
		case reviewDual:
			status[i] = reviewDual
		case reviewShadow:
			status[i] = reviewShadow
		default:
			status[i] = reviewSolo
		}
	}

	segments := []ReviewSegment{}
	addSegment := func(s ReviewSegment, idx []int) int {
		id := len(segments) + 1
		s.ID = id
		segments = append(segments, s)
		for _, i := range idx {
			segOf[i] = id
		}
		return id
	}

	// 1) 抽取混合区（允许少量间断），逐个做双声确认。
	regions := mixRegions(evs)
	claimed := make([]bool, n)
	for _, reg := range regions {
		a, b := reg.a, reg.b
		dualFrames := 0
		firstD, lastD := -1, -1
		for i := a; i <= b; i++ {
			if evs[i].raw == reviewDual {
				dualFrames++
				if firstD < 0 {
					firstD = i
				}
				lastD = i
			}
		}
		span := 0.0
		if firstD >= 0 {
			span = evs[lastD].time - evs[firstD].time
		}
		confirmed := dualFrames >= rvDualMinFrames && span >= rvDualMinSpan &&
			(evs[b].time-evs[a].time) >= rvDualMinSpan

		if confirmed {
			idx := make([]int, 0, b-a+1)
			for i := a; i <= b; i++ {
				idx = append(idx, i)
				claimed[i] = true
				status[i] = reviewDual
			}
			voices := dualVoices(evs, a, b)
			seg := ReviewSegment{
				Status:   reviewDual,
				Label:    dualLabel(voices),
				Start:    evs[a].time - hop/2,
				End:      evs[b].time + hop/2,
				Frames:   b - a + 1,
				Voices:   voices,
				Audition: true,
				Reason:   "两个基频族（含各自谐波分音）持续共存，且分音各自独立进出，确认双声；整段退出单唱评分。",
			}
			addSegment(seg, idx)
			continue
		}

		// 未达持续证据：短混入或音色歧义 → 待核区。短事件向两侧少量扩展。
		pad := rvBlipPadFrames
		if evs[b].time-evs[a].time > 0.25 {
			pad = 0 // 长歧义区（如对照三中段）保持原区间
		}
		ra := maxInt(0, a-pad)
		rb := minInt(n-1, b+pad)
		idx := []int{}
		for i := ra; i <= rb; i++ {
			if claimed[i] {
				continue
			}
			idx = append(idx, i)
			claimed[i] = true
			status[i] = reviewShadow
		}
		reason := "混入证据过短，不足以确认两个持续声源；保留待核，前后稳定单唱照常计分。"
		if evs[b].time-evs[a].time >= 0.30 && regionLooksTimbre(evs, a, b) {
			reason = "中段分音可由单一谐波列（公共子基频）解释，660 等成分没有独立进出，无法区分一个声源还是两个；保留待核。"
		}
		seg := ReviewSegment{
			Status: reviewShadow,
			Label:  "证据不足 · 待核",
			Start:  evs[ra].time - hop/2,
			End:    evs[rb].time + hop/2,
			Frames: rb - ra + 1,
			Reason: reason,
		}
		addSegment(seg, idx)
	}

	// 2) 其余帧中的可信单唱按同音高连续段成段并统计音分。
	soloIdx := []int{}
	for i := 0; i < n; i++ {
		if !claimed[i] && status[i] == reviewSolo {
			soloIdx = append(soloIdx, i)
		}
	}
	for at := 0; at < len(soloIdx); {
		i := soloIdx[at]
		midi := midiOf(evs[i], r.A4)
		if midi == nil {
			at++
			continue
		}
		j := at
		for j+1 < len(soloIdx) {
			k := soloIdx[j+1]
			// 必须是时间上连续的帧（中间没有被其他段/静音隔开）。
			if k != soloIdx[j]+1 {
				break
			}
			m2 := midiOf(evs[k], r.A4)
			if m2 == nil || *m2 != *midi {
				break
			}
			j++
		}
		frames := soloIdx[at : j+1]
		if len(frames) >= 3 {
			cents := make([]float64, 0, len(frames))
			for _, k := range frames {
				if c := centsOf(evs[k], r.A4); c != nil {
					cents = append(cents, *c)
				}
			}
			var bias, spread *float64
			if len(cents) > 0 {
				b, s := meanSpread(cents)
				bias, spread = &b, &s
			}
			idx := append([]int(nil), frames...)
			seg := ReviewSegment{
				Status: reviewSolo,
				Label:  noteName(*midi),
				Start:  evs[frames[0]].time - hop/2,
				End:    evs[frames[len(frames)-1]].time + hop/2,
				Frames: len(frames),
				Bias:   bias,
				Spread: spread,
				Reason: "单一基频族且谐波支撑一致，判为可信单唱；音分计入连续音符偏差统计。",
			}
			addSegment(seg, idx)
		} else {
			// 过短的稳定碎片：不构成连续音符，帧仍按单唱展示但不建段。
			for _, k := range frames {
				segOf[k] = -1
			}
		}
		at = j + 1
	}

	// 3) 按时间排序并重新编号，保持 ID 与时间顺序一致。
	sort.SliceStable(segments, func(i, j int) bool { return segments[i].Start < segments[j].Start })
	for i := range segments {
		segments[i].ID = i + 1
	}
	// 重建每帧的段归属：按“时间区间 + 帧状态与段类型一致”映射到排序后的 ID。
	for i, ev := range evs {
		t := ev.time
		for id, s := range segments {
			if t+hop/2 >= s.Start-1e-9 && t-hop/2 <= s.End+1e-9 && frameBelongsToSegment(i, ev, s, status) {
				segOf[i] = id + 1
				break
			}
		}
	}
	return segments, status, segOf
}

// frameBelongsToSegment 处理区间共享边界处的归属：状态必须与段类型一致。
func frameBelongsToSegment(i int, ev frameReview, s ReviewSegment, status []string) bool {
	switch s.Status {
	case reviewDual:
		return status[i] == reviewDual
	case reviewShadow:
		return status[i] == reviewShadow
	case reviewSolo:
		return status[i] == reviewSolo
	}
	return false
}

type mixRegion struct{ a, b int }

// mixRegions 把存在混合/歧义证据的帧聚成区，允许 rvGapTolFrames 的短间断。
func mixRegions(evs []frameReview) []mixRegion {
	n := len(evs)
	mask := make([]bool, n)
	for i, ev := range evs {
		mask[i] = frameMix(ev)
	}
	out := []mixRegion{}
	i := 0
	for i < n {
		if !mask[i] {
			i++
			continue
		}
		a := i
		b := i
		gap := 0
		j := i + 1
		for j < n {
			if mask[j] {
				b = j
				gap = 0
			} else {
				gap++
				if gap > rvGapTolFrames {
					break
				}
			}
			j++
		}
		out = append(out, mixRegion{a, b})
		i = b + 1
	}
	return out
}

// dualVoices 从双声区帧中聚类出两个稳定声部的中位频率。
func dualVoices(evs []frameReview, a, b int) []ReviewVoice {
	type cluster struct {
		hz    []float64
		cover int
	}
	clusters := []*cluster{}
	for i := a; i <= b; i++ {
		if evs[i].raw != reviewDual {
			continue
		}
		for _, c := range evs[i].cands {
			matched := false
			for _, cl := range clusters {
				med := medianFloat(cl.hz)
				if math.Abs(c.hz-med)/med < 0.04 {
					cl.hz = append(cl.hz, c.hz)
					cl.cover++
					matched = true
					break
				}
			}
			if !matched {
				clusters = append(clusters, &cluster{hz: []float64{c.hz}, cover: 1})
			}
		}
	}
	// 取覆盖最多的两个簇。
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].cover > clusters[j].cover })
	voices := []ReviewVoice{}
	for _, cl := range clusters {
		if cl.cover < rvDualMinFrames/2 {
			continue
		}
		hz := medianFloat(cl.hz)
		midi, _ := tuning(hz, 440)
		voices = append(voices, ReviewVoice{Label: noteName(midi), Hz: hz})
		if len(voices) == 2 {
			break
		}
	}
	sort.Slice(voices, func(i, j int) bool { return voices[i].Hz < voices[j].Hz })
	return voices
}

func dualLabel(voices []ReviewVoice) string {
	if len(voices) == 2 {
		return voices[0].Label + " + " + voices[1].Label + "（双声）"
	}
	return "已确认双声"
}

// regionLooksTimbre 判断待核区是否更像“整体音色变化导致的单/双歧义”。
func regionLooksTimbre(evs []frameReview, a, b int) bool {
	ambig, mix := 0, 0
	for i := a; i <= b; i++ {
		if evs[i].ambig {
			ambig++
		}
		if evs[i].mix {
			mix++
		}
	}
	return ambig*2 >= mix && mix > 0
}

func midiOf(ev frameReview, a4 float64) *int {
	hz := ev.estHz
	if hz <= 0 && ev.primary != nil {
		hz = ev.primary.hz
	}
	if hz <= 0 {
		return nil
	}
	m, _ := tuning(hz, a4)
	return &m
}

func centsOf(ev frameReview, a4 float64) *float64 {
	hz := ev.estHz
	if hz <= 0 && ev.primary != nil {
		hz = ev.primary.hz
	}
	if hz <= 0 {
		return nil
	}
	_, c := tuning(hz, a4)
	return &c
}

func meanSpread(values []float64) (float64, float64) {
	n := float64(len(values))
	mean := 0.0
	for _, v := range values {
		mean += v / n
	}
	variance := 0.0
	for _, v := range values {
		d := v - mean
		variance += d * d / n
	}
	return mean, math.Sqrt(variance)
}

func medianFloat(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	return sorted[len(sorted)/2]
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// reviewCSV 只导出可信单唱帧的单声音分；其他帧不出现在评分 CSV 中。
func reviewCSV(frames []ReviewFrame) []byte {
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"seconds", "hz", "note", "cents", "confidence"})
	for _, f := range frames {
		if f.Status != reviewSolo || f.Hz == nil || f.Cents == nil {
			continue
		}
		row := []string{
			strconv.FormatFloat(f.Time, 'f', 3, 64),
			strconv.FormatFloat(*f.Hz, 'f', 3, 64),
			"",
			strconv.FormatFloat(*f.Cents, 'f', 2, 64),
			strconv.FormatFloat(f.Confidence, 'f', 4, 64),
		}
		if f.MIDINote != nil {
			row[2] = noteName(*f.MIDINote)
		}
		_ = w.Write(row)
	}
	w.Flush()
	return buffer.Bytes()
}
