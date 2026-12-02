package workbench

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// 交接件格式标识。主件只携带当次设置、原时间位置、重做所选窗必需的
// 原采样率/原声道 PCM 样本；恢复件只携带补证用的少量源采样帧。
const (
	HandoverFormat  = "pitch-rail-handover"
	HandoverVersion = 1

	RecoveryFormat  = "pitch-rail-recovery"
	RecoveryVersion = 1
)

// ErrBatchMismatch 表示恢复件与主件不属于同一批源录音（批次号或源内容
// 指纹不一致），不得用来更新证据状态。
var ErrBatchMismatch = errors.New("恢复件与主件不是同一批录音")

// SourceFingerprint 描述源录音的原始格式与整段 data 块指纹，用于把
// 恢复件与主件批次对应起来。
type SourceFingerprint struct {
	Rate       int    `json:"rate"`
	Channels   int    `json:"channels"`
	Bits       int    `json:"bits"`
	Frames     int    `json:"frames"` // 整份源录音的零基采样帧总数
	DataSHA256 string `json:"dataSha256"`
}

// Settings 是“当次设置”：与 /api/run 的分析参数一一对应。
type Settings struct {
	A4        float64 `json:"a4"`
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Threshold float64 `json:"threshold"`
	HopMS     int     `json:"hopMs"`
}

func (s Settings) toRequest() request {
	return request{A4: s.A4, Low: s.Low, High: s.High, Threshold: s.Threshold, HopMS: s.HopMS}
}

func settingsFrom(r request) Settings {
	return Settings{A4: r.A4, Low: r.Low, High: r.High, Threshold: r.Threshold, HopMS: r.HopMS}
}

// WindowSpec 是一个所选窗（一个被选中的音高分析帧）的原时间位置。
// Start/End 是重做该窗所必需的零基源采样帧半开区间，由分析网格与
// 重采样支撑范围确定性推出。
type WindowSpec struct {
	ID         string  `json:"id"`
	FrameIndex int     `json:"frameIndex"`
	Center     float64 `json:"center"`
	Start      int     `json:"start"`
	End        int     `json:"end"`
	Label      string  `json:"label,omitempty"`
}

// PCMSegment 是一段位置连续的原始交织 PCM16 样本。Start 是该段第一帧
// 的零基源位置；段与段之间允许有洞（被删帧保留原位置语义）。
type PCMSegment struct {
	Start int    `json:"start"`
	PCM   string `json:"pcm"` // base64(interleaved LE int16), 帧数 = len解码/(2*channels)
}

// Handover 是老师发出的交接主件。
type Handover struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	BatchID   string            `json:"batchId"`
	Source    SourceFingerprint `json:"source"`
	Settings  Settings          `json:"settings"`
	Windows   []WindowSpec      `json:"windows"`
	Segments  []PCMSegment      `json:"segments"`
	CreatedAt string            `json:"createdAt,omitempty"`
	Tool      string            `json:"tool,omitempty"`
}

// RecoveryFrame 是恢复件中的一个源采样帧（包含该位置全部声道原值）。
type RecoveryFrame struct {
	Position int    `json:"position"`
	PCM      string `json:"pcm"` // base64(interleaved LE int16), 长度必须为 2*channels
}

// Recovery 是单独另存的恢复件，通常远小于所选 PCM。
type Recovery struct {
	Format  string            `json:"format"`
	Version int               `json:"version"`
	BatchID string            `json:"batchId"`
	Source  SourceFingerprint `json:"source"`
	Frames  []RecoveryFrame   `json:"frames"`
}

// WindowStatus 标出每个所选窗的可复测状态。
type WindowStatus string

const (
	WindowReady           WindowStatus = "ready"            // 设置与必需样本齐备，已实际重算
	WindowMissingSamples  WindowStatus = "missing-samples"  // 必需源样本缺失
	WindowMissingSettings WindowStatus = "missing-settings" // 当次设置缺失或越界
)

// WindowReview 是接手方只凭交接件得到的单窗复测结论。
type WindowReview struct {
	ID         string       `json:"id"`
	FrameIndex int          `json:"frameIndex"`
	Center     float64      `json:"center"`
	Start      int          `json:"start"`
	End        int          `json:"end"`
	Status     WindowStatus `json:"status"`
	Missing    []int        `json:"missing"`
	Reason     string       `json:"reason,omitempty"`
	Result     *Frame       `json:"result,omitempty"`
}

