package workbench

import "fmt"

// Scenario 是任务要求的可复现双稿演练：
//   - DraftA：老师甲从长音（演示中的 A4）尾端划出一个短音；
//   - DraftB：老师乙订正远处的 G4 音名（与甲的拆分范围不相交）→ 两份可一起接收；
//   - ConflictDraftB：老师乙订正的恰好是甲划出的尾段 → 产生共同受影响范围冲突，
//     必须待人裁决后才形成该段核准值。
type Scenario struct {
	WAV            []byte    `json:"wav"`
	SourceName     string    `json:"sourceName"`
	Pack           BasePack  `json:"pack"`
	SplitAt        float64   `json:"splitAt"`
	ConflictRange  TimeRange `json:"conflictRange"`
	DraftA         Draft     `json:"draftA"`
	DraftB         Draft     `json:"draftB"`
	ConflictDraftB Draft     `json:"conflictDraftB"`
	Notes          []Note    `json:"notes"`
}

// BuildScenario 用内置演示录音与同一份初始估计构造两份离线稿。
func BuildScenario() (Scenario, error) {
	req := demo()
	out, err := run(req)
	if err != nil {
		return Scenario{}, err
	}
	if len(out.Notes) < 2 {
		return Scenario{}, fmt.Errorf("演示分析应得到两个初始音符，实际 %d 个", len(out.Notes))
	}
	long := out.Notes[0]    // A4 长音
	distant := out.Notes[1] // G4 远处音
	if long.Label != "A4" || distant.Label != "G4" {
		return Scenario{}, fmt.Errorf("演示音符与预期不符：%s / %s", long.Label, distant.Label)
	}
	hop := float64(req.HopMS) / 1000
	grid := edgeGrid(out.Frames, hop)

	// 目标：从长音尾端划出约 0.22 秒的短音，并吸附到帧边界网格，
	// 保证短音内仍有多个有效估计帧。
	k := snapTime(long.End-0.22, grid)
	if k <= long.Start+0.35 || k >= long.End-0.06 {
		// 网格吸附后若不理想，退化为按比例切在尾端 22% 处。
		k = long.End - (long.End-long.Start)*0.25
	}
	tail := TimeRange{Start: k, End: long.End}
	if tail.length() < 0.08 {
		return Scenario{}, fmt.Errorf("划出的尾段过短：%.3f–%.3f", k, long.End)
	}

	source := *out.Source
	pack := BasePack{Source: source, Params: paramsOf(req), Frames: out.Frames, BaseNotes: out.Notes}
	name := "双师演练-同一份录音.wav"
	source.Name = name

	// 甲稿：长音拆成“剩余长音 + 尾端短音”，音名沿用 A4（边界编辑）。
	aInputs := []SegmentInput{
		{ID: "a-long", Label: long.Label, Start: long.Start, End: k, Origin: 0, Kind: "split"},
		{ID: "a-tail", Label: long.Label, Start: k, End: long.End, Origin: 0, Kind: "split"},
		{ID: "a-distant", Label: distant.Label, Start: distant.Start, End: distant.End, Origin: 1, Kind: "estimate"},
	}
	draftA, err := buildDraft(DraftRequest{
		Teacher: "老师甲 · 尾端划出短音", Name: name, Pack: &pack,
		Segments: aInputs,
		Ops:      []EditOp{{Kind: "split", TargetBase: 0, At: k, LeftLabel: long.Label, RightLabel: long.Label}},
	})
	if err != nil {
		return Scenario{}, err
	}

	// 乙稿（并行接收情形）：只把远处 G4 订正为目标音 G♯4，不碰长音。
	bInputs := []SegmentInput{
		{ID: "b-long", Label: long.Label, Start: long.Start, End: long.End, Origin: 0, Kind: "estimate"},
		{ID: "b-distant", Label: "G♯4", Start: distant.Start, End: distant.End, Origin: 1, Kind: "rename"},
	}
	draftB, err := buildDraft(DraftRequest{
		Teacher: "老师乙 · 订正远处音名", Name: name, Pack: &pack,
		Segments: bInputs,
		Ops:      []EditOp{{Kind: "rename", TargetBase: 1, From: distant.Label, Label: "G♯4"}},
	})
	if err != nil {
		return Scenario{}, err
	}

	// 乙稿（冲突情形）：乙订正的正是甲划出的尾段，把它核准为 A♯4；
	// 左侧剩余长音保持 A4。两份稿子在 [k, long.End] 上标签互斥。
	cbInputs := []SegmentInput{
		{ID: "cb-long", Label: long.Label, Start: long.Start, End: k, Origin: 0, Kind: "split"},
		{ID: "cb-tail", Label: "A♯4", Start: k, End: long.End, Origin: 0, Kind: "rename"},
		{ID: "cb-distant", Label: distant.Label, Start: distant.Start, End: distant.End, Origin: 1, Kind: "estimate"},
	}
	conflictB, err := buildDraft(DraftRequest{
		Teacher: "老师乙 · 订正尾段音名", Name: name, Pack: &pack,
		Segments: cbInputs,
		Ops:      []EditOp{{Kind: "rename", TargetBase: 0, Range: &tail, From: long.Label, Label: "A♯4"}},
	})
	if err != nil {
		return Scenario{}, err
	}

	return Scenario{
		WAV:            req.WAV,
		SourceName:     name,
		Pack:           pack,
		SplitAt:        k,
		ConflictRange:  tail,
		DraftA:         draftA,
		DraftB:         draftB,
		ConflictDraftB: conflictB,
		Notes:          out.Notes,
	}, nil
}
