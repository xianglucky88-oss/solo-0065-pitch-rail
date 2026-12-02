package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"
)

// 实时练习会话的帧状态：
// pending   该分析窗口所需的设备样点尚未收齐，音高待定；
// confirmed 窗口样点全部实采到，已给出确定结论（有声或真实静音）；
// silent    confirmed 的一种：样点齐全但没有可信音高（实际录到的静音）；
// gap       窗口与已确认的失采区间相交，永远不会有实采原声。
const (
	statusPending   = "pending"
	statusConfirmed = "confirmed"
	statusSilent    = "silent"
	statusGap       = "gap"
)

const maxLiveSeconds = 12
const maxLiveSessions = 64

// LiveFrame 是实时画面上的一个固定网格位置。Index 即分析域（8 kHz）的
// 窗口序号，与离线管线逐帧一一对应；终态一旦写入就不再改变，不会重复或挪动。
type LiveFrame struct {
	Index      int      `json:"index"`
	Time       float64  `json:"time"`
	Status     string   `json:"status"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	DevStart   int      `json:"devStart"` // 窗口依赖的首个设备样点
	DevEnd     int      `json:"devEnd"`   // 窗口依赖的末个设备样点（不含）
}

// LiveGap 是明确标出的丢失源帧范围，按设备采样点计量。
type LiveGap struct {
	Start int     `json:"start"`
	End   int     `json:"end"`
	Begin float64 `json:"begin"`
	Final float64 `json:"final"`
}

// Snapshot 是某一时刻会话的完整画面。
type Snapshot struct {
	ID              string      `json:"id"`
	Rate            int         `json:"rate"`
	ReceivedEnd     int         `json:"receivedEnd"`
	Extent          int         `json:"extent"`
	LatestLatencyMS float64     `json:"latestLatencyMs"`
	Frames          []LiveFrame `json:"frames"`
	Gaps            []LiveGap   `json:"gaps"`
	Notes           []Note      `json:"notes"`
	Finished        bool        `json:"finished"`
}

// NoteRevision 记录最终音符相对练习中预览音符的边界修订。
type NoteRevision struct {
	Index        int      `json:"index"`
	Label        string   `json:"label"`
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	PreviewStart *float64 `json:"previewStart"`
	PreviewEnd   *float64 `json:"previewEnd"`
	StartChanged bool     `json:"startChanged"`
	EndChanged   bool     `json:"endChanged"`
	NewNote      bool     `json:"newNote"`
}

// LiveFinal 是停录后的最终结论：实际采到的声音拼成的 WAV、同一管线的
// 逐帧/音符结果、缺声区间和边界修订记录。
type LiveFinal struct {
	ID             string         `json:"id"`
	Rate           int            `json:"rate"`
	WAV            string         `json:"wav"`
	Frames         []Frame        `json:"frames"`
	Notes          []Note         `json:"notes"`
	CSV            []byte         `json:"csv"`
	FrameStates    []LiveFrame    `json:"frameStates"`
	Gaps           []LiveGap      `json:"gaps"`
	Revisions      []NoteRevision `json:"revisions"`
	DroppedPreview []Note         `json:"droppedPreviewNotes"`
	ReceivedEnd    int            `json:"receivedEnd"`
	Extent         int            `json:"extent"`
}

type sampleRange struct{ Start, End int }

type liveSession struct {
	id   string
	cfg  request
	rate int
	hopA int // 分析域帧移（8 kHz 样点）

	mu        sync.Mutex
	pcm       []int16 // 长度等于已见到的最大样点位，失采/未到位置保持零
	covered   []bool
	gaps      []sampleRange
	cached    map[int]LiveFrame // 终态缓存：确认后不可变
	finished  bool
	createdAt time.Time
}

// LiveHub 管理全部实时会话。会话之间只通过随机 ID 寻址，不共享任何录音数据。
type LiveHub struct {
	mu       sync.Mutex
	sessions map[string]*liveSession
}

var defaultHub = &LiveHub{sessions: map[string]*liveSession{}}

func newSessionID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw)
}

func validateLive(cfg request, rate int) error {
	if rate < 8000 || rate > 48000 {
		return fmt.Errorf("话筒采样率须在 8–48 kHz 之间")
	}
	return validate(cfg)
}

// Start 开启一次全新的话筒练习。
func (h *LiveHub) Start(cfg request, rate int) (string, error) {
	if err := validateLive(cfg, rate); err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sessions) >= maxLiveSessions {
		h.sweep()
		if len(h.sessions) >= maxLiveSessions {
			return "", fmt.Errorf("并发练习会话已达上限，请稍后再试")
		}
	}
	id := newSessionID()
	for _, exists := h.sessions[id]; exists; {
		id = newSessionID()
	}
	h.sessions[id] = &liveSession{
		id:        id,
		cfg:       cfg,
		rate:      rate,
		hopA:      analysisRate * cfg.HopMS / 1000,
		cached:    map[int]LiveFrame{},
		createdAt: time.Now(),
	}
	return id, nil
}

func (h *LiveHub) sweep() {
	cutoff := time.Now().Add(-time.Hour)
	for id, s := range h.sessions {
		s.mu.Lock()
		done := s.finished && s.createdAt.Before(cutoff)
		s.mu.Unlock()
		if done {
			delete(h.sessions, id)
		}
	}
}

func (h *LiveHub) get(id string) (*liveSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	if !ok {
		return nil, fmt.Errorf("练习会话不存在或已重置")
	}
	return s, nil
}

func (s *liveSession) maxSamples() int { return maxLiveSeconds * s.rate }

// Chunk 写入一段按设备样点编号的实采 PCM。迟到批允许乱序到达，但不得覆盖
// 已写入的样点，也不得写入已确认失采的区间。
func (s *liveSession) Chunk(first int, samples []int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return fmt.Errorf("练习已结束，不再接收音频")
	}
	n := len(samples)
	if first < 0 || n == 0 {
		return fmt.Errorf("分片起点或长度无效")
	}
	end := first + n
	if end > s.maxSamples() {
		return fmt.Errorf("录音超过 %d 秒上限", maxLiveSeconds)
	}
	for i := first; i < end; i++ {
		if i < len(s.covered) && s.covered[i] {
			return fmt.Errorf("样点 %d 已采集，重复分片被拒绝", i)
		}
	}
	for _, g := range s.gaps {
		if first < g.End && end > g.Start {
			return fmt.Errorf("分片与已确认的失采区间 %d–%d 冲突", g.Start, g.End)
		}
	}
	if end > len(s.pcm) {
		pcm := make([]int16, end)
		copy(pcm, s.pcm)
		s.pcm = pcm
		covered := make([]bool, end)
		copy(covered, s.covered)
		s.covered = covered
	}
	copy(s.pcm[first:end], samples)
	for i := first; i < end; i++ {
		s.covered[i] = true
	}
	return nil
}

// MarkLoss 明确声明某段设备源帧丢失。失采位置不得与实采样点或既有失采重叠。
func (s *liveSession) MarkLoss(ranges []sampleRange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return fmt.Errorf("练习已结束，不能再标记失采")
	}
	if len(ranges) == 0 {
		return fmt.Errorf("失采区间为空")
	}
	for _, r := range ranges {
		if r.Start < 0 || r.End <= r.Start || r.End > s.maxSamples() {
			return fmt.Errorf("失采区间 %d–%d 越界", r.Start, r.End)
		}
		for i := r.Start; i < r.End; i++ {
			if i < len(s.covered) && s.covered[i] {
				return fmt.Errorf("样点 %d 已实采，不能标记为失采", i)
			}
		}
		for _, g := range s.gaps {
			if r.Start < g.End && r.End > g.Start {
				return fmt.Errorf("失采区间 %d–%d 与既有失采重叠", r.Start, r.End)
			}
		}
	}
	s.gaps = append(s.gaps, ranges...)
	sort.Slice(s.gaps, func(i, j int) bool { return s.gaps[i].Start < s.gaps[j].Start })
	return nil
}

func (s *liveSession) contiguousTip() int {
	tip := 0
	for tip < len(s.covered) && s.covered[tip] {
		tip++
	}
	return tip
}

func (s *liveSession) intersectsGap(start, end int) bool {
	for _, g := range s.gaps {
		if start < g.End && end > g.Start {
			return true
		}
	}
	return false
}

// frameDeviceRange 返回分析域第 i 个窗口依赖的设备样点区间 [start,end)。
// 分析域窗口为 [i*hopA, i*hopA+frameSize)，经有理整数映射到设备域，
// 与全局 resample 对同一切片读取的设备样点完全一致。
func (s *liveSession) frameDeviceRange(i int) (int, int) {
	a0 := i * s.hopA
	a1 := a0 + frameSize
	start := a0 * s.rate / analysisRate
	end := ((a1-1)*s.rate + analysisRate) / analysisRate // ceil(a1*rate/8000)
	return start, end
}

// analyzeFrame 只针对一个完整实采窗口做分析。先在设备域切片上重采样回
// 8 kHz——该重采样每个输出只依赖同一块内的输入，因此与“整段录音重采样后
// 取同一切片”逐点相等，实时结论与停录后的离线结论逐帧相同，迟到数据也
// 不会改变任何已确认帧。
func (s *liveSession) analyzeFrame(start, end int) (float64, float64) {
	segment := make([]float64, end-start)
	for i := start; i < end; i++ {
		segment[i-start] = float64(s.pcm[i]) / 32768
	}
	rebased := resample(segment, s.rate)
	return estimate(rebased, s.cfg)
}

// Snapshot 组装当前画面。终态帧从缓存读取，保证不重复、不挪动、不改变。
func (s *liveSession) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	extent := len(s.covered)
	receivedEnd := 0
	for i, ok := range s.covered {
		if ok {
			receivedEnd = i + 1 // 实际收到的原声末端（最高已采样点的下一位）
		}
	}
	hopSec := float64(s.cfg.HopMS) / 1000

	// 只枚举完整窗口：与离线 windowStarts 的 i+frameSize<=count 同规则，
	// 保证实时帧索引与最终离线逐帧索引一一对应，尾部不完整窗口不挂待定。
	count := (extent*analysisRate/s.rate-frameSize)/s.hopA + 1
	if count < 0 {
		count = 0
	}
	frames := make([]LiveFrame, 0, count)
	placeholder := make([]Frame, 0, count)
	var latest *LiveFrame
	for i := 0; i < count; i++ {
		start, end := s.frameDeviceRange(i)
		if end > extent {
			break // 与离线 windowStarts 的 i+frameSize<=count 同规则
		}
		time := float64(i*s.hopA+frameSize/2) / analysisRate
		frame := LiveFrame{Index: i, Time: time, Status: statusPending, DevStart: start, DevEnd: end}
		if terminal, ok := s.cached[i]; ok {
			frame = terminal
		} else if s.intersectsGap(start, end) {
			frame.Status = statusGap
			s.cached[i] = frame
		} else {
			allCovered := true
			for k := start; k < end; k++ {
				if !s.covered[k] {
					allCovered = false
					break
				}
			}
			if allCovered {
				hz, confidence := s.analyzeFrame(start, end)
				frame.Confidence = confidence
				if hz > 0 {
					m, c := tuning(hz, s.cfg.A4)
					frame.Status = statusConfirmed
					frame.Hz = &hz
					frame.MIDINote = &m
					frame.Cents = &c
				} else {
					// 样点齐全但无可信音高：实际录到的静音，与缺声区分。
					frame.Status = statusSilent
				}
				s.cached[i] = frame
			}
		}
		frames = append(frames, frame)
		ph := Frame{Time: time, Confidence: frame.Confidence}
		if frame.Hz != nil {
			ph.Hz = frame.Hz
			ph.MIDINote = frame.MIDINote
			ph.Cents = frame.Cents
			copy := frame
			latest = &copy
		}
		placeholder = append(placeholder, ph)
	}

	latency := 0.0
	if latest != nil {
		// 相对实际收到的原声末端，保证有缺口时也不会出现负滞后。
		latency = (float64(receivedEnd)/float64(s.rate) - latest.Time) * 1000
	}
	return Snapshot{
		ID:              s.id,
		Rate:            s.rate,
		ReceivedEnd:     receivedEnd,
		Extent:          extent,
		LatestLatencyMS: latency,
		Frames:          frames,
		Gaps:            s.gapView(),
		Notes:           intervals(placeholder, hopSec),
		Finished:        s.finished,
	}
}

func (s *liveSession) gapView() []LiveGap {
	out := make([]LiveGap, 0, len(s.gaps))
	for _, g := range s.gaps {
		out = append(out, LiveGap{
			Start: g.Start,
			End:   g.End,
			Begin: float64(g.Start) / float64(s.rate),
			Final: float64(g.End) / float64(s.rate),
		})
	}
	return out
}

// Finish 停录：把未声明但始终未到的洞补记为失采，用实际采到的声音拼出最终
// WAV（失采段为静音占位并单独列出），再走与离线入口完全相同的分析管线。
func (s *liveSession) Finish() (*LiveFinal, error) {
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return nil, fmt.Errorf("练习已经结束")
	}
	extent := len(s.covered)
	if extent == 0 {
		s.mu.Unlock()
		return nil, fmt.Errorf("没有采到任何声音")
	}
	// 找出所有实采空洞；已声明失采与迟到批始终未补的洞在这里统一收口。
	for start := 0; start < extent; {
		if s.covered[start] {
			start++
			continue
		}
		end := start + 1
		for end < extent && !s.covered[end] {
			end++
		}
		hole := sampleRange{start, end}
		known := false
		for _, g := range s.gaps {
			if hole.Start < g.End && hole.End > g.Start {
				known = true
				break
			}
		}
		if !known {
			s.gaps = append(s.gaps, hole)
		}
		start = end
	}
	sort.Slice(s.gaps, func(i, j int) bool { return s.gaps[i].Start < s.gaps[j].Start })

	preview := s.buildPreviewNotesLocked()
	tip := s.contiguousTip()
	pcm := append([]int16(nil), s.pcm[:extent]...)
	gapView := s.gapView()
	cfg := s.cfg
	rate := s.rate
	gaps := append([]sampleRange(nil), s.gaps...)
	s.finished = true
	s.mu.Unlock()

	cfg.WAV = wave(pcm, rate)
	res, err := run(cfg)
	if err != nil {
		return nil, err
	}

	// 最终逐帧状态与离线帧按同一网格索引对齐。
	states := make([]LiveFrame, 0, len(res.Frames))
	gapIndex := map[int]bool{}
	for i, f := range res.Frames {
		start, end := frameDeviceRangeStatic(rate, cfg.HopMS, i)
		state := statusConfirmed
		for _, g := range gaps {
			if start < g.End && end > g.Start {
				state = statusGap
				gapIndex[i] = true
				break
			}
		}
		lf := LiveFrame{
			Index: i, Time: f.Time, Status: state,
			Hz: f.Hz, MIDINote: f.MIDINote, Cents: f.Cents, Confidence: f.Confidence,
			DevStart: start, DevEnd: end,
		}
		if state == statusConfirmed && f.Hz == nil {
			lf.Status = statusSilent
		}
		states = append(states, lf)
	}
	// 缺口感知分段：缺口两侧同名音强制分开；无缺口时与离线分段完全相同。
	hopSec := float64(cfg.HopMS) / 1000
	finalNotes := intervalsGapped(res.Frames, hopSec, gapIndex)

	revisions, dropped := reviseNotes(preview, finalNotes)
	return &LiveFinal{
		ID:             s.id,
		Rate:           rate,
		WAV:            encodeBase64(cfg.WAV),
		Frames:         res.Frames,
		Notes:          finalNotes,
		CSV:            res.CSV,
		FrameStates:    states,
		Gaps:           gapView,
		Revisions:      revisions,
		DroppedPreview: dropped,
		ReceivedEnd:    tip,
		Extent:         extent,
	}, nil
}

func frameDeviceRangeStatic(rate, hopMS, i int) (int, int) {
	hopA := analysisRate * hopMS / 1000
	a0 := i * hopA
	a1 := a0 + frameSize
	start := a0 * rate / analysisRate
	end := ((a1-1)*rate + analysisRate) / analysisRate
	return start, end
}

func (s *liveSession) buildPreviewNotesLocked() []Note {
	extent := len(s.covered)
	count := (extent*analysisRate/s.rate-frameSize)/s.hopA + 1
	if count < 0 {
		count = 0
	}
	placeholder := make([]Frame, 0, count)
	for i := 0; i < count; i++ {
		time := float64(i*s.hopA+frameSize/2) / analysisRate
		ph := Frame{Time: time}
		if f, ok := s.cached[i]; ok && f.Hz != nil {
			ph.Hz = f.Hz
			ph.MIDINote = f.MIDINote
			ph.Cents = f.Cents
			ph.Confidence = f.Confidence
		}
		placeholder = append(placeholder, ph)
	}
	return intervals(placeholder, float64(s.cfg.HopMS)/1000)
}

// reviseNotes 按顺序对齐练习中的预览音符与最终音符，标出起止边界的修订。
func reviseNotes(preview, final []Note) ([]NoteRevision, []Note) {
	revisions := []NoteRevision{}
	dropped := []Note{}
	limit := len(preview)
	if len(final) > limit {
		limit = len(final)
	}
	for i := 0; i < limit; i++ {
		if i >= len(final) {
			dropped = append(dropped, preview[i])
			continue
		}
		fn := final[i]
		rev := NoteRevision{Index: i, Label: fn.Label, Start: fn.Start, End: fn.End, NewNote: true}
		if i < len(preview) && preview[i].Label == fn.Label {
			pn := preview[i]
			rev.NewNote = false
			rev.PreviewStart = &pn.Start
			rev.PreviewEnd = &pn.End
			rev.StartChanged = pn.Start != fn.Start
			rev.EndChanged = pn.End != fn.End
		}
		revisions = append(revisions, rev)
	}
	if len(preview) > len(final) {
		dropped = append(dropped, preview[len(final):]...)
	}
	return revisions, dropped
}