// PlaySegment 是合并重叠后的连续复听区间（所选窗覆盖范围的并集）。
type PlaySegment struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// PlayRun 是计划区间内当前证据完好的一段连续源样本。
type PlayRun struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// PlayPlan 描述一轮连续复听的顺序、重叠合并、缺样断点。
type PlayPlan struct {
	Segments      []PlaySegment `json:"segments"`   // 所选窗范围并集（未选时段已排除）
	Runs          []PlayRun     `json:"runs"`       // 其中实际有样本的连续段
	Missing       []int         `json:"missing"`    // 计划内全部缺失位置（升序）
	Breakpoint    *int          `json:"breakpoint"` // 最早缺失位置：本轮断点
	EarliestStart int           `json:"earliestStart"`
	LatestEnd     int           `json:"latestEnd"`
}

// Review 是接手复测的完整结果。
type Review struct {
	Format        string         `json:"format"`
	BatchID       string         `json:"batchId"`
	SettingsOK    bool           `json:"settingsOk"`
	SettingsError string         `json:"settingsError,omitempty"`
	Windows       []WindowReview `json:"windows"`
	Plan          PlayPlan       `json:"plan"`
	ReadyCount    int            `json:"readyCount"`
}

// ApplyReport 描述恢复件应用结果。
type ApplyReport struct {
	Applied []int `json:"applied"` // 本次补入的位置
	Merged  int   `json:"merged"`  // 合并后样本段数
}

func decodeBase64PCM(value string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("PCM base64 解码失败: %w", err)
	}
	return b, nil
}

