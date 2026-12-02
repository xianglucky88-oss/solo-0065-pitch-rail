package workbench

import (
	"fmt"
	"math"
)

// planned 是一次完整分析的产物：时间格帧、连续音符、证据段（含证据不足）。
type planned struct {
	Frames   []Frame
	Notes    []Note
	Regions  []Region
	Duration float64
}

type segDecision struct {
	Segment    activitySegment
	Primary    pitchMeasurement
	Confirmed  bool
	Reason     string
	RequiredMs float64
}

func plan(samples []float64, r request) planned {
	hop := r.HopMS * analysisRate / 1000
	segs := detectSegments(samples)

	decisions := make([]segDecision, len(segs))
	regions := make([]Region, 0, len(segs))
	for i, seg := range segs {
		d := decideSegment(samples[seg.Start:seg.End], r)
		d.Segment = seg
		decisions[i] = d
		regions = append(regions, regionFromDecision(i, d, r))
	}

	// 原始时间格：每格 hop 样本（40 ms 验收配置），覆盖全部实际样本；
	// 末尾不足一格的部分只按实际样本建格。每格至多产生一个音高判定。
	cellCount := (len(samples) + hop - 1) / hop
	frames := make([]Frame, 0, cellCount)
	cellFrames := make([][]int, len(segs))
	for k := 0; k < cellCount; k++ {
		c0 := k * hop
		c1 := minInt(c0+hop, len(samples))
		center := float64(c0 + (c1-c0)/2)
		f := Frame{Time: center / analysisRate}

		idx := assignSegment(c0, c1, segs)
		switch {
		case idx < 0:
			f.Status = "silence"
		case decisions[idx].Confirmed:
			m := cellMeasurement(samples, segs[idx], c0, c1, r)
			if m.usable(r) && m.Cycles >= minEvidenceCycles {
				applyMeasurement(&f, m)
				f.Status = "voiced"
				f.EvidenceMs = float64(m.WindowLen) / analysisRate * 1000
			} else {
				// 格内短窗证据不足时，回退到该段的整段干净测量；
				// 证据仍只来自这一个音符段。
				applyMeasurement(&f, decisions[idx].Primary)
				f.Status = "voiced"
				f.EvidenceMs = float64(decisions[idx].Primary.WindowLen) / analysisRate * 1000
			}
			cellFrames[idx] = append(cellFrames[idx], len(frames))
		default:
			f.Status = "insufficient"
			f.Confidence = decisions[idx].Primary.Confidence
			f.EvidenceMs = float64(segs[idx].End-segs[idx].Start) / analysisRate * 1000
			cellFrames[idx] = append(cellFrames[idx], len(frames))
		}
		frames = append(frames, f)
	}

	notes := buildNotes(segs, decisions, frames, cellFrames)
	return planned{
		Frames:   frames,
		Notes:    notes,
		Regions:  regions,
		Duration: float64(len(samples)) / analysisRate,
	}
}

// decideSegment 用整段干净样本做权威测量，并按周期数门控确认与否。
func decideSegment(span []float64, r request) segDecision {
	d := segDecision{RequiredMs: minEvidenceCycles * 1000 / r.Low}
	d.Primary = measureSpan(span, r)
	d.Confirmed = d.Primary.usable(r) && d.Primary.Cycles >= minEvidenceCycles
	if d.Confirmed {
		return d
	}
	evMs := float64(len(span)) / analysisRate * 1000
	switch {
	case d.Primary.Hz > 0 && d.Primary.Cycles < minEvidenceCycles:
		d.Reason = fmt.Sprintf(
			"证据不足：候选低音段仅 %.0f ms，约 %.2f 个 %.1f Hz 周期；确认从 %.1f Hz 起的低音至少需要 %.0f ms（%.1f 个周期）干净证据。",
			evMs, d.Primary.Cycles, d.Primary.Hz, r.Low, d.RequiredMs, minEvidenceCycles)
	case d.Primary.Hz > 0 && d.Primary.Confidence < r.Threshold:
		d.Reason = fmt.Sprintf("证据不足：音高可信度 %.2f 低于门限 %.2f。", d.Primary.Confidence, r.Threshold)
	case d.Primary.Hz > 0 && !d.Primary.inRange(r):
		d.Reason = fmt.Sprintf("证据不足：测得 %.1f Hz 超出搜索区间 %.1f–%.0f Hz。", d.Primary.Hz, r.Low, r.High)
	default:
		d.Reason = fmt.Sprintf("证据不足：%.0f ms 片段中没有足够稳定的音高证据。", evMs)
	}
	return d
}

