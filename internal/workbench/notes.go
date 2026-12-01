package workbench

import (
	"math"
	"sort"
)

type Note struct {
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Bias   float64 `json:"bias"`
	Spread float64 `json:"spread"`
	Frames int     `json:"frames"`

	// Channel is the microphone that actually supports this note's estimate,
	// decided from the whole note's per-channel evidence. It is computed
	// independently for every note so attribution never carries over from
	// the previous note.
	Channel string `json:"channel,omitempty"`
	Mic     string `json:"mic,omitempty"`
	// Source is the zero-based channel index (0 = left / mono, 1 = right).
	Source int `json:"source"`

	Review       bool              `json:"review,omitempty"`
	ReviewRanges []ReviewRange     `json:"reviewRanges,omitempty"`
	Evidence     *Evidence         `json:"evidence,omitempty"`
	Channels     []ChannelEvidence `json:"channels,omitempty"`
}

// ReviewRange marks a spot inside a note that needs human verification
// (for example a short pop on one microphone).
type ReviewRange struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Channel string  `json:"channel"`
	Source  int     `json:"source"`
	Kind    string  `json:"kind"`
	Message string  `json:"message"`
}

// ChannelEvidence summarises one microphone's contribution to a note.
type ChannelEvidence struct {
	Channel    string  `json:"channel"`
	Source     int     `json:"source"`
	FrameCount int     `json:"frameCount"`
	Support    int     `json:"support"`
	Confidence float64 `json:"confidence"`
	RMS        float64 `json:"rms"`
	Available  bool    `json:"available"`
}

// Evidence locates the raw microphone samples used for evidence audition.
// Start/End are positions on the original recording timeline in seconds.
type Evidence struct {
	Channel  string  `json:"channel"`
	Mic      string  `json:"mic,omitempty"`
	Source   int     `json:"source"`
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Rate     int     `json:"rate"`
	Channels int     `json:"channels"`
}

func intervals(frames []Frame, hop float64) []Note {
	out := []Note{}
	for at := 0; at < len(frames); {
		a := frames[at]
		i := at
		at++
		if a.MIDINote == nil {
			continue
		}
		for at < len(frames) && frames[at].MIDINote != nil && *frames[at].MIDINote == *a.MIDINote {
			at++
		}
		if at-i >= 3 {
			bias, spread := dispersion(frames[i:at])
			out = append(out, Note{Label: noteName(*a.MIDINote), Start: a.Time - hop/2, End: frames[at-1].Time + hop/2, Bias: bias, Spread: spread, Frames: at - i})
		}
	}
	return out
}

// buildNotes segments the merged pitch track into sustained notes and assigns
// each note the single microphone whose evidence best supports it.
func buildNotes(frames []Frame, traces [][]channelEstimate, hop float64, f waveFormat, a4 float64) []Note {
	out := []Note{}
	for at := 0; at < len(frames); {
		a := frames[at]
		i := at
		at++
		if a.MIDINote == nil {
			continue
		}
		for at < len(frames) && frames[at].MIDINote != nil && *frames[at].MIDINote == *a.MIDINote {
			at++
		}
		if at-i < 3 {
			continue
		}
		group := frames[i:at]
		bias, spread := dispersion(group)
		midi := *a.MIDINote
		n := Note{
			Label:  noteName(midi),
			Start:  a.Time - hop/2,
			End:    frames[at-1].Time + hop/2,
			Bias:   bias,
			Spread: spread,
			Frames: at - i,
		}
		n.Channels = channelEvidence(traces, i, at, midi, a4)
		winner := chooseNoteChannel(n.Channels, at-i)
		n.Source = winner
		n.Channel = channelName(winner, f.channels)
		n.Mic = n.Channel
		n.Evidence = &Evidence{
			Channel:  n.Channel,
			Mic:      n.Mic,
			Source:   winner,
			Start:    n.Start,
			End:      n.End,
			Rate:     f.rate,
			Channels: f.channels,
		}
		// The note-level attribution is stable for every frame of the note:
		// a local defect must not make the selected microphone flap.
		for fi := i; fi < at; fi++ {
			frames[fi].Source = winner
			frames[fi].Channel = n.Channel
			frames[fi].Mic = n.Mic
		}
		out = append(out, n)
	}
	return out
}

func channelEvidence(traces [][]channelEstimate, start, end, midi int, a4 float64) []ChannelEvidence {
	out := make([]ChannelEvidence, 0, len(traces))
	for c, tr := range traces {
		ce := ChannelEvidence{Channel: channelName(c, len(traces)), Source: c, FrameCount: end - start}
		confs := make([]float64, 0, end-start)
		rmsSum := 0.0
		for fi := start; fi < end && fi < len(tr); fi++ {
			e := tr[fi]
			rmsSum += e.RMS
			if e.Voiced {
				confs = append(confs, e.Confidence)
				if m, _ := tuning(e.Hz, a4); m == midi {
					ce.Support++
				}
			}
		}
		ce.RMS = rmsSum / float64(end-start)
		if len(confs) > 0 {
			sort.Float64s(confs)
			ce.Confidence = medianSorted(confs)
		}
		ce.Available = ce.Support >= 2
		out = append(out, ce)
	}
	return out
}

// chooseNoteChannel picks the microphone with the most frames supporting the
// note's pitch, breaking ties by robust confidence and then channel order.
// A channel with almost no supporting frames (dead or noise-only) is never
// preferred over a channel that carries the note.
func chooseNoteChannel(ev []ChannelEvidence, groupLen int) int {
	if len(ev) == 0 {
		return 0
	}
	need := max(2, int(math.Ceil(float64(groupLen)*0.25)))
	best := 0
	bestRank := -1.0
	for c, ce := range ev {
		eligible := ce.Support >= need
		// Eligible channels outrank ineligible ones; within a class rank by
		// support count then median confidence.
		rank := float64(ce.Support) + ce.Confidence - 100
		if eligible {
			rank += 1000
		}
		if rank > bestRank {
			bestRank = rank
			best = c
		}
	}
	return best
}

func medianSorted(values []float64) float64 {
	n := len(values)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return values[n/2]
	}
	return (values[n/2-1] + values[n/2]) / 2
}
