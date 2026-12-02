package workbench

import (
	"fmt"
	"sort"
	"strings"
)

const rangeEps = 1e-4

// segmentMatchesBase 判断稿件区间是否原样保留了某个初始估计音符
// （音名与起止范围都一致）。只有“相对初始估计做出的修改”才参与冲突对账，
// 否则一位老师未改动的远处音符会和另一位老师的订正被误判为冲突。
func segmentMatchesBase(s ApprovedSegment, notes []Note) bool {
	for _, n := range notes {
		midi, err := parseNoteLabel(n.Label)
		if err != nil {
			continue
		}
		if s.MIDI == midi &&
			absFloat(s.Start-n.Start) <= rangeEps &&
			absFloat(s.End-n.End) <= rangeEps {
			return true
		}
	}
	return false
}

func absFloat(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

type changePair struct {
	range_ TimeRange
	a, b   ApprovedSegment
	kind   string
}

// findConflicts 在两份稿子“各自相对初始估计的修改段”之间寻找互相排斥的
// 重叠：音名不同 → 标签冲突；位置备选不同 → 边界冲突。返回的每个 Conflict
// 都带“共同受影响的原声范围”和双方备选段值。
func findConflicts(dA, dB Draft) []Conflict {
	var pairs []changePair
	for _, a := range dA.Segments {
		if segmentMatchesBase(a, dA.BaseNotes) {
			continue
		}
		for _, b := range dB.Segments {
			if segmentMatchesBase(b, dB.BaseNotes) {
				continue
			}
			r := (TimeRange{a.Start, a.End}).intersection(TimeRange{b.Start, b.End})
			if r.length() <= 1e-3 {
				continue
			}
			kind := ConflictBoundary
			if a.MIDI != b.MIDI {
				kind = ConflictLabel
				if absFloat(a.Start-b.Start) > rangeEps || absFloat(a.End-b.End) > rangeEps {
					kind = ConflictBoth
				}
			} else if absFloat(a.Start-b.Start) <= rangeEps && absFloat(a.End-b.End) <= rangeEps {
				// 同一决定（同样的标签与边界），不是冲突。
				continue
			}
			pairs = append(pairs, changePair{range_: r, a: a, b: b, kind: kind})
		}
	}
	// 边界移动类冲突（操作留痕里同一基础边界被两边移到不同位置）。
	pairs = append(pairs, moveBoundaryPairs(dA, dB)...)

	clusters := clusterPairs(pairs)
	out := make([]Conflict, 0, len(clusters))
	for i, cl := range clusters {
		id := fmt.Sprintf("conflict-%d", i+1)
		r := TimeRange{Start: cl.minStart, End: cl.maxEnd}
		first := cl.pairs[0]
		kind := first.kind
		for _, p := range cl.pairs[1:] {
			if p.kind == ConflictLabel || p.kind == ConflictBoth {
				kind = ConflictBoth
				if first.kind == ConflictBoundary {
					kind = ConflictLabel
				}
			}
		}
		optA := ConflictOption{Choice: "a", DraftID: dA.DraftID, Teacher: dA.Teacher, Range: r, Label: first.a.Label, MIDI: first.a.MIDI, Segment: first.a}
		optB := ConflictOption{Choice: "b", DraftID: dB.DraftID, Teacher: dB.Teacher, Range: r, Label: first.b.Label, MIDI: first.b.MIDI, Segment: first.b}
		// 若簇内有多对，选项标签取各自一方在该范围上的代表段。
		for _, p := range cl.pairs {
			if p.a.MIDI != optA.MIDI {
				optA.Label = p.a.Label
				optA.MIDI = p.a.MIDI
				optA.Segment = p.a
			}
			if p.b.MIDI != optB.MIDI {
				optB.Label = p.b.Label
				optB.MIDI = p.b.MIDI
				optB.Segment = p.b
			}
		}
		msg := conflictMessage(kind, r, optA, optB, dA.Teacher, dB.Teacher)
		out = append(out, Conflict{
			ID: id, Kind: kind, Range: r, Message: msg,
			Options: []ConflictOption{optA, optB},
		})
	}
	return out
}

func conflictMessage(kind string, r TimeRange, a, b ConflictOption, teacherA, teacherB string) string {
	ta := teacherA
	if ta == "" {
		ta = "老师甲"
	}
	tb := teacherB
	if tb == "" {
		tb = "老师乙"
	}
	switch kind {
	case ConflictBoundary:
		return fmt.Sprintf("%.3f–%.3f 秒处边界位置互相排斥：%s 主张边界归属「%s」，%s 主张「%s」；请选定后才形成该段核准值。",
			r.Start, r.End, ta, a.Label, tb, b.Label)
	case ConflictBoth:
		return fmt.Sprintf("%.3f–%.3f 秒的原声范围上，边界与音名同时冲突：%s 的「%s」与 %s 的「%s」不能同时成立；请选定一种核准值。",
			r.Start, r.End, ta, a.Label, tb, b.Label)
	default:
		return fmt.Sprintf("%.3f–%.3f 秒（共同受影响的原声范围）音名互相排斥：%s 核准为「%s」，%s 核准为「%s」；请选定后才形成该段核准值。",
			r.Start, r.End, ta, a.Label, tb, b.Label)
	}
}

type pairCluster struct {
	pairs    []changePair
	minStart float64
	maxEnd   float64
}

// clusterPairs 把范围有正长度重叠的冲突对聚成一组；仅端点相接不算同一段。
func clusterPairs(pairs []changePair) []pairCluster {
	sorted := make([]changePair, len(pairs))
	copy(sorted, pairs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].range_.Start < sorted[j].range_.Start })
	var clusters []pairCluster
	for _, p := range sorted {
		placed := false
		for ci := range clusters {
			c := &clusters[ci]
			// 与簇内任一范围正重叠即归入。
			for _, q := range c.pairs {
				if p.range_.overlaps(q.range_) {
					c.pairs = append(c.pairs, p)
					c.minStart = minFloat(c.minStart, p.range_.Start)
					c.maxEnd = maxFloat(c.maxEnd, p.range_.End)
					placed = true
					break
				}
			}
			if placed {
				break
			}
		}
		if !placed {
			clusters = append(clusters, pairCluster{pairs: []changePair{p}, minStart: p.range_.Start, maxEnd: p.range_.End})
		}
	}
	return clusters
}

