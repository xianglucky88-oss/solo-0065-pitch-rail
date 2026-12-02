package workbench

import (
	"fmt"
	"sync"
)

// Clip 是同一采样时钟下的一段 PCM16 WAV 在排练时间轴上的状态。
type Clip struct {
	ID         string
	samples    []float64
	start      int    // 已确认/已知的整帧起点；待核未确认时为 -1
	lo, hi     int    // 可能起点范围（准确起点时 lo==hi==start）
	status     string // "exact" 或 "pending"
	candidates []int  // 待核时所有可解释同一段原声的整帧落点
}

// Choice 记录一个重叠区间当前选用的来源片段。
type Choice struct {
	From, To int    // 排练帧区间 [From,To)
	ClipID   string // 选中的来源；空串表示缺录
}

// RehearsalFrame 是统一排练时间轴上的一帧分析结果及其来源。
type RehearsalFrame struct {
	Frame       int      `json:"frame"`
	Time        float64  `json:"time"`
	Hz          *float64 `json:"hz"`
	MIDINote    *int     `json:"midi"`
	Note        string   `json:"note"`
	Cents       *float64 `json:"cents"`
	Confidence  float64  `json:"confidence"`
	Silent      bool     `json:"silent"` // 录到的静音：有来源但没有音高
	HasSource   bool     `json:"hasSource"`
	ClipID      string   `json:"clip"`     // 来源片段；缺录处为空
	SourceFrame int      `json:"srcFrame"` // 该段零基帧号；缺录处为 -1
}

// RehearsalNote 是统一时间轴上的连续音符区间，缺录会把音符切断。
type RehearsalNote struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Frames int     `json:"frames"`
}

type rehearsalSession struct {
	mu        sync.Mutex
	clips     map[string]*Clip
	order     []string
	choices   []Choice
	timeline  int // 时间轴总帧数（含尾部缺录）
	frames    []RehearsalFrame
	threshold float64
	a4        float64
	low, high float64
}

// newRehearsal 从三段校样描述建立会话。bAlign 是 B 的对齐结论；
// 待核未确认时 B 不能覆盖其他录音，已有落点的素材仍按原位置使用。
func newRehearsal(a, b, c *Clip, bAlign alignment) *rehearsalSession {
	s := &rehearsalSession{
		clips:     map[string]*Clip{},
		threshold: .74,
		a4:        proofA4Hz,
		low:       80,
		high:      900,
	}
	s.attach(a)
	s.attach(b)
	s.attach(c)
	b.status = bAlign.status
	if bAlign.status == "exact" {
		b.start = bAlign.start
		b.lo, b.hi = bAlign.start, bAlign.start
	} else {
		b.start = -1
		b.candidates = append([]int(nil), bAlign.candidates...)
	}
	s.rebuild()
	return s
}

func (s *rehearsalSession) attach(c *Clip) {
	if _, ok := s.clips[c.ID]; !ok {
		s.order = append(s.order, c.ID)
	}
	s.clips[c.ID] = c
}

// confirm 确认待核片段的整帧起点；起点必须落在其可能范围内。
func (s *rehearsalSession) confirm(id string, start int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.clips[id]
	if !ok {
		return fmt.Errorf("片段 %q 不存在", id)
	}
	if c.status != "pending" {
		return fmt.Errorf("片段 %q 不是待核状态", id)
	}
	if start < c.lo || start > c.hi {
		return fmt.Errorf("起点 %d 不在可能范围 %d..%d 内", start, c.lo, c.hi)
	}
	c.start = start
	c.status = "exact"
	c.lo, c.hi = start, start
	s.rebuild()
	return nil
}

// setChoice 在重叠处改选用于排练录音的来源，只允许在已落点片段覆盖的区间内改选。
func (s *rehearsalSession) setChoice(from, to int, clipID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if from < 0 || to <= from {
		return fmt.Errorf("改选区间无效")
	}
	if clipID != "" {
		c, ok := s.clips[clipID]
		if !ok || c.start < 0 {
			return fmt.Errorf("来源 %q 尚无确认落点，不能覆盖其他录音", clipID)
		}
		if from < c.start || to > c.start+len(c.samples) {
			return fmt.Errorf("改选区间超出 %q 的覆盖范围", clipID)
		}
	}
	merged := []Choice{}
	for _, ch := range s.choices {
		if ch.To <= from || ch.From >= to {
			merged = append(merged, ch)
			continue
		}
		if ch.From < from {
			merged = append(merged, Choice{ch.From, from, ch.ClipID})
		}
		if ch.To > to {
			merged = append(merged, Choice{to, ch.To, ch.ClipID})
		}
	}
	merged = append(merged, Choice{from, to, clipID})
	s.choices = merged
	s.rebuild()
	return nil
}

