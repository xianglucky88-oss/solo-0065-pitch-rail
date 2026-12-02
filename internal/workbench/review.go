package workbench

// 核准稿（离线交接文档）的数据模型。
//
// 两位老师从“同一份初始估计”出发：Draft 内嵌初始分析参数、逐帧估计与
// 初始连续音符，并用 Source.Fingerprint 绑定具体源录音样点。老师的每一次
// 拆分 / 移动边界 / 订正音名都落在 Segments（最终核准区间）与 Ops（操作
// 留痕）里；合并两份离线稿时由 mergeDrafts 做三方对账与冲突裁决。

const (
	DraftFormat      = "pitch-rail-approval-draft"
	MergeFormat      = "pitch-rail-merge-result"
	DraftVersion     = 1
	ConflictLabel    = "label"
	ConflictBoundary = "boundary"
	ConflictBoth     = "both"
)

// Params 是产生初始估计的分析参数（与 request 的数值字段对应）。
type Params struct {
	A4        float64 `json:"a4"`
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Threshold float64 `json:"threshold"`
	HopMS     int     `json:"hopMs"`
}

func paramsOf(r request) Params {
	return Params{A4: r.A4, Low: r.Low, High: r.High, Threshold: r.Threshold, HopMS: r.HopMS}
}

func (p Params) equals(o Params) bool {
	return p.A4 == o.A4 && p.Low == o.Low && p.High == o.High &&
		p.Threshold == o.Threshold && p.HopMS == o.HopMS
}

// BasePack 是两位老师共享的那份初始估计。
type BasePack struct {
	Source    SourceInfo `json:"source"`
	Params    Params     `json:"params"`
	Frames    []Frame    `json:"frames"`
	BaseNotes []Note     `json:"baseNotes"`
}

// TimeRange 是原声时间范围（秒）。
type TimeRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

func (r TimeRange) length() float64 { return r.End - r.Start }
func (r TimeRange) overlaps(o TimeRange) bool {
	return r.Start < o.End-epsTime && o.Start < r.End-epsTime
}
func (r TimeRange) intersection(o TimeRange) TimeRange {
	s := maxFloat(r.Start, o.Start)
	e := minFloat(r.End, o.End)
	if e <= s {
		return TimeRange{}
	}
	return TimeRange{Start: s, End: e}
}

const epsTime = 1e-6

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// SegmentInput 是老师提交的一个核准区间（音名 + 实际范围）。
type SegmentInput struct {
	ID     string  `json:"id,omitempty"`
	Label  string  `json:"label"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Origin int     `json:"origin,omitempty"` // 对应 BaseNotes 的下标，-1/0 起按实际
	Kind   string  `json:"kind,omitempty"`   // estimate|split|move|rename|resolved
}

// ApprovedSegment 是服务端核算后的核准区间：核准音分由“正确目标音高 +
// 最终归属的有效估计帧”计算；没有有效帧时 Cents 为 nil（JSON null，留空）。
type ApprovedSegment struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	MIDI      int      `json:"midi"`
	Start     float64  `json:"start"`
	End       float64  `json:"end"`
	Cents     *float64 `json:"cents"`
	Frames    int      `json:"frames"`    // 归属且有有效音高估计的帧数
	AllFrames int      `json:"allFrames"` // 落入区间的全部帧数（含无音高帧）
	Origin    int      `json:"origin,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Teacher   string   `json:"teacher,omitempty"`
	Status    string   `json:"status,omitempty"` // ok|resolved
}

// EditOp 是一次编辑操作的留痕，便于交接时回溯老师做了什么。
type EditOp struct {
	ID         string     `json:"id,omitempty"`
	Kind       string     `json:"kind"` // split|move|rename
	TargetID   string     `json:"targetId,omitempty"`
	TargetBase int        `json:"targetBase,omitempty"`
	From       string     `json:"from,omitempty"`
	At         float64    `json:"at,omitempty"`
	Edge       string     `json:"edge,omitempty"` // start|end（move）
	To         float64    `json:"to,omitempty"`
	Label      string     `json:"label,omitempty"`
	LeftLabel  string     `json:"leftLabel,omitempty"`
	RightLabel string     `json:"rightLabel,omitempty"`
	Range      *TimeRange `json:"range,omitempty"`
}