func encodeBase64PCM(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// decodedSegment 是解码后的样本段。
type decodedSegment struct {
	start  int
	pcm    []byte
	frames int
}

func (s decodedSegment) end(stride int) int { return s.start + s.frames }

// sampleStore 提供按绝对零基帧位置的样本查询。
type sampleStore struct {
	rate       int
	channels   int
	stride     int
	frameCount int
	segs       []decodedSegment // 按 start 升序、互不重叠
}

func newSampleStore(h *Handover) (*sampleStore, error) {
	if h.Source.Rate <= 0 || h.Source.Channels < 1 || h.Source.Channels > 2 || h.Source.Bits != 16 {
		return nil, fmt.Errorf("主件缺少有效的原采样率/原声道 PCM16 描述")
	}
	stride := 2 * h.Source.Channels
	st := &sampleStore{rate: h.Source.Rate, channels: h.Source.Channels, stride: stride, frameCount: h.Source.Frames}
	for _, seg := range h.Segments {
		pcm, err := decodeBase64PCM(seg.PCM)
		if err != nil {
			return nil, err
		}
		if len(pcm)%stride != 0 {
			return nil, fmt.Errorf("样本段起点 %d 的 PCM 长度不是声道帧的整数倍", seg.Start)
		}
		n := len(pcm) / stride
		if n == 0 {
			continue
		}
		if seg.Start < 0 || (h.Source.Frames > 0 && seg.Start+n > h.Source.Frames) {
			return nil, fmt.Errorf("样本段 [%d,%d) 超出源录音帧范围 [0,%d)", seg.Start, seg.Start+n, h.Source.Frames)
		}
		st.segs = append(st.segs, decodedSegment{start: seg.Start, pcm: pcm, frames: n})
	}
	sort.Slice(st.segs, func(i, j int) bool { return st.segs[i].start < st.segs[j].start })
	for i := 1; i < len(st.segs); i++ {
		if st.segs[i].start < st.segs[i-1].end(stride) {
			return nil, fmt.Errorf("样本段在位置 %d 附近重叠", st.segs[i].start)
		}
	}
	return st, nil
}

// segmentAt 返回包含绝对帧 pos 的段（及其帧内偏移）。
func (st *sampleStore) segmentAt(pos int) (decodedSegment, int, bool) {
	idx := sort.Search(len(st.segs), func(i int) bool {
		return st.segs[i].start+st.segs[i].frames > pos
	})
	if idx >= len(st.segs) {
		return decodedSegment{}, 0, false
	}
	seg := st.segs[idx]
	if pos < seg.start || pos >= seg.end(st.stride) {
		return decodedSegment{}, 0, false
	}
	return seg, pos - seg.start, true
}

func (st *sampleStore) hasFrame(pos int) bool {
	_, _, ok := st.segmentAt(pos)
	return ok
}

func (st *sampleStore) frameBytes(pos int) ([]byte, bool) {
	seg, off, ok := st.segmentAt(pos)
	if !ok {
		return nil, false
	}
	base := off * st.stride
	return seg.pcm[base : base+st.stride], true
}

func (st *sampleStore) monoAt(pos int) float64 {
	seg, off, ok := st.segmentAt(pos)
	if !ok {
		// 证据检查已保证不会在重算路径上走到这里；返回 0 也不会掩盖
		// 缺失，因为 Review 会先拦下缺样窗。
		return 0
	}
	return monoFrame(seg.pcm, st.stride, st.channels, off)
}

// missingIn 返回半开区间 [lo,hi) 内缺失的全部零基帧位置（升序）。
func (st *sampleStore) missingIn(lo, hi int) []int {
	var missing []int
	for pos := lo; pos < hi; {
		seg, _, ok := st.segmentAt(pos)
		if !ok {
			// 从当前缺失位置一直数到下一个存在的位置（或区间末尾）。
			next := pos + 1
			for next < hi && !st.hasFrame(next) {
				next++
			}
			for p := pos; p < next; p++ {
				missing = append(missing, p)
			}
			pos = next
			continue
		}
		// 段内从当前位置到段尾（或 hi）都完好。
		pos = min(seg.end(st.stride), hi)
	}
	return missing
}

// rangePCM 取出 [lo,hi) 的交织 PCM 字节（要求全部存在）。
func (st *sampleStore) rangePCM(lo, hi int) ([]byte, error) {
	if missing := st.missingIn(lo, hi); len(missing) > 0 {
		return nil, fmt.Errorf("区间 [%d,%d) 缺少样本帧，首个缺失位置 %d", lo, hi, missing[0])
	}
	out := make([]byte, 0, (hi-lo)*st.stride)
	for pos := lo; pos < hi; pos++ {
		b, ok := st.frameBytes(pos)
		if !ok {
			return nil, fmt.Errorf("区间 [%d,%d) 缺少样本帧 %d", lo, hi, pos)
		}
		out = append(out, b...)
	}
	return out, nil
}

// coalesceSegments 把任意来源的段（含单帧恢复段）排序、拼接、合并为
// 最大连续段；重叠处若原值不一致则报错，避免错批/冲突数据被静默混合。
func coalesceSegments(channels int, input []PCMSegment) ([]PCMSegment, error) {
	stride := 2 * channels
	type raw struct {
		start int
		pcm   []byte
	}
	raws := make([]raw, 0, len(input))
	for _, seg := range input {
		pcm, err := decodeBase64PCM(seg.PCM)
		if err != nil {
			return nil, err
		}
		if len(pcm)%stride != 0 {
			return nil, fmt.Errorf("段起点 %d 的 PCM 长度非法", seg.Start)
		}
		if len(pcm) == 0 {
			continue
		}
		raws = append(raws, raw{start: seg.Start, pcm: pcm})
	}
	sort.Slice(raws, func(i, j int) bool { return raws[i].start < raws[j].start })

	var merged []decodedSegment
	for _, r := range raws {
		n := len(r.pcm) / stride
		if len(merged) == 0 {
			merged = append(merged, decodedSegment{start: r.start, pcm: append([]byte(nil), r.pcm...), frames: n})
			continue
		}
		cur := &merged[len(merged)-1]
		curEnd := cur.end(stride)
		switch {
		case r.start > curEnd:
			// 之间有洞：新起一段（保留绝对位置）。
			merged = append(merged, decodedSegment{start: r.start, pcm: append([]byte(nil), r.pcm...), frames: n})
		case r.start == curEnd:
			// 首尾相邻：直接拼接。
			cur.pcm = append(cur.pcm, r.pcm...)
			cur.frames += n
		default:
			// r.start < curEnd：与当前段重叠（排序保证 r.start >= cur.start）。
			rEnd := r.start + n
			overlapEnd := min(curEnd, rEnd)
			overlapFrames := overlapEnd - r.start
			curByteOff := (r.start - cur.start) * stride
			if !bytes.Equal(cur.pcm[curByteOff:curByteOff+overlapFrames*stride],
				r.pcm[:overlapFrames*stride]) {
				return nil, fmt.Errorf("位置 %d 附近的重叠样本原值不一致，拒绝合并", r.start)
			}
			if rEnd > curEnd {
				// 新段延伸到当前段尾部之后：只追加不重叠的尾部。
				rest := r.pcm[overlapFrames*stride:]
				cur.pcm = append(cur.pcm, rest...)
				cur.frames += len(rest) / stride
			}
			// r 完全包含在当前段内（例如对已存在帧重复应用同批恢复件）：
			// 原值一致，忽略该重复段。
		}
	}
	out := make([]PCMSegment, 0, len(merged))
	for _, seg := range merged {
		out = append(out, PCMSegment{Start: seg.start, PCM: encodeBase64PCM(seg.pcm)})
	}
	return out, nil
}

// Normalized 返回经过校验、段已合并规范化的主件副本。
func (h *Handover) Normalized() (*Handover, error) {
	if h.Format != HandoverFormat {
		return nil, fmt.Errorf("不是 %s 主件", HandoverFormat)
	}
	if h.Version != HandoverVersion {
		return nil, fmt.Errorf("不支持的主件版本 %d", h.Version)
	}
	if h.Source.Channels < 1 || h.Source.Channels > 2 || h.Source.Bits != 16 {
		return nil, fmt.Errorf("主件只支持 1–2 声道 PCM16 原样本")
	}
	segs, err := coalesceSegments(h.Source.Channels, h.Segments)
	if err != nil {
		return nil, err
	}
	out := *h
	out.Segments = segs
	return &out, nil
}

// ParseHandover 解析并规范化主件 JSON。
func ParseHandover(data []byte) (*Handover, error) {
	var h Handover
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, fmt.Errorf("主件 JSON 无效: %w", err)
	}
	return h.Normalized()
}

