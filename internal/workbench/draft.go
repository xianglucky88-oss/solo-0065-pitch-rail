package workbench

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

func newID(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixNano(), hex.EncodeToString(b))
}

// hashBase 对“同一份初始估计”的关键内容取指纹，保证两份离线稿确实源自
// 同一组参数、逐帧估计与初始音符，而不只是同名文件。
func hashBase(p Params, frames []Frame, notes []Note) string {
	payload := struct {
		Params    Params  `json:"params"`
		Frames    []Frame `json:"frames"`
		BaseNotes []Note  `json:"baseNotes"`
	}{Params: p, Frames: frames, BaseNotes: notes}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return "base:" + hex.EncodeToString(sum[:])
}

// normalizeDraft 校验并刷新一份稿件：重算每个核准区间的音分（以稿件内嵌的
// 初始估计帧为准），补齐格式与基础哈希。
func normalizeDraft(d Draft) (Draft, error) {
	if d.Format == "" {
		d.Format = DraftFormat
	}
	if d.Format != DraftFormat {
		return d, fmt.Errorf("不是核准稿格式（format=%q）", d.Format)
	}
	if d.Version == 0 {
		d.Version = DraftVersion
	}
	if len(d.Frames) == 0 || len(d.BaseNotes) == 0 {
		return d, fmt.Errorf("核准稿缺少内嵌的初始估计（frames/baseNotes）")
	}
	if d.Source.Fingerprint == "" {
		return d, fmt.Errorf("核准稿缺少源录音指纹")
	}
	inputs := make([]SegmentInput, 0, len(d.Segments))
	for _, s := range d.Segments {
		inputs = append(inputs, SegmentInput{
			ID: s.ID, Label: s.Label, Start: s.Start, End: s.End,
			Origin: s.Origin, Kind: s.Kind,
		})
	}
	enriched, err := enrichSegments(inputs, d.Frames, d.Params, d.Source.Duration)
	if err != nil {
		return d, err
	}
	for i := range enriched {
		enriched[i].Teacher = d.Teacher
		if enriched[i].Kind == "" {
			enriched[i].Kind = "estimate"
		}
	}
	d.Segments = enriched
	d.BaseHash = hashBase(d.Params, d.Frames, d.BaseNotes)
	return d, nil
}

// buildDraft 由请求构造一份规范化的离线核准稿。
func buildDraft(req DraftRequest) (Draft, error) {
	if req.Pack == nil {
		return Draft{}, fmt.Errorf("缺少初始估计包 pack")
	}
	pack := *req.Pack
	if len(pack.Frames) == 0 || len(pack.BaseNotes) == 0 {
		return Draft{}, fmt.Errorf("初始估计包缺少 frames 或 baseNotes")
	}
	source := pack.Source
	if len(req.WAV) > 0 {
		info, err := sourceInfoFromWAV(req.WAV, req.Name)
		if err != nil {
			return Draft{}, err
		}
		if source.Fingerprint != "" && source.Fingerprint != info.Fingerprint {
			return Draft{}, &sourceMismatchError{Expected: source.Fingerprint, Actual: info.Fingerprint}
		}
		source = info
	}
	if source.Fingerprint == "" {
		return Draft{}, fmt.Errorf("无法确定源录音指纹：请随稿件提交 WAV 或由 /api/run 返回的 source")
	}
	teacher := req.Teacher
	if teacher == "" {
		teacher = "未署名老师"
	}
	enriched, err := enrichSegments(req.Segments, pack.Frames, pack.Params, source.Duration)
	if err != nil {
		return Draft{}, err
	}
	for i := range enriched {
		enriched[i].Teacher = teacher
		if enriched[i].Kind == "" {
			enriched[i].Kind = "estimate"
		}
	}
	d := Draft{
		Format:    DraftFormat,
		Version:   DraftVersion,
		DraftID:   newID("draft"),
		Teacher:   teacher,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Source:    source,
		Params:    pack.Params,
		Frames:    pack.Frames,
		BaseNotes: pack.BaseNotes,
		Ops:       req.Ops,
		Segments:  enriched,
	}
	d.BaseHash = hashBase(d.Params, d.Frames, d.BaseNotes)
	return d, nil
}

type sourceMismatchError struct {
	Expected string
	Actual   string
	Name     string
}

func (e *sourceMismatchError) Error() string {
	return fmt.Sprintf("源录音样点不一致：旧稿绑定指纹 %s，当前文件指纹 %s；即使文件名相同也不能套用旧稿", e.Expected, e.Actual)
}

type baseMismatchError struct{ Detail string }

func (e *baseMismatchError) Error() string {
	return "两份离线稿不是从同一份初始估计生成：" + e.Detail
}