// moveBoundaryPairs 从操作留痕中识别同一基础边界被两份稿子移到不同位置。
func moveBoundaryPairs(dA, dB Draft) []changePair {
	movesA := map[int]float64{}
	movesB := map[int]float64{}
	segByBaseA := map[int]ApprovedSegment{}
	segByBaseB := map[int]ApprovedSegment{}
	for _, op := range dA.Ops {
		if op.Kind != "move" {
			continue
		}
		boundary := op.TargetBase
		if op.Edge == "end" {
			boundary = op.TargetBase
		} else if op.Edge == "start" && op.TargetBase > 0 {
			boundary = op.TargetBase - 1
		}
		movesA[boundary] = op.To
	}
	for _, op := range dB.Ops {
		if op.Kind != "move" {
			continue
		}
		boundary := op.TargetBase
		if op.Edge == "start" && op.TargetBase > 0 {
			boundary = op.TargetBase - 1
		}
		movesB[boundary] = op.To
	}
	for i := range dA.Segments {
		segByBaseA[dA.Segments[i].Origin] = dA.Segments[i]
	}
	for i := range dB.Segments {
		segByBaseB[dB.Segments[i].Origin] = dB.Segments[i]
	}
	var out []changePair
	for bPos, pA := range movesA {
		pB, ok := movesB[bPos]
		if !ok || absFloat(pA-pB) <= 1e-3 || bPos+1 >= len(dA.BaseNotes) {
			continue
		}
		r := TimeRange{Start: minFloat(pA, pB), End: maxFloat(pA, pB)}
		aSeg := segByBaseA[bPos]
		bSeg := segByBaseB[bPos+1]
		if aSeg.ID == "" {
			aSeg = dA.Segments[0]
		}
		if bSeg.ID == "" {
			bSeg = dB.Segments[0]
		}
		out = append(out, changePair{range_: r, a: aSeg, b: bSeg, kind: ConflictBoundary})
	}
	return out
}

// MergeDrafts 是合并两份离线稿的公开入口（HTTP 与工具命令共用）。
func MergeDrafts(req MergeRequest) (*MergeResult, error) {
	return mergeDrafts(req)
}