// ParseRecovery 解析恢复件 JSON。
func ParseRecovery(data []byte) (*Recovery, error) {
	var r Recovery
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("恢复件 JSON 无效: %w", err)
	}
	if r.Format != RecoveryFormat || r.Version != RecoveryVersion {
		return nil, fmt.Errorf("不是受支持的 %s 恢复件", RecoveryFormat)
	}
	return &r, nil
}

// sourceIdentity 比较批次与源指纹。
func (h *Handover) sameBatch(r *Recovery) bool {
	return h.BatchID != "" && r.BatchID == h.BatchID &&
		r.Source.Rate == h.Source.Rate &&
		r.Source.Channels == h.Source.Channels &&
		r.Source.Bits == h.Source.Bits &&
		r.Source.Frames == h.Source.Frames &&
		r.Source.DataSHA256 == h.Source.DataSHA256
}

// ApplyRecovery 把同批恢复件的帧并入主件，返回更新后的主件与补入位置。
// 批次/内容不符返回包装了 ErrBatchMismatch 的错误，主件不被修改。
func ApplyRecovery(h *Handover, r *Recovery) (*Handover, *ApplyReport, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("恢复件为空")
	}
	if r.Format != RecoveryFormat || r.Version != RecoveryVersion {
		return nil, nil, fmt.Errorf("恢复件格式或版本不受支持")
	}
	if !h.sameBatch(r) {
		return nil, nil, fmt.Errorf("%w：批次号或源录音指纹不一致（主件批次 %q，恢复件批次 %q）",
			ErrBatchMismatch, h.BatchID, r.BatchID)
	}
	stride := 2 * h.Source.Channels
	existing := map[int]bool{}
	for _, f := range r.Frames {
		if f.Position < 0 || (h.Source.Frames > 0 && f.Position >= h.Source.Frames) {
			return nil, nil, fmt.Errorf("恢复帧位置 %d 超出源录音范围", f.Position)
		}
		pcm, err := decodeBase64PCM(f.PCM)
		if err != nil {
			return nil, nil, err
		}
		if len(pcm) != stride {
			return nil, nil, fmt.Errorf("恢复帧 %d 的字节数 %d 不等于 %d 声道×2", f.Position, len(pcm), h.Source.Channels)
		}
		existing[f.Position] = true
	}

	segs := append([]PCMSegment(nil), h.Segments...)
	applied := make([]int, 0, len(r.Frames))
	for _, f := range r.Frames {
		segs = append(segs, PCMSegment{Start: f.Position, PCM: f.PCM})
		applied = append(applied, f.Position)
	}
	sort.Ints(applied)
	merged, err := coalesceSegments(h.Source.Channels, segs)
	if err != nil {
		return nil, nil, err
	}
	out := *h
	out.Segments = merged
	return &out, &ApplyReport{Applied: applied, Merged: len(merged)}, nil
}

