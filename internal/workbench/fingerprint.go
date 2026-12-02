package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// SourceInfo 把一份核准稿绑定到唯一的源录音样点。
// 文件名只是给人看的标签：即使两份 WAV 同名，只要样点不同，指纹就不同，
// 旧稿便不能被套用到新录音上。
type SourceInfo struct {
	Name         string  `json:"name,omitempty"`
	Fingerprint  string  `json:"fingerprint"` // sha256:<hex>，覆盖格式参数与全部 PCM 样点字节
	Rate         int     `json:"rate"`
	Channels     int     `json:"channels"`
	SampleFrames int     `json:"sampleFrames"` // 每个声道的采样帧数
	Duration     float64 `json:"duration"`
}

// sourceInfoFromWAV 解析 WAV 并对“格式参数 + 原始 PCM 样点字节”取指纹。
func sourceInfoFromWAV(wav []byte, name string) (SourceInfo, error) {
	c, err := chunks(wav)
	if err != nil {
		return SourceInfo{}, err
	}
	f, err := format(c)
	if err != nil {
		return SourceInfo{}, err
	}
	h := sha256.New()
	fmt.Fprintf(h, "pitch-rail-wav-v1|pcm16|rate=%d|channels=%d|databytes=%d\n", f.rate, f.channels, len(c.data))
	h.Write(c.data)
	info := SourceInfo{
		Name:         name,
		Fingerprint:  "sha256:" + hex.EncodeToString(h.Sum(nil)),
		Rate:         f.rate,
		Channels:     f.channels,
		SampleFrames: len(c.data) / (2 * f.channels),
	}
	info.Duration = float64(info.SampleFrames) / float64(f.rate)
	return info, nil
}

// sameSource 判断两份源信息是否指向同一样点集合。
func sameSource(a, b SourceInfo) bool {
	return a.Fingerprint != "" && a.Fingerprint == b.Fingerprint
}
