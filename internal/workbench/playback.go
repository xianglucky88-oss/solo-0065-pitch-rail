package workbench

// PlaybackTrace 记录一轮连续复听中实际遍历的区间与断点状态。
type PlaybackTrace struct {
	Played   []PlayRun `json:"played"`
	StopAt   *int      `json:"stopAt,omitempty"` // 停住时的首个缺失帧位置
	Finished bool      `json:"finished"`
}

// ContinuousSession 是接手人“连续复听”的有状态游标。一轮从最早所选窗
// 起点开始；遇到计划内最早缺样帧即停在该帧之前；单独点听其他窗不会
// 改动这里的 Cursor；补件只更新 Review，是否继续由接手人点击决定，
// 继续时第一帧就是断点位置（刚恢复的源样本）。
type ContinuousSession struct {
	Review   *Review
	Cursor   int // 下一个待播放的零基源帧位置
	Stopped  bool
	StopAt   *int
	Finished bool
	Played   []PlayRun // 本轮（含暂停前后）实际播放过的区间
}

// NewContinuousSession 以最早所选窗起点为游标开始一轮。
func NewContinuousSession(r *Review) *ContinuousSession {
	cursor := 0
	if r != nil && len(r.Plan.Segments) > 0 {
		cursor = r.Plan.EarliestStart
	}
	return &ContinuousSession{Review: r, Cursor: cursor}
}

// Resume 使用（可能已应用恢复件的）新复查结果从当前游标继续。
// 返回本次调用实际播放的区间；若断点仍缺证则立即停在同一位置。
func (s *ContinuousSession) Resume(r *Review) []PlayRun {
	s.Review = r
	s.Stopped = false
	s.StopAt = nil
	var now []PlayRun
	if r == nil {
		s.Stopped = true
		return now
	}
	for {
		plan := r.Plan
		if len(plan.Segments) == 0 || s.Cursor >= plan.LatestEnd {
			s.Finished = true
			return now
		}

		// 找到游标所在或之后的第一个计划段（所选窗并集）。
		segIndex := -1
		for i := range plan.Segments {
			seg := plan.Segments[i]
			if s.Cursor < seg.End {
				segIndex = i
				break
			}
		}
		if segIndex == -1 {
			s.Finished = true
			return now
		}
		seg := plan.Segments[segIndex]
		if s.Cursor < seg.Start {
			// 两段所选窗之间未选时段：直接跳过，不播放。
			s.Cursor = seg.Start
		}

		// 在该计划段内找包含游标的完好运行段。
		runIndex := -1
		for i := range plan.Runs {
			run := plan.Runs[i]
			if run.Start >= seg.End {
				break
			}
			if run.End <= seg.Start {
				continue
			}
			if run.Start <= s.Cursor && s.Cursor < run.End {
				runIndex = i
				break
			}
		}
		if runIndex == -1 {
			// 游标落在所选段内的缺样位置：断点即此位置，停住且不播放它。
			pos := s.Cursor
			s.Stopped = true
			s.StopAt = &pos
			return now
		}

		run := plan.Runs[runIndex]
		from := s.Cursor
		if from < run.Start {
			from = run.Start
		}
		to := run.End
		part := PlayRun{Start: from, End: to}
		now = append(now, part)
		s.Played = append(s.Played, part)
		s.Cursor = to

		if to < seg.End {
			// 运行段因缺帧而结束：下一帧就是断点。
			pos := to
			s.Stopped = true
			s.StopAt = &pos
			return now
		}
		// 已到本段末尾，循环处理与下一段之间的未选间隔。
	}
}

// Trace 汇总本轮至今播放过的全部帧位置（去重区间视图由调用方按需合并）。
func (s *ContinuousSession) Trace() PlaybackTrace {
	return PlaybackTrace{Played: append([]PlayRun(nil), s.Played...), StopAt: s.StopAt, Finished: s.Finished}
}

// PlayedFrameCount 返回本轮已播放的源帧数（区间长度之和；暂停恢复后
// 前后拼接，重叠并集在计划层已合并，因此不会重复计数）。
func (s *ContinuousSession) PlayedFrameCount() int {
	n := 0
	for _, r := range s.Played {
		n += r.End - r.Start
	}
	return n
}
