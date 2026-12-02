package workbench

import (
	"fmt"
	"math"
)

type pairRequest struct {
	Takes   []request `json:"takes"`
	Mapping [][2]int  `json:"mapping,omitempty"`
}

type pairTake struct {
	A4       float64 `json:"a4"`
	Duration float64 `json:"duration"`
	WAV      []byte  `json:"wav"`
	Frames   []Frame `json:"frames"`
	Notes    []Note  `json:"notes"`
}

// pairDetail is a resolved pair, carrying each take's own deviation so the
// two baselines are never mixed.
type pairDetail struct {
	A      int     `json:"a"`
	B      int     `json:"b"`
	LabelA string  `json:"labelA"`
	LabelB string  `json:"labelB"`
	CentsA float64 `json:"centsA"`
	CentsB float64 `json:"centsB"`
	Delta  float64 `json:"delta"`
	StartA float64 `json:"startA"`
	EndA   float64 `json:"endA"`
	StartB float64 `json:"startB"`
	EndB   float64 `json:"endB"`
	HzA    float64 `json:"hzA"`
	HzB    float64 `json:"hzB"`
	// AbsDelta compares the same instant in absolute pitch, so differing
	// baselines cannot make a flat-take note look sharp.
	AbsDelta float64 `json:"absDelta"`
}

// A pair result is either confirmed (Selected set and Pairs filled) or
// pending: several readings fit equally well, so nothing is presented as the
// chosen correspondence until the listener picks or corrects one.
type pairResult struct {
	Takes    []pairTake   `json:"takes"`
	Options  []pairOption `json:"options"`
	Selected *pairOption  `json:"selected"`
	Pairs    []pairDetail `json:"pairs"`
	Pending  bool         `json:"pending"`
	Message  string       `json:"message"`
}

func analyzeTake(t request) (pairTake, error) {
	out, err := run(t)
	if err != nil {
		return pairTake{}, err
	}
	duration, err := waveDuration(t.WAV)
	if err != nil {
		return pairTake{}, err
	}
	return pairTake{A4: t.A4, Duration: duration, WAV: t.WAV, Frames: out.Frames, Notes: out.Notes}, nil
}

// waveDuration is the whole recording length, not the last frame's time, so
// playback fractions line up with the audio element's own duration.
func waveDuration(w []byte) (float64, error) {
	c, err := chunks(w)
	if err != nil {
		return 0, err
	}
	f, err := format(c)
	if err != nil {
		return 0, err
	}
	frames := len(c.data) / (2 * f.channels)
	return float64(frames) / float64(f.rate), nil
}

func runPair(r pairRequest) (pairResult, error) {
	if len(r.Takes) != 2 {
		return pairResult{}, fmt.Errorf("两遍对照需要恰好两份录音")
	}
	takes := make([]pairTake, 2)
	labels := make([][]string, 2)
	for i := range r.Takes {
		take, err := analyzeTake(r.Takes[i])
		if err != nil {
			return pairResult{}, fmt.Errorf("第 %d 遍：%w", i+1, err)
		}
		takes[i] = take
		labels[i] = make([]string, len(take.Notes))
		for j, n := range take.Notes {
			labels[i][j] = n.Label
		}
	}
	alignment := alignNotes(labels[0], labels[1])
	options := alignment.Options
	out := pairResult{Takes: takes, Options: options, Pairs: []pairDetail{}}
	switch {
	case len(r.Mapping) > 0:
		chosen, err := applyMapping(r.Mapping, len(takes[0].Notes), len(takes[1].Notes))
		if err != nil {
			return pairResult{}, err
		}
		out.Selected = &chosen
		out.Pairs = details(takes, chosen)
		out.Message = "已按选定的对应关系比对，两遍各用自己的基准 A4 显示偏差"
	case len(options) > 1:
		out.Pending = true
		out.Message = fmt.Sprintf("待核：找到%s %d 种同样成立的对应关系，请选定或改正后再对照试听", atLeast(alignment.Truncated), len(options))
	default:
		chosen := options[0]
		out.Selected = &chosen
		out.Pairs = details(takes, chosen)
		out.Message = "对应关系唯一，已按两遍各自的基准 A4 显示偏差"
	}
	return out, nil
}

func atLeast(truncated bool) string {
	if truncated {
		return "至少"
	}
	return ""
}

func details(takes []pairTake, chosen pairOption) []pairDetail {
	out := make([]pairDetail, len(chosen.Matches))
	for i, m := range chosen.Matches {
		a, b := takes[0].Notes[m.A], takes[1].Notes[m.B]
		out[i] = pairDetail{
			A: m.A, B: m.B,
			LabelA: a.Label, LabelB: b.Label,
			CentsA: a.Bias, CentsB: b.Bias, Delta: b.Bias - a.Bias,
			StartA: a.Start, EndA: a.End, StartB: b.Start, EndB: b.End,
			HzA: averageHz(takes[0], a), HzB: averageHz(takes[1], b),
			AbsDelta: 1200 * math.Log2(averageHz(takes[1], b)/averageHz(takes[0], a)),
		}
	}
	return out
}

// averageHz is the mean sounding frequency of a note, the same quantity the
// chart plots. Comparing it across takes ignores each take's own baseline, so
// a take played lower is not mistaken for a sharp note on the other.
func averageHz(take pairTake, note Note) float64 {
	sum, count := 0.0, 0
	for _, f := range take.Frames {
		if f.Hz != nil && f.Time >= note.Start && f.Time <= note.End {
			sum += math.Log2(*f.Hz)
			count++
		}
	}
	if count == 0 {
		return take.A4 * math.Pow(2, note.Bias/1200)
	}
	return math.Pow(2, sum/float64(count))
}