// Draft 是一位老师产出的离线核准稿（可另存为 JSON 交接）。
type Draft struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	DraftID   string            `json:"draftId"`
	Teacher   string            `json:"teacher"`
	CreatedAt string            `json:"createdAt,omitempty"`
	Source    SourceInfo        `json:"source"`
	Params    Params            `json:"params"`
	Frames    []Frame           `json:"frames"`
	BaseNotes []Note            `json:"baseNotes"`
	BaseHash  string            `json:"baseHash,omitempty"`
	Ops       []EditOp          `json:"ops,omitempty"`
	Segments  []ApprovedSegment `json:"segments"`
}

// DraftRequest 是 POST /api/review/draft 的请求体。
type DraftRequest struct {
	Teacher  string         `json:"teacher"`
	Name     string         `json:"name,omitempty"`
	Pack     *BasePack      `json:"pack,omitempty"`
	WAV      []byte         `json:"wav,omitempty"` // 可选：用于重新校验/补全源信息
	Ops      []EditOp       `json:"ops,omitempty"`
	Segments []SegmentInput `json:"segments"`
}

// FingerprintRequest 用于前端校验当前载入的源文件与稿件是否同源。
type FingerprintRequest struct {
	WAV  []byte `json:"wav"`
	Name string `json:"name,omitempty"`
}

// EnrichRequest 只要求对一组区间重算核准音分（编辑过程中实时回查）。
type EnrichRequest struct {
	Params   Params         `json:"params"`
	Frames   []Frame        `json:"frames"`
	Duration float64        `json:"duration,omitempty"`
	Segments []SegmentInput `json:"segments"`
}

// Resolution 是接手人对一个冲突段做出的选择。
type Resolution struct {
	ConflictID string  `json:"conflictId"`
	Choice     string  `json:"choice"` // a|b|custom
	Label      string  `json:"label,omitempty"`
	Start      float64 `json:"start,omitempty"`
	End        float64 `json:"end,omitempty"`
}

// MergeRequest 合并两份离线稿。
type MergeRequest struct {
	WAV         []byte       `json:"wav,omitempty"` // 带上源文件时逐样点校验指纹
	SourceName  string       `json:"sourceName,omitempty"`
	Drafts      []Draft      `json:"drafts"`
	Resolutions []Resolution `json:"resolutions,omitempty"`
}

// ConflictOption 是冲突中一方给出的段值。
type ConflictOption struct {
	Choice  string          `json:"choice"` // a|b
	DraftID string          `json:"draftId"`
	Teacher string          `json:"teacher"`
	Range   TimeRange       `json:"range"`
	Label   string          `json:"label"`
	MIDI    int             `json:"midi"`
	Segment ApprovedSegment `json:"segment"`
}

// Conflict 描述两份稿子互相排斥的同一段原声范围。
type Conflict struct {
	ID      string           `json:"id"`
	Kind    string           `json:"kind"` // label|boundary|both
	Range   TimeRange        `json:"range"`
	Message string           `json:"message"`
	Options []ConflictOption `json:"options"`
}

// MergeResult 是合并 / 裁决结果。
type MergeResult struct {
	Format    string            `json:"format"`
	Source    SourceInfo        `json:"source"`
	Params    Params            `json:"params"`
	BaseNotes []Note            `json:"baseNotes"`
	Frames    []Frame           `json:"frames"`
	Accepted  []ApprovedSegment `json:"accepted"`  // 已成立的核准区间（含已裁决段）
	Conflicts []Conflict        `json:"conflicts"` // 仍待人选定的冲突
	Resolved  []ApprovedSegment `json:"resolved"`  // 本次由裁决形成的段
	Ready     bool              `json:"ready"`     // 没有未决冲突
	Notices   []string          `json:"notices,omitempty"`
}
