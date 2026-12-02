package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// Selection 是老师在音高台上选中的一个窗。可用分析帧序号或中心秒数
// 指定；中心秒数会吸附到当次帧间隔对应的帧中心网格。
type Selection struct {
	ID         string  `json:"id,omitempty"`
	Center     float64 `json:"center,omitempty"`
	FrameIndex *int    `json:"frameIndex,omitempty"`
	Label      string  `json:"label,omitempty"`
}

// BuildRequest 是“生成主件”请求：源 WAV + 当次设置 + 选窗。
type BuildRequest struct {
	WAV        []byte      `json:"wav"`
	A4         float64     `json:"a4"`
	Low        float64     `json:"low"`
	High       float64     `json:"high"`
	Threshold  float64     `json:"threshold"`
	HopMS      int         `json:"hopMs"`
	BatchID    string      `json:"batchId,omitempty"`
	Selections []Selection `json:"selections"`
}

func (b BuildRequest) settings() Settings {
	return Settings{A4: b.A4, Low: b.Low, High: b.High, Threshold: b.Threshold, HopMS: b.HopMS}
}

// WindowBaseline 是发件方用整份源录音对所选窗实算的参照值；它只用于
// 生成时核对与测试比对，不会写入主件（接手方必须自行重算）。
type WindowBaseline struct {
	Spec   WindowSpec `json:"spec"`
	Result Frame      `json:"result"`
}

// BuildResponse 是主件生成结果。
type BuildResponse struct {
	Handover *Handover        `json:"handover"`
	Windows  []WindowBaseline `json:"windows"`
}

// RecoveryRequest 是“另存恢复件”请求：从源 WAV 中按零基位置抽取帧。
type RecoveryRequest struct {
	WAV       []byte `json:"wav"`
	BatchID   string `json:"batchId"`
	Positions []int  `json:"positions"`
}

func newBatchID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("batch-%d", time.Now().UnixNano())
	}
	return "batch-" + hex.EncodeToString(b[:])
}

// parseSourceWAV 解析并校验源 WAV，返回格式、data 块与零基帧数。
func parseSourceWAV(wav []byte) (waveFormat, []byte, int, error) {
	c, err := chunks(wav)
	if err != nil {
		return waveFormat{}, nil, 0, err
	}
	f, err := format(c)
	if err != nil {
		return waveFormat{}, nil, 0, err
	}
	stride := 2 * f.channels
	frames := len(c.data) / stride
	return f, c.data, frames, nil
}

// resolveSelections 把选择描述解析为带权威区间的 WindowSpec（按帧序）。
func resolveSelections(f waveFormat, frameCount int, s Settings, selections []Selection) ([]WindowSpec, error) {
	req := s.toRequest()
	if err := validate(req); err != nil {
		return nil, err
	}
	if len(selections) == 0 {
		return nil, fmt.Errorf("请至少选择一个窗")
	}
	hop := hopSamples(s.HopMS)
	seen := map[int]bool{}
	specs := make([]WindowSpec, 0, len(selections))
	for i, sel := range selections {
		fi := -1
		switch {
		case sel.FrameIndex != nil:
			fi = *sel.FrameIndex
		case sel.Center > 0:
			fi = resolveFrameIndex(sel.Center, s.HopMS)
		default:
			return nil, fmt.Errorf("第 %d 个选窗缺少中心时间或帧序号", i+1)
		}
		if fi < 0 {
			return nil, fmt.Errorf("第 %d 个选窗帧序号非法: %d", i+1, fi)
		}
		// 与 windowStarts 的可分析条件一致：窗口必须完整落在重采样长度内。
		resampledFrames := frameCount * analysisRate / f.rate
		if fi*hop+frameSize > resampledFrames {
			return nil, fmt.Errorf("所选第 %d 帧（序号 %d）超出源录音可分析范围", i+1, fi)
		}
		if seen[fi] {
			continue
		}
		seen[fi] = true
		start, end := WindowSourceRange(f.rate, s.HopMS, fi)
		if end > frameCount {
			return nil, fmt.Errorf("第 %d 帧所需源样本区间 [%d,%d) 超出录音帧数 %d", i+1, start, end, frameCount)
		}
		id := sel.ID
		if id == "" {
			id = fmt.Sprintf("window-%d", fi)
		}
		specs = append(specs, WindowSpec{
			ID:         id,
			FrameIndex: fi,
			Center:     frameCenterTime(fi, s.HopMS),
			Start:      start,
			End:        end,
			Label:      sel.Label,
		})
	}
	sortSpecsByFrame(specs)
	for i := range specs {
		if specs[i].Label == "" {
			specs[i].Label = fmt.Sprintf("窗 %d · 中心 %.3f s", i+1, specs[i].Center)
		}
	}
	return specs, nil
}

func sortSpecsByFrame(specs []WindowSpec) {
	for i := 1; i < len(specs); i++ {
		for j := i; j > 0 && specs[j-1].FrameIndex > specs[j].FrameIndex; j-- {
			specs[j-1], specs[j] = specs[j], specs[j-1]
		}
	}
}

