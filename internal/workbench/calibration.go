package workbench

import (
	"fmt"
	"math"
)

// Anchor 是一处经独立计时器核对的记录：源 WAV 的零基样点边界
// （按录音笔标称采样率计）与该处实际经过时间（秒）。
type Anchor struct {
	Sample int64   `json:"sample"`
	Time   float64 `json:"time"`
}

// clock 描述源样点位置到实际经过时间的分段线性映射。
// 每一段的斜率即该区间内录音笔的有效采样率（样点/实际秒）。
type clock struct {
	anchors []Anchor
}

// buildClock 校验校正记录并构造时间轴。重复、逆序、时间倒流或未覆盖
// 整个分析范围的记录都无法用于校正，直接返回错误而不做静默外推。
func buildClock(anchors []Anchor, sourceSamples int) (clock, error) {
	if len(anchors) < 2 {
		return clock{}, fmt.Errorf("计时校正至少需要两条不重复的源样点边界记录")
	}
	for i, a := range anchors {
		if a.Sample < 0 {
			return clock{}, fmt.Errorf("第 %d 条校正记录的源样点不能为负数", i+1)
		}
		if math.IsNaN(a.Time) || math.IsInf(a.Time, 0) || a.Time < 0 {
			return clock{}, fmt.Errorf("第 %d 条校正记录的实测时间无效", i+1)
		}
		if i > 0 {
			prev := anchors[i-1]
			if a.Sample == prev.Sample {
				return clock{}, fmt.Errorf("第 %d 条校正记录与第 %d 条源样点重复（样点 %d），无法用于校正", i+1, i, a.Sample)
			}
			if a.Sample < prev.Sample {
				return clock{}, fmt.Errorf("第 %d 条校正记录（样点 %d）相对第 %d 条逆序，无法用于校正", i+1, a.Sample, i)
			}
			if a.Time <= prev.Time {
				return clock{}, fmt.Errorf("第 %d 条校正记录（样点 %d）的实测时间未递增，无法用于校正", i+1, a.Sample)
			}
		}
	}
	if anchors[0].Sample != 0 {
		return clock{}, fmt.Errorf("首条校正记录必须从源样点 0 开始，当前为样点 %d，未覆盖分析范围起点", anchors[0].Sample)
	}
	last := sourceSamples - 1
	if anchors[len(anchors)-1].Sample < int64(last) {
		return clock{}, fmt.Errorf("最后一条校正记录只覆盖到样点 %d，短于录音结尾样点 %d，未覆盖整个分析范围，不能外推", anchors[len(anchors)-1].Sample, last)
	}
	return clock{anchors: anchors}, nil
}

// segment 返回包含源样点 s 的校正记录段下标。
func (c clock) segment(s int64) int {
	i := 0
	for i+1 < len(c.anchors) && s > c.anchors[i+1].Sample {
		i++
	}
	if i+1 >= len(c.anchors) {
		i = len(c.anchors) - 2
	}
	return i
}

// timeAt 返回源样点位置对应的实际经过时间（秒）。
func (c clock) timeAt(s int64) float64 {
	i := c.segment(s)
	a, b := c.anchors[i], c.anchors[i+1]
	span := b.Sample - a.Sample
	return a.Time + (b.Time-a.Time)*float64(s-a.Sample)/float64(span)
}

// sampleAt 是 timeAt 的逆映射：由实际经过时间求源样点位置（浮点）。
func (c clock) sampleAt(t float64) float64 {
	i := 0
	for i+1 < len(c.anchors) && t > c.anchors[i+1].Time {
		i++
	}
	if i+1 >= len(c.anchors) {
		i = len(c.anchors) - 2
	}
	a, b := c.anchors[i], c.anchors[i+1]
	return float64(a.Sample) + float64(b.Sample-a.Sample)*(t-a.Time)/(b.Time-a.Time)
}

// rateAt 返回源样点 s 所在区间的有效采样率（源样点/实际秒）。
func (c clock) rateAt(s int64) float64 {
	i := c.segment(s)
	a, b := c.anchors[i], c.anchors[i+1]
	return float64(b.Sample-a.Sample) / (b.Time - a.Time)
}

// correct 把按录音笔标称采样率采集的信号重采样到实际时间网格：
// 输出下标 i 对应实际时间 i/analysisRate 秒，因此对输出做 8 kHz 分析
// 得到的频率、音分和时间均以独立计时器的实测时间为准。
func correct(in []float64, c clock) []float64 {
	if len(in) == 0 {
		return in
	}
	endTime := c.timeAt(int64(len(in) - 1))
	outLen := int(math.Floor(endTime*analysisRate)) + 1
	out := make([]float64, outLen)
	for i := range out {
		pos := c.sampleAt(float64(i) / analysisRate)
		j := int(math.Floor(pos))
		frac := pos - float64(j)
		switch {
		case j >= len(in)-1:
			out[i] = in[len(in)-1]
		case j < 0:
			out[i] = in[0]
		default:
			out[i] = in[j]*(1-frac) + in[j+1]*frac
		}
	}
	return out
}