// mergeDrafts 执行完整合并：源样点校验 → 共同初始估计校验 → 冲突检测 →
// 按裁决融合出最终核准区间。
func mergeDrafts(req MergeRequest) (*MergeResult, error) {
	if len(req.Drafts) != 2 {
		return nil, fmt.Errorf("合并需要恰好两份离线稿，当前收到 %d 份", len(req.Drafts))
	}
	dA, err := normalizeDraft(req.Drafts[0])
	if err != nil {
		return nil, fmt.Errorf("稿件甲无效：%w", err)
	}
	dB, err := normalizeDraft(req.Drafts[1])
	if err != nil {
		return nil, fmt.Errorf("稿件乙无效：%w", err)
	}
	source := dA.Source
	if len(req.WAV) > 0 {
		info, err := sourceInfoFromWAV(req.WAV, req.SourceName)
		if err != nil {
			return nil, err
		}
		if info.Fingerprint != dA.Source.Fingerprint {
			return nil, &sourceMismatchError{Expected: dA.Source.Fingerprint, Actual: info.Fingerprint, Name: req.SourceName}
		}
		if info.Fingerprint != dB.Source.Fingerprint {
			return nil, &sourceMismatchError{Expected: dB.Source.Fingerprint, Actual: info.Fingerprint, Name: req.SourceName}
		}
		source = info
	} else if dA.Source.Fingerprint != dB.Source.Fingerprint {
		return nil, &sourceMismatchError{Expected: dA.Source.Fingerprint, Actual: dB.Source.Fingerprint}
	}
	if !dA.Params.equals(dB.Params) || hashBase(dA.Params, dA.Frames, dA.BaseNotes) != hashBase(dB.Params, dB.Frames, dB.BaseNotes) {
		return nil, &baseMismatchError{Detail: "两份稿件内嵌的参数或逐帧估计不一致，不能用同一份初始估计对账"}
	}

	conflicts := findConflicts(dA, dB)
	resolutions := map[string]Resolution{}
	for _, res := range req.Resolutions {
		resolutions[res.ConflictID] = res
	}
	for _, c := range conflicts {
		if _, ok := resolutions[c.ID]; !ok {
			continue
		}
		res := resolutions[c.ID]
		if res.Choice != "a" && res.Choice != "b" && res.Choice != "custom" {
			return nil, fmt.Errorf("冲突 %s 的裁决选择无效：%q", c.ID, res.Choice)
		}
		if res.Choice == "custom" {
			if _, err := parseNoteLabel(res.Label); err != nil {
				return nil, fmt.Errorf("冲突 %s 的自定义音名无效：%w", c.ID, err)
			}
			if res.Start < 0 || res.End <= res.Start {
				return nil, fmt.Errorf("冲突 %s 的自定义范围无效", c.ID)
			}
		}
	}
	// 裁决引用了不存在的冲突也要报错，避免前端状态错位。
	known := map[string]bool{}
	for _, c := range conflicts {
		known[c.ID] = true
	}
	for id := range resolutions {
		if !known[id] {
			return nil, fmt.Errorf("裁决引用了不存在的冲突 %s", id)
		}
	}

	fused, resolved, err := fuse(dA, dB, conflicts, resolutions)
	if err != nil {
		return nil, err
	}
	unresolved := []Conflict{}
	for _, c := range conflicts {
		if _, ok := resolutions[c.ID]; !ok {
			unresolved = append(unresolved, c)
		}
	}
	return &MergeResult{
		Format:    MergeFormat,
		Source:    source,
		Params:    dA.Params,
		BaseNotes: dA.BaseNotes,
		Frames:    dA.Frames,
		Accepted:  fused,
		Conflicts: unresolved,
		Resolved:  resolved,
		Ready:     len(unresolved) == 0,
		Notices:   []string{"核准音分按正确目标音高与最终归属的有效估计帧计算；无有效帧时为空。"},
	}, nil
}