// WindowSourceRange 是 windowRange 的导出形式（参数显式给出设置）。
func WindowSourceRange(rate, hopMS, frameIndex int) (int, int) {
	at := frameIndex * hopSamples(hopMS)
	start := at * rate / analysisRate
	end := ((at+frameSize)*rate-1)/analysisRate + 1
	return start, end
}

// baselineFrames 用整份源录音走一遍既有分析，取出所选帧的参照结果。
func baselineFrames(wav []byte, f waveFormat, data []byte, s Settings, specs []WindowSpec) ([]WindowBaseline, error) {
	full := analyze(resample(mono(data, f), f.rate), s.toRequest())
	out := make([]WindowBaseline, 0, len(specs))
	for _, w := range specs {
		if w.FrameIndex >= len(full) {
			return nil, fmt.Errorf("参照分析缺少第 %d 帧", w.FrameIndex)
		}
		out = append(out, WindowBaseline{Spec: w, Result: full[w.FrameIndex]})
	}
	return out, nil
}

// BuildHandover 生成交接主件：设置、窗位置与各窗必需源样本的并集段。
func BuildHandover(req BuildRequest) (*BuildResponse, error) {
	f, data, frameCount, err := parseSourceWAV(req.WAV)
	if err != nil {
		return nil, err
	}
	settings := req.settings()
	specs, err := resolveSelections(f, frameCount, settings, req.Selections)
	if err != nil {
		return nil, err
	}
	baseline, err := baselineFrames(req.WAV, f, data, settings, specs)
	if err != nil {
		return nil, err
	}

	// 所选窗必需区间取并集后，直接从原 WAV data 块切出原始交织字节，
	// 保持原采样率、原声道与绝对位置。
	ranges := make([]PlaySegment, 0, len(specs))
	for _, w := range specs {
		ranges = append(ranges, PlaySegment{Start: w.Start, End: w.End})
	}
	merged := mergeRanges(ranges)
	stride := 2 * f.channels
	segments := make([]PCMSegment, 0, len(merged))
	for _, r := range merged {
		if r.Start < 0 || r.End > frameCount || r.End <= r.Start {
			return nil, fmt.Errorf("非法样本区间 [%d,%d)", r.Start, r.End)
		}
		chunk := data[r.Start*stride : r.End*stride]
		segments = append(segments, PCMSegment{Start: r.Start, PCM: encodeBase64PCM(chunk)})
	}

	batchID := req.BatchID
	if batchID == "" {
		batchID = newBatchID()
	}
	h := &Handover{
		Format:  HandoverFormat,
		Version: HandoverVersion,
		BatchID: batchID,
		Source: SourceFingerprint{
			Rate:       f.rate,
			Channels:   f.channels,
			Bits:       16,
			Frames:     frameCount,
			DataSHA256: sha256Hex(data),
		},
		Settings:  settings,
		Windows:   specs,
		Segments:  segments,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Tool:      "pitch-rail",
	}
	normalized, err := h.Normalized()
	if err != nil {
		return nil, err
	}
	h = normalized
	return &BuildResponse{Handover: h, Windows: baseline}, nil
}

// BuildRecovery 从源 WAV 抽取指定零基帧（每帧含全部声道原值），
// 生成可单独另存的恢复件。
func BuildRecovery(req RecoveryRequest) (*Recovery, error) {
	f, data, frameCount, err := parseSourceWAV(req.WAV)
	if err != nil {
		return nil, err
	}
	if req.BatchID == "" {
		return nil, fmt.Errorf("恢复件必须携带主件批次号 batchId")
	}
	if len(req.Positions) == 0 {
		return nil, fmt.Errorf("恢复件至少包含一个帧位置")
	}
	stride := 2 * f.channels
	positions := append([]int(nil), req.Positions...)
	sortInts(positions)
	frames := make([]RecoveryFrame, 0, len(positions))
	seen := map[int]bool{}
	for _, pos := range positions {
		if pos < 0 || pos >= frameCount {
			return nil, fmt.Errorf("恢复帧位置 %d 超出 0..%d", pos, frameCount-1)
		}
		if seen[pos] {
			continue
		}
		seen[pos] = true
		frameBytes := data[pos*stride : (pos+1)*stride]
		frames = append(frames, RecoveryFrame{Position: pos, PCM: encodeBase64PCM(frameBytes)})
	}
	return &Recovery{
		Format:  RecoveryFormat,
		Version: RecoveryVersion,
		BatchID: req.BatchID,
		Source: SourceFingerprint{
			Rate:       f.rate,
			Channels:   f.channels,
			Bits:       16,
			Frames:     frameCount,
			DataSHA256: sha256Hex(data),
		},
		Frames: frames,
	}, nil
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j-1] > xs[j]; j-- {
			xs[j-1], xs[j] = xs[j], xs[j-1]
		}
	}
}