func regionFromDecision(i int, d segDecision, r request) Region {
	seg := d.Segment
	start := float64(seg.Start) / analysisRate
	end := float64(seg.End) / analysisRate
	evMs := float64(seg.End-seg.Start) / analysisRate * 1000
	id := fmt.Sprintf("r%d", i+1)
	if d.Confirmed {
		m := d.Primary
		midi, cents := m.MIDI, m.Cents
		hz := m.Hz
		return Region{
			ID:         id,
			Kind:       "note",
			Status:     "confirmed",
			Label:      noteName(midi),
			Start:      start,
			End:        end,
			Hz:         &hz,
			MIDINote:   &midi,
			Cents:      &cents,
			Confidence: m.Confidence,
			EvidenceMs: evMs,
		}
	}
	rng := PlayRange{
		Start: start,
		End:   end,
		Label: fmt.Sprintf("试听可能的起点范围（%.0f–%.0f ms）", start*1000, end*1000),
	}
	return Region{
		ID:              id,
		Kind:            "evidence",
		Status:          "insufficient",
		Start:           start,
		End:             end,
		Confidence:      d.Primary.Confidence,
		EvidenceMs:      evMs,
		RequiredMs:      d.RequiredMs,
		Reason:          d.Reason,
		CandidateRanges: []PlayRange{rng},
	}
}

// cellMeasurement 为一个时间格选择多长度证据窗：窗口围绕格中心放置，
// 并严格裁剪在所属活动段内；在通过周期数门控的候选中取最长证据。
func cellMeasurement(x []float64, seg activitySegment, c0, c1 int, r request) pitchMeasurement {
	hop := r.HopMS * analysisRate / 1000
	center := int(math.Round(float64(c0+c1) / 2))
	lengths := []int{hop, 2 * hop, 4 * hop, 8 * hop}
	best := pitchMeasurement{}
	bestLen := 0
	tried := map[int]bool{}
	for _, w0 := range lengths {
		w := w0
		if w > seg.End-seg.Start {
			w = seg.End - seg.Start
		}
		if w < 16 || tried[w] {
			continue
		}
		tried[w] = true
		a := center - w/2
		if a < seg.Start {
			a = seg.Start
		}
		if a+w > seg.End {
			a = seg.End - w
		}
		if a < seg.Start {
			a = seg.Start
		}
		m := measureSpan(x[a:a+w], r)
		if m.usable(r) && m.Cycles >= minEvidenceCycles && w > bestLen {
			best = m
			bestLen = w
		}
	}
	return best
}

func assignSegment(c0, c1 int, segs []activitySegment) int {
	best := -1
	bestOverlap := 0
	for i, s := range segs {
		a := maxInt(c0, s.Start)
		b := minInt(c1, s.End)
		if b > a {
			if overlap := b - a; overlap > bestOverlap {
				bestOverlap = overlap
				best = i
			}
		}
	}
	return best
}

func applyMeasurement(f *Frame, m pitchMeasurement) {
	hz, midi, cents := m.Hz, m.MIDI, m.Cents
	f.Hz = &hz
	f.MIDINote = &midi
	f.Cents = &cents
	f.Confidence = m.Confidence
}

// buildNotes 每个已确认活动段产出一条连续音符；区间端点用样本级精修边界，
// 音分/标准差只汇总落在该段时间格上的干净测量，不引用跨段证据。
func buildNotes(segs []activitySegment, decisions []segDecision, frames []Frame, cellFrames [][]int) []Note {
	notes := []Note{}
	for i, d := range decisions {
		if !d.Confirmed {
			continue
		}
		idxs := cellFrames[i]
		voiced := make([]Frame, 0, len(idxs))
		for _, fi := range idxs {
			if frames[fi].Cents != nil {
				voiced = append(voiced, frames[fi])
			}
		}
		bias, spread := 0.0, 0.0
		if len(voiced) > 0 {
			bias, spread = dispersion(voiced)
		} else {
			bias = d.Primary.Cents
		}
		midi := d.Primary.MIDI
		hz := d.Primary.Hz
		notes = append(notes, Note{
			Label:      noteName(midi),
			Start:      float64(segs[i].Start) / analysisRate,
			End:        float64(segs[i].End) / analysisRate,
			Bias:       bias,
			Spread:     spread,
			Frames:     len(idxs),
			Hz:         &hz,
			Confidence: d.Primary.Confidence,
			Status:     "confirmed",
		})
	}
	return notes
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
