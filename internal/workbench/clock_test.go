package workbench

import (
	"math"
	"testing"
)

func TestClockBoundariesAndTwoAnchors(t *testing.T) {
	// 两条记录即可覆盖整个分析范围（题目形式的最小合法集）。
	c, err := buildClock([]Anchor{{0, 0}, {16000, 2.0}}, 16000)
	if err != nil {
		t.Fatalf("两条合法记录被拒绝: %v", err)
	}
	if got := c.rateAt(0); math.Abs(got-8000) > 1e-9 {
		t.Fatalf("两点一线有效采样率 = %.2f，应为 8000", got)
	}
	if got := c.timeAt(8000); math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("中点时间 = %.3f，应为 1", got)
	}

	// 末条标记超过结尾是允许的（覆盖到片尾），但不允许首条不在样点 0。
	if _, err := buildClock([]Anchor{{0, 0}, {20000, 2.5}}, 16000); err != nil {
		t.Fatalf("末条超出结尾应被接受: %v", err)
	}

	// 分段边界：样点恰好落在标记上时取标记时间，不跨段。
	tri, err := buildClock([]Anchor{{0, 0}, {7900, 1.0}, {16000, 2.0}}, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if got := tri.timeAt(7900); got != 1.0 {
		t.Fatalf("边界样点时间 = %.4f，应为 1", got)
	}
	if got := tri.segment(7900); got != 0 {
		t.Fatalf("边界样点应属于左段，得到段 %d", got)
	}
	if got := tri.segment(7901); got != 1 {
		t.Fatalf("边界后一样点应属于右段，得到段 %d", got)
	}
	// 逆映射在边界两侧连续。
	if got := tri.sampleAt(1.0); got != 7900 {
		t.Fatalf("sampleAt(1) = %.2f，应为 7900", got)
	}

	// 各种非法记录都要给出明确原因。
	bad := []struct {
		name    string
		anchors []Anchor
		samples int
	}{
		{"单条记录", []Anchor{{0, 0}}, 16000},
		{"空记录", nil, 16000},
		{"负样点", []Anchor{{-1, 0}, {16000, 2.0}}, 16000},
		{"负时间", []Anchor{{0, 0}, {16000, -1.0}}, 16000},
		{"零时长段", []Anchor{{0, 0}, {8000, 0}, {16000, 2.0}}, 16000},
		{"首点不在零", []Anchor{{10, 0}, {16000, 2.0}}, 16000},
		{"结尾差一个样点", []Anchor{{0, 0}, {15998, 2.0}}, 16000},
	}
	for _, tc := range bad {
		if _, err := buildClock(tc.anchors, tc.samples); err == nil {
			t.Fatalf("%s 应被拒绝", tc.name)
		}
	}
}

func TestCorrectResamplingContent(t *testing.T) {
	// 恒定走时偏差：源样点 8000 对应实测 1.01 秒（录音笔偏快约 1%）。
	// 校正后输出长度应按实测时长收缩，且端点映射准确。
	clk, err := buildClock([]Anchor{{0, 0}, {8000, 1.01}}, 8000)
	if err != nil {
		t.Fatal(err)
	}
	in := make([]float64, 8000)
	for i := range in {
		in[i] = float64(i)
	}
	out := correct(in, clk)
	// 实测时长 1.01 秒 → 约 8080 个 8 kHz 输出样点。
	if math.Abs(float64(len(out))-8080) > 2 {
		t.Fatalf("校正后长度 = %d，应约 8080", len(out))
	}
	// 输出端点对应输入首尾，线性插值无越界。
	if out[0] != 0 {
		t.Fatalf("输出首点 = %.2f，应为 0", out[0])
	}
	if math.Abs(out[len(out)-1]-7999) > 1 {
		t.Fatalf("输出末点 = %.2f，应贴近 7999", out[len(out)-1])
	}
	// 单调性。
	for i := 1; i < len(out); i++ {
		if out[i] < out[i-1] {
			t.Fatal("校正输出非单调")
		}
	}
}