// fuse 用原子时间格做三方融合：初始估计为底，两份稿子各自的修改参与投票；
// 未裁决冲突范围留洞，已裁决冲突范围按人的选择生成该段核准值。
func fuse(dA, dB Draft, conflicts []Conflict, resolutions map[string]Resolution) ([]ApprovedSegment, []ApprovedSegment, error) {
	holes := map[string]TimeRange{} // conflictID -> range（未裁决）
	resolvedRanges := map[string]TimeRange{}
	var resolvedInputs []SegmentInput
	for _, c := range conflicts {
		res, decided := resolutions[c.ID]
		if !decided {
			holes[c.ID] = c.Range
			continue
		}
		resolvedRanges[c.ID] = c.Range
		label := c.Options[0].Label
		start, end := c.Range.Start, c.Range.End
		kind := "resolved"
		switch res.Choice {
		case "a":
			label = c.Options[0].Label
		case "b":
			label = c.Options[1].Label
		case "custom":
			label = strings.TrimSpace(res.Label)
			if res.End > res.Start {
				start, end = res.Start, res.End
			}
		}
		resolvedInputs = append(resolvedInputs, SegmentInput{
			ID: "resolved-" + c.ID, Label: label, Start: start, End: end, Kind: kind,
		})
	}

	cutSet := map[float64]bool{}
	addCuts := func(ts ...float64) {
		for _, t := range ts {
			if t >= 0 {
				cutSet[t] = true
			}
		}
	}
	for _, n := range dA.BaseNotes {
		addCuts(n.Start, n.End)
	}
	for _, s := range dA.Segments {
		addCuts(s.Start, s.End)
	}
	for _, s := range dB.Segments {
		addCuts(s.Start, s.End)
	}
	for _, c := range conflicts {
		addCuts(c.Range.Start, c.Range.End)
	}
	cuts := make([]float64, 0, len(cutSet))
	for t := range cutSet {
		cuts = append(cuts, t)
	}
	sort.Float64s(cuts)
	// 合并过近的切点。
	mergedCuts := cuts[:0]
	for _, t := range cuts {
		if len(mergedCuts) > 0 && absFloat(t-mergedCuts[len(mergedCuts)-1]) < 1e-6 {
			continue
		}
		mergedCuts = append(mergedCuts, t)
	}
	cuts = mergedCuts

	cover := func(segs []ApprovedSegment, m float64) *ApprovedSegment {
		for i := range segs {
			if segs[i].Start-epsTime <= m && segs[i].End+epsTime >= m {
				return &segs[i]
			}
		}
		return nil
	}
	coverNote := func(notes []Note, m float64) *Note {
		for i := range notes {
			if notes[i].Start-epsTime <= m && notes[i].End+epsTime >= m {
				return &notes[i]
			}
		}
		return nil
	}
	inHole := func(m float64) bool {
		for _, r := range holes {
			if m >= r.Start-epsTime && m <= r.End+epsTime {
				return true
			}
		}
		for _, r := range resolvedRanges {
			if m >= r.Start-epsTime && m <= r.End+epsTime {
				return true
			}
		}
		return false
	}

	var cells []SegmentInput
	for i := 0; i+1 < len(cuts); i++ {
		x, y := cuts[i], cuts[i+1]
		if y-x <= 1e-6 {
			continue
		}
		m := (x + y) / 2
		if inHole(m) {
			continue
		}
		na := coverNote(dA.BaseNotes, m)
		sa := cover(dA.Segments, m)
		sb := cover(dB.Segments, m)
		var label string
		kind := "estimate"
		switch {
		case sa != nil && sb != nil && segmentMatchesBase(*sa, dA.BaseNotes) == false && segmentMatchesBase(*sb, dB.BaseNotes) == false:
			if sa.MIDI == sb.MIDI {
				label = sa.Label
				kind = "merged"
			} else {
				// 理论上已被冲突范围覆盖；防御性地保留甲值并记为合并。
				label = sa.Label
				kind = "merged"
			}
		case sa != nil && !segmentMatchesBase(*sa, dA.BaseNotes):
			label = sa.Label
			kind = sa.Kind
		case sb != nil && !segmentMatchesBase(*sb, dB.BaseNotes):
			label = sb.Label
			kind = sb.Kind
		case na != nil:
			label = na.Label
		case sa != nil:
			label = sa.Label
		case sb != nil:
			label = sb.Label
		default:
			continue // 无音符覆盖的空隙
		}
		cells = append(cells, SegmentInput{Label: label, Start: x, End: y, Kind: kind})
	}

	allInputs := append(cells, resolvedInputs...)
	enriched, err := enrichSegments(allInputs, dA.Frames, dA.Params, dA.Source.Duration)
	if err != nil {
		return nil, nil, err
	}
	var resolved []ApprovedSegment
	accepted := make([]ApprovedSegment, 0, len(enriched))
	for _, s := range enriched {
		if s.Kind == "resolved" {
			s.Status = "resolved"
			resolved = append(resolved, s)
		}
		accepted = append(accepted, s)
	}
	sortSegments(accepted)
	sortSegments(resolved)
	return accepted, resolved, nil
}