// RemovePositions 返回删掉指定零基源帧后的主件副本；其后样本保留原位置
// （通过带绝对起点的分段表达空洞，不做紧凑平移）。
func RemovePositions(h *Handover, positions ...int) (*Handover, error) {
	if len(positions) == 0 {
		out := *h
		return &out, nil
	}
	remove := make(map[int]bool, len(positions))
	for _, p := range positions {
		if p < 0 {
			return nil, fmt.Errorf("非法源帧位置 %d", p)
		}
		remove[p] = true
	}
	st, err := newSampleStore(h)
	if err != nil {
		return nil, err
	}
	var segs []PCMSegment
	for _, seg := range st.segs {
		stride := st.stride
		var buf bytes.Buffer
		runStart := -1
		flush := func(endFrame int) {
			if runStart < 0 {
				return
			}
			startPos := seg.start + runStart
			segs = append(segs, PCMSegment{Start: startPos, PCM: encodeBase64PCM(buf.Bytes())})
			buf.Reset()
			runStart = -1
		}
		for i := 0; i < seg.frames; i++ {
			pos := seg.start + i
			if remove[pos] {
				flush(i)
				continue
			}
			if runStart < 0 {
				runStart = i
			}
			buf.Write(seg.pcm[i*stride : (i+1)*stride])
		}
		flush(seg.frames)
	}
	out := *h
	out.Segments = segs
	return &out, nil
}

// windowRange 给出某窗在当前设置下的权威必需源帧区间。
func windowRange(h *Handover, w WindowSpec) (int, int) {
	hop := hopSamples(h.Settings.HopMS)
	at := w.FrameIndex * hop
	start := at * h.Source.Rate / analysisRate
	end := ((at+frameSize)*h.Source.Rate-1)/analysisRate + 1
	return start, end
}

