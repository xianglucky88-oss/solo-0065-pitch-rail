package workbench

import (
	"fmt"
	"math"
	"sort"
)

// Mark is a timeline-level finding about a microphone channel, such as a
// short pop (needs review) or a channel that lost its signal for the rest
// of the recording.
type Mark struct {
	Kind    string  `json:"kind"` // "click" | "channel-lost"
	Channel string  `json:"channel"`
	Source  int     `json:"source"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Time    float64 `json:"time,omitempty"`
	Note    string  `json:"note,omitempty"`
	Message string  `json:"message"`
	Review  bool    `json:"review"`
}

// channelLabelCN returns the Chinese microphone label used in user-facing
// messages. The JSON channel key stays the stable English key.
func channelLabelCN(name string) string {
	switch name {
	case "left":
		return "左路"
	case "right":
		return "右路"
	default:
		return "单声道"
	}
}

type transientEvent struct {
	source int
	start  int
	end    int
}

type clickCandidate struct {
	source int
	start  float64
	end    float64
}

// detectTransients finds short impulse/burst events in one channel. It uses
// sample-to-sample deltas against the channel's robust delta scale, so a loud
// but smooth sustained tone does not trigger while a prominent short pop does.
func detectTransients(x []float64) []transientEvent {
	n := len(x)
	if n < 128 {
		return nil
	}
	abs := make([]float64, n-1)
	for i := 1; i < n; i++ {
		abs[i-1] = math.Abs(x[i] - x[i-1])
	}
	scale := medianFloat(abs)
	threshold := math.Max(0.16, 6.0*scale)

	flagged := make([]bool, len(abs))
	for i, v := range abs {
		if v > threshold {
			flagged[i] = true
		}
	}

	// Cluster flagged samples; bridge gaps shorter than 8 ms.
	var events []transientEvent
	clusterStart := -1
	last := -1
	gapMerge := int(0.008 * analysisRate)
	maxSpan := int(0.25 * analysisRate)
	flush := func(end int) {
		if clusterStart < 0 {
			return
		}
		if end-clusterStart <= maxSpan {
			events = append(events, transientEvent{start: clusterStart, end: end + 1})
		}
		clusterStart = -1
	}
	for i, f := range flagged {
		if !f {
			continue
		}
		if clusterStart < 0 {
			clusterStart = i
		} else if i-last > gapMerge {
			flush(last)
			clusterStart = i
		}
		last = i
	}
	if clusterStart >= 0 {
		flush(last)
	}
	return events
}

// traceClicks complements sample detection with frame evidence: a channel
// whose periodicity confidence collapses for a few frames inside an otherwise
// sustained note while neighbours stay strong is carrying a local defect.
func traceClicks(c int, tr []channelEstimate, frames []Frame, hopSec float64) []clickCandidate {
	var out []clickCandidate
	runStart := -1
	runLen := 0
	flush := func(endFi int) {
		if runStart < 0 {
			return
		}
		// Only short collapses (at most ~5 frames / ~0.12 s).
		if runLen <= 5 && runStart < len(frames) && endFi-1 < len(frames) {
			t0 := frames[runStart].Time - hopSec/2
			t1 := frames[endFi-1].Time + hopSec/2
			out = append(out, clickCandidate{source: c, start: math.Max(0, t0), end: t1})
		}
		runStart = -1
		runLen = 0
	}
	for fi, e := range tr {
		strongNeighbor := false
		for _, k := range []int{fi - 2, fi - 1, fi + 1, fi + 2} {
			if k >= 0 && k < len(tr) && tr[k].Voiced && tr[k].Confidence >= .7 {
				strongNeighbor = true
			}
		}
		collapsed := e.RMS > .02 && (!e.Voiced || e.Confidence < .55) && strongNeighbor
		if collapsed {
			if runStart < 0 {
				runStart = fi
			}
			runLen++
		} else {
			flush(fi)
		}
	}
	flush(len(tr))
	return out
}

// attachDefects turns raw defect evidence into timeline marks and note review
// ranges. Click candidates are only accepted inside the interior of a note
// (so note onsets/offsets are never mistaken for pops).
func attachDefects(notes []Note, frames []Frame, channels [][]float64, traces [][]channelEstimate, hop float64, duration float64) []Mark {
	var clicks []clickCandidate
	for c, x := range channels {
		for _, ev := range detectTransients(x) {
			clicks = append(clicks, clickCandidate{
				source: c,
				start:  float64(ev.start) / analysisRate,
				end:    float64(ev.end) / analysisRate,
			})
		}
	}
	for c, tr := range traces {
		clicks = append(clicks, traceClicks(c, tr, frames, hop)...)
	}
	sort.Slice(clicks, func(i, j int) bool { return clicks[i].start < clicks[j].start })

	// Channel-loss findings first: their cut-into-noise transition can also
	// look like a transient and must not be reported as a mid-note pop.
	var lossMarks []Mark
	if len(channels) == 2 {
		for c := 0; c < 2; c++ {
			if m, ok := detectChannelLoss(c, channels[c], traces[c], frames, duration); ok {
				lossMarks = append(lossMarks, m)
			}
		}
	}

	var marks []Mark = append([]Mark{}, lossMarks...)
	for _, cl := range clicks {
		center := (cl.start + cl.end) / 2
		// The verification pop sits in the middle of a sustained note. Only
		// interior candidates become review marks; onset/offset and channel
		// failure transitions at boundaries are handled elsewhere.
		ni := findNoteInterior(notes, center, 0.12)
		if ni < 0 {
			continue
		}
		if nearChannelLoss(lossMarks, cl.source, cl.start, cl.end) {
			continue
		}
		n := &notes[ni]
		if reviewRangeOverlaps(n.ReviewRanges, cl.source, cl.start, cl.end) {
			continue
		}
		name := channelName(cl.source, len(channels))
		cn := channelLabelCN(name)
		msg := fmt.Sprintf("%s在 %.2f s 附近出现短爆音，该处音高建议人工核对；连续音符的音高仍由稳定证据保住", cn, center)
		n.Review = true
		n.ReviewRanges = append(n.ReviewRanges, ReviewRange{
			Start: cl.start, End: cl.end, Channel: name, Source: cl.source,
			Kind: "click", Message: msg,
		})
		marks = append(marks, Mark{
			Kind: "click", Channel: name, Source: cl.source,
			Start: cl.start, End: cl.end, Time: center, Note: n.Label,
			Message: msg, Review: true,
		})
		pad := hop + 0.02
		for fi := range frames {
			t := frames[fi].Time
			if t >= cl.start-pad && t <= cl.end+pad {
				frames[fi].Review = true
				if frames[fi].Flag == "" {
					frames[fi].Flag = "click"
				}
			}
		}
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].Start < marks[j].Start })
	return marks
}

// nearChannelLoss reports whether a candidate transient on channel c overlaps
// the start of that channel's loss suffix (the failure cut itself) or lies
// inside the dead suffix.
func nearChannelLoss(lossMarks []Mark, source int, start, end float64) bool {
	for _, m := range lossMarks {
		if m.Source != source {
			continue
		}
		if end >= m.Start-0.2 && start <= m.End {
			return true
		}
	}
	return false
}

func findNoteInterior(notes []Note, t, margin float64) int {
	for i := range notes {
		if t >= notes[i].Start+margin && t <= notes[i].End-margin {
			return i
		}
	}
	return -1
}

func reviewRangeOverlaps(ranges []ReviewRange, source int, start, end float64) bool {
	for _, rr := range ranges {
		if rr.Source != source {
			continue
		}
		if start <= rr.End+0.05 && end >= rr.Start-0.05 {
			return true
		}
	}
	return false
}

// detectChannelLoss reports a channel whose final stretch (through the end of
// the recording) contains no sustained pitched evidence after the same
// channel was healthy earlier. This covers a microphone that goes dead or
// is reduced to noise before a later note.
func detectChannelLoss(c int, x []float64, tr []channelEstimate, frames []Frame, duration float64) (Mark, bool) {
	const bin = 0.1
	bins := int(math.Ceil(duration / bin))
	if bins < 4 {
		return Mark{}, false
	}
	samplesPerBin := int(bin * analysisRate)
	rms := make([]float64, bins)
	for b := 0; b < bins; b++ {
		s := b * samplesPerBin
		if s >= len(x) {
			break
		}
		e := min(len(x), s+samplesPerBin)
		sum := 0.0
		for i := s; i < e; i++ {
			v := x[i]
			sum += v * v
		}
		rms[b] = math.Sqrt(sum / float64(e-s))
	}
	voiced := make([]int, bins)
	count := make([]int, bins)
	for fi, f := range frames {
		b := int(f.Time / bin)
		if b < 0 {
			b = 0
		}
		if b >= bins {
			b = bins - 1
		}
		count[b]++
		if fi < len(tr) && tr[fi].Voiced {
			voiced[b]++
		}
	}
	healthy := func(b int) bool {
		if count[b] == 0 {
			return rms[b] > 0.05
		}
		return float64(voiced[b])/float64(count[b]) >= 0.5
	}
	end := bins - 1
	for end >= 0 && !healthy(end) {
		end--
	}
	startBin := end + 1
	if startBin >= bins {
		return Mark{}, false
	}
	if float64(bins-startBin)*bin < 0.3 {
		return Mark{}, false
	}
	hadHealthyBefore := false
	for b := 0; b < startBin; b++ {
		if healthy(b) {
			hadHealthyBefore = true
			break
		}
	}
	if !hadHealthyBefore {
		return Mark{}, false
	}
	t0 := float64(startBin) * bin
	name := channelName(c, 2)
	cn := channelLabelCN(name)
	msg := fmt.Sprintf("%s在 %.2f s 前失去正常信号，直到片尾未恢复；后续稳定音符改由仍有效的另一路支撑", cn, t0)
	return Mark{
		Kind: "channel-lost", Channel: name, Source: c,
		Start: t0, End: duration, Time: t0, Message: msg, Review: false,
	}, true
}

func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}
