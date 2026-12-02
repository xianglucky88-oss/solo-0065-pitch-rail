package workbench

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// 支持的音名写法：C / C# / C♯ / Db / D♭ 等，八度用数字（MIDI 八度约定：
// C4 = MIDI 60，A4 = 69，与 noteName 一致）。
var noteLabelRe = regexp.MustCompile(`^\s*([A-Ga-g])([#♯b♭]?)\s*(-?\d{1,2})\s*$`)

// parseNoteLabel 把老师订正后的音名解析为 MIDI 音高。
func parseNoteLabel(label string) (int, error) {
	m := noteLabelRe.FindStringSubmatch(strings.TrimSpace(label))
	if m == nil {
		return 0, fmt.Errorf("无法识别的音名 %q（例如 A4、C♯5、Bb3）", label)
	}
	base := map[string]int{"C": 0, "D": 2, "E": 4, "F": 5, "G": 7, "A": 9, "B": 11}
	pc := base[strings.ToUpper(m[1])]
	switch m[2] {
	case "#", "♯":
		pc++
	case "b", "♭":
		pc--
	}
	octave, err := strconv.Atoi(m[3])
	if err != nil {
		return 0, fmt.Errorf("音名八度无效：%q", label)
	}
	midi := (octave+1)*12 + pc
	if midi < 0 || midi > 127 {
		return 0, fmt.Errorf("音名 %q 超出 MIDI 范围", label)
	}
	return midi, nil
}

// targetHz 是正确目标音高在当前 A4 基准下的频率。
func targetHz(midi int, a4 float64) float64 {
	return a4 * math.Pow(2, float64(midi-69)/12)
}

// frameBelongs 判断帧的中心时间是否最终归属某个核准区间。
// 区间边界与 frames.go 中音符边界约定一致（帧中心 ± hop/2 网格）。
func frameBelongs(f Frame, s TimeRange) bool {
	return f.Time >= s.Start-epsTime && f.Time <= s.End+epsTime
}

// attributedFrames 返回最终归属该区间的帧，以及其中“有效估计帧”
// （通过可信度/频率门槛、带有 Hz 的帧）。
func attributedFrames(frames []Frame, r TimeRange) (all, valid []Frame) {
	for _, f := range frames {
		if !frameBelongs(f, r) {
			continue
		}
		all = append(all, f)
		if f.Hz != nil && f.MIDINote != nil {
			valid = append(valid, f)
		}
	}
	return all, valid
}

// approvedCents 按“正确的目标音高”和“最终归属的有效估计帧”计算核准音分：
// 对每个有效帧求相对目标 MIDI 的音分偏差后取平均。没有有效帧时返回 nil
// （前端留空，而不是用检测音高的旧 bias 顶替）。
func approvedCents(frames []Frame, r TimeRange, midi int, a4 float64) *float64 {
	_, valid := attributedFrames(frames, r)
	if len(valid) == 0 {
		return nil
	}
	target := targetHz(midi, a4)
	sum := 0.0
	for _, f := range valid {
		sum += 1200 * math.Log2(*f.Hz/target)
	}
	c := sum / float64(len(valid))
	return &c
}

// enrichSegment 校验并核算一个提交区间，产出带核准音分的 ApprovedSegment。
func enrichSegment(in SegmentInput, frames []Frame, p Params, duration float64, index int) (ApprovedSegment, error) {
	label := strings.TrimSpace(in.Label)
	midi, err := parseNoteLabel(label)
	if err != nil {
		return ApprovedSegment{}, err
	}
	if in.Start < 0 || in.End <= in.Start {
		return ApprovedSegment{}, fmt.Errorf("区间 %s 的起止时间无效：%.3f–%.3f", label, in.Start, in.End)
	}
	if duration > 0 && in.End > duration+0.02 {
		return ApprovedSegment{}, fmt.Errorf("区间 %s 结束时间 %.3fs 超出录音时长 %.3fs", label, in.End, duration)
	}
	r := TimeRange{Start: in.Start, End: in.End}
	all, valid := attributedFrames(frames, r)
	id := in.ID
	if id == "" {
		id = fmt.Sprintf("seg-%d", index+1)
	}
	out := ApprovedSegment{
		ID:        id,
		Label:     noteName(midi), // 规范化为项目统一的 ♯ 记法
		MIDI:      midi,
		Start:     in.Start,
		End:       in.End,
		Cents:     approvedCents(frames, r, midi, p.A4),
		Frames:    len(valid),
		AllFrames: len(all),
		Origin:    in.Origin,
		Kind:      in.Kind,
		Status:    "ok",
	}
	return out, nil
}