// mergeRanges 合并重叠或相邻的半开区间，返回按起点排序的并集。
func mergeRanges(ranges []PlaySegment) []PlaySegment {
	if len(ranges) == 0 {
		return nil
	}
	sorted := append([]PlaySegment(nil), ranges...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	merged := []PlaySegment{sorted[0]}
	for _, r := range sorted[1:] {
		cur := &merged[len(merged)-1]
		if r.Start <= cur.End {
			if r.End > cur.End {
				cur.End = r.End
			}
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// ReviewHandover 只凭交接件重算所有窗并构建复听计划。设置或样本缺失时
// 标出受影响的窗，绝不使用任何外部旧结果。
func ReviewHandover(h *Handover) (*Review, error) {
	if h == nil {
		return nil, fmt.Errorf("主件为空")
	}
	st, err := newSampleStore(h)
	if err != nil {
		return nil, err
	}
	review := &Review{Format: HandoverFormat, BatchID: h.BatchID}

	req := h.Settings.toRequest()
	settingsErr := validate(req)
	review.SettingsOK = settingsErr == nil
	if settingsErr != nil {
		review.SettingsError = settingsErr.Error()
	}

	windows := append([]WindowSpec(nil), h.Windows...)
	sort.Slice(windows, func(i, j int) bool { return windows[i].FrameIndex < windows[j].FrameIndex })
	review.Windows = make([]WindowReview, 0, len(windows))

	var ranges []PlaySegment
	for _, w := range windows {
		wr := WindowReview{
			ID:         w.ID,
			FrameIndex: w.FrameIndex,
			Center:     w.Center,
			Start:      w.Start,
			End:        w.End,
			Missing:    []int{},
		}
		if !review.SettingsOK {
			wr.Status = WindowMissingSettings
			wr.Reason = "当次设置缺失或超出允许范围：" + review.SettingsError
			if w.Start > 0 || w.End > 0 {
				wr.Start, wr.End = w.Start, w.End
			}
			review.Windows = append(review.Windows, wr)
			if w.Start < w.End {
				ranges = append(ranges, PlaySegment{Start: w.Start, End: w.End})
			}
			continue
		}

		lo, hi := windowRange(h, w)
		wr.Start, wr.End = lo, hi
		wr.Center = frameCenterTime(w.FrameIndex, h.Settings.HopMS)
		missing := st.missingIn(lo, hi)
		if missing == nil {
			missing = []int{}
		}
		wr.Missing = missing
		ranges = append(ranges, PlaySegment{Start: lo, End: hi})
		if len(missing) > 0 {
			wr.Status = WindowMissingSamples
			wr.Reason = fmt.Sprintf("缺少 %d 个必需源采样帧，首个缺失位置 %d", len(missing), missing[0])
			review.Windows = append(review.Windows, wr)
			continue
		}

		at := w.FrameIndex * hopSamples(h.Settings.HopMS)
		window8k := resampleWindowAt(st.monoAt, h.Source.Rate, at, frameSize)
		frame := analyzeWindow(window8k, at, req)
		wr.Status = WindowReady
		wr.Result = &frame
		review.ReadyCount++
		review.Windows = append(review.Windows, wr)
	}

	plan := buildPlan(st, ranges)
	review.Plan = plan
	return review, nil
}

// buildPlan 由所选范围并集与样本存储算出连续复听段、完好运行段与断点。
func buildPlan(st *sampleStore, ranges []PlaySegment) PlayPlan {
	segments := mergeRanges(ranges)
	plan := PlayPlan{Segments: segments}
	if len(segments) == 0 {
		plan.Missing = []int{}
		plan.Runs = []PlayRun{}
		return plan
	}
	plan.EarliestStart = segments[0].Start
	plan.LatestEnd = segments[len(segments)-1].End

	missing := []int{}
	runs := []PlayRun{}
	for _, seg := range segments {
		missing = append(missing, st.missingIn(seg.Start, seg.End)...)
		// 完好运行段 = 区间减去缺失点后的连续补集。
		cursor := seg.Start
		for _, pos := range st.missingIn(seg.Start, seg.End) {
			if pos > cursor {
				runs = append(runs, PlayRun{Start: cursor, End: pos})
			}
			cursor = pos + 1
		}
		if cursor < seg.End {
			runs = append(runs, PlayRun{Start: cursor, End: seg.End})
		}
	}
	sort.Ints(missing)
	if missing == nil {
		missing = []int{}
	}
	plan.Missing = missing
	plan.Runs = runs
	if len(missing) > 0 {
		bp := missing[0]
		plan.Breakpoint = &bp
	}
	return plan
}

// AuditionWAV 导出某个已就绪窗的原采样率/原声道 WAV（恰好覆盖该窗
// 必需源区间），供单独点听与核对使用。
func AuditionWAV(h *Handover, frameIndex int) ([]byte, *WindowReview, error) {
	review, err := ReviewHandover(h)
	if err != nil {
		return nil, nil, err
	}
	for i := range review.Windows {
		w := &review.Windows[i]
		if w.FrameIndex != frameIndex {
			continue
		}
		if w.Status != WindowReady {
			return nil, w, fmt.Errorf("窗 %d 证据不完整：%s", frameIndex, w.Reason)
		}
		st, err := newSampleStore(h)
		if err != nil {
			return nil, w, err
		}
		pcm, err := st.rangePCM(w.Start, w.End)
		if err != nil {
			return nil, w, err
		}
		return wavePCM(h.Source.Channels, h.Source.Rate, pcm), w, nil
	}
	return nil, nil, fmt.Errorf("主件中没有第 %d 帧对应的所选窗", frameIndex)
}