// rebuild 重新计算时间轴、来源解析与逐帧分析。试听、音高结果和逐帧下载共用这一版选源。
func (s *rehearsalSession) rebuild() {
	timeline := 0
	for _, id := range s.order {
		c := s.clips[id]
		if c.start >= 0 && c.start+len(c.samples) > timeline {
			timeline = c.start + len(c.samples)
		}
	}
	s.timeline = timeline
	s.frames = s.analyze()
}

// frameSource 把排练帧号解析到具体片段的零基局部帧。
// 已手动改选的区间优先；否则按片段顺序，第一个已落点且覆盖该帧的片段生效，
// 待核片段在确认前不提供任何帧。ok 为 false 表示该排练帧缺录、没有源帧。
func (s *rehearsalSession) frameSource(rehearsal int) (id string, local int, ok bool) {
	for _, ch := range s.choices {
		if rehearsal >= ch.From && rehearsal < ch.To {
			if ch.ClipID == "" {
				return "", -1, false
			}
			c := s.clips[ch.ClipID]
			return ch.ClipID, rehearsal - c.start, true
		}
	}
	for _, cid := range s.order {
		c := s.clips[cid]
		if c.start < 0 {
			continue
		}
		idx := rehearsal - c.start
		if idx >= 0 && idx < len(c.samples) {
			return cid, idx, true
		}
	}
	return "", -1, false
}

// analyze 按 10 毫秒帧间隔逐帧分析；缺录帧没有源帧，录到的静音保留来源但无音高。
func (s *rehearsalSession) analyze() []RehearsalFrame {
	out := make([]RehearsalFrame, 0, s.timeline/proofHop+1)
	req := request{A4: s.a4, Low: s.low, High: s.high, Threshold: s.threshold, HopMS: 10}
	for center := frameSize / 2; center < s.timeline-frameSize/2; center += proofHop {
		rf := RehearsalFrame{Frame: center, Time: float64(center) / proofRate, SourceFrame: -1}
		id, local, hasSource := s.frameSource(center)
		rf.HasSource = hasSource
		if !hasSource {
			out = append(out, rf)
			continue
		}
		c := s.clips[id]
		rf.ClipID = id
		rf.SourceFrame = local
		windowStart := local - frameSize/2
		if windowStart < 0 || windowStart+frameSize > len(c.samples) {
			// 窗口跨越片段边界：该帧不做估计，仍保留来源信息。
			out = append(out, rf)
			continue
		}
		hz, confidence := estimate(c.samples[windowStart:windowStart+frameSize], req)
		rf.Confidence = confidence
		if hz > 0 {
			m, cents := tuning(hz, s.a4)
			rf.Hz, rf.MIDINote, rf.Cents = &hz, &m, &cents
			rf.Note = noteName(m)
		} else {
			// 有来源但估不出音高：录到的静音（或敲击等非稳态音），来源仍然可核对。
			rf.Silent = true
		}
		out = append(out, rf)
	}
	return out
}

// notes 在统一时间轴上汇总连续音符，缺录/静音处音符不能跨过去。
func (s *rehearsalSession) notes() []RehearsalNote {
	out := []RehearsalNote{}
	var cur *RehearsalNote
	hop := float64(proofHop) / proofRate
	for _, f := range s.frames {
		if f.MIDINote == nil {
			cur = nil
			continue
		}
		if cur != nil && cur.Label == f.Note {
			cur.End = f.Time + hop/2
			cur.Frames++
			continue
		}
		out = append(out, RehearsalNote{Label: f.Note, Start: f.Time - hop/2, End: f.Time + hop/2, Frames: 1})
		cur = &out[len(out)-1]
	}
	return out
}

// mixdown 按当前选源渲染整条排练时间轴的 PCM；缺录处填零，时间轴照常推进。
func (s *rehearsalSession) mixdown() []int16 {
	pcm := make([]int16, s.timeline)
	for rehearsal := 0; rehearsal < s.timeline; rehearsal++ {
		id, local, hasSource := s.frameSource(rehearsal)
		if !hasSource {
			continue
		}
		pcm[rehearsal] = int16(s.clips[id].samples[local] * 32767)
	}
	return pcm
}

// clipView 是对外的片段状态视图。
type clipView struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Start      int    `json:"start"`
	Low        int    `json:"low"`
	High       int    `json:"high"`
	Candidates []int  `json:"candidates"`
	Frames     int    `json:"frames"`
	SpanFrom   int    `json:"spanFrom"`
	SpanTo     int    `json:"spanTo"`
}

func (s *rehearsalSession) view() []clipView {
	views := make([]clipView, 0, len(s.order))
	for _, id := range s.order {
		c := s.clips[id]
		v := clipView{ID: c.ID, Status: c.status, Start: c.start, Low: c.lo, High: c.hi,
			Candidates: append([]int(nil), c.candidates...), Frames: len(c.samples)}
		if c.start >= 0 {
			v.SpanFrom, v.SpanTo = c.start, c.start+len(c.samples)
		}
		views = append(views, v)
	}
	return views
}