// enrichSegments 批量校验、排序、去重叠并核算。
func enrichSegments(inputs []SegmentInput, frames []Frame, p Params, duration float64) ([]ApprovedSegment, error) {
	out := make([]ApprovedSegment, 0, len(inputs))
	for i, in := range inputs {
		seg, err := enrichSegment(in, frames, p, duration, i)
		if err != nil {
			return nil, err
		}
		out = append(out, seg)
	}
	sortSegments(out)
	for i := 1; i < len(out); i++ {
		if out[i].Start < out[i-1].End-1e-3 {
			return nil, fmt.Errorf("核准区间互相重叠：%s(%.3f–%.3f) 与 %s(%.3f–%.3f)",
				out[i-1].Label, out[i-1].Start, out[i-1].End,
				out[i].Label, out[i].Start, out[i].End)
		}
	}
	return out, nil
}

func sortSegments(segs []ApprovedSegment) {
	// 插入排序即可，区间数量很小且需要稳定。
	for i := 1; i < len(segs); i++ {
		for j := i; j > 0 && segs[j-1].Start > segs[j].Start; j-- {
			segs[j-1], segs[j] = segs[j], segs[j-1]
		}
	}
}

// segmentsFromNotes 把初始估计音符转成核准层的初始区间（老师尚未修改）。
func segmentsFromNotes(notes []Note) []SegmentInput {
	out := make([]SegmentInput, 0, len(notes))
	for i, n := range notes {
		out = append(out, SegmentInput{
			ID:     fmt.Sprintf("base-%d", i),
			Label:  n.Label,
			Start:  n.Start,
			End:    n.End,
			Origin: i,
			Kind:   "estimate",
		})
	}
	return out
}

// splitSegmentAt 在 at 时刻把一个区间拆成两段；标签缺省时沿用原标签。
func splitSegmentAt(seg ApprovedSegment, at float64, leftLabel, rightLabel string) (ApprovedSegment, ApprovedSegment, error) {
	if at <= seg.Start+epsTime || at >= seg.End-epsTime {
		return seg, seg, fmt.Errorf("拆分点 %.3f 不在区间 %.3f–%.3f 内", at, seg.Start, seg.End)
	}
	if leftLabel == "" {
		leftLabel = seg.Label
	}
	if rightLabel == "" {
		rightLabel = seg.Label
	}
	left := seg
	left.End = at
	left.Label = leftLabel
	if _, err := parseNoteLabel(leftLabel); err != nil {
		return seg, seg, err
	}
	right := seg
	right.Start = at
	right.Label = rightLabel
	right.ID = seg.ID + "-tail"
	if _, err := parseNoteLabel(rightLabel); err != nil {
		return seg, seg, err
	}
	return left, right, nil
}

// edgeGrid 返回帧中心之间的自然边界网格（与 intervals 的边界约定一致），
// 前端拆分 / 拖边界时吸附到这些位置，保证帧归属不重不漏。
func edgeGrid(frames []Frame, hop float64) []float64 {
	grid := make([]float64, 0, len(frames)+1)
	if len(frames) == 0 {
		return grid
	}
	grid = append(grid, frames[0].Time-hop/2)
	for _, f := range frames {
		grid = append(grid, f.Time+hop/2)
	}
	return grid
}

// snapTime 把 t 吸附到 grid 中最近的点；grid 为空时原样返回。
func snapTime(t float64, grid []float64) float64 {
	if len(grid) == 0 {
		return t
	}
	best := grid[0]
	bestDist := math.Abs(t - best)
	for _, g := range grid[1:] {
		if d := math.Abs(t - g); d < bestDist {
			best, bestDist = g, d
		}
	}
	return best
}
