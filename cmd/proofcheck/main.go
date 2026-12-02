// Command proofcheck 渲染单声部复核模式的四份单声道校样，
// 运行复核分析并按任务书口径打印/校验三态结论。
//
//	go run ./cmd/proofcheck                打印验收报告
//	go run ./cmd/proofcheck -dir ./proofs  同时把四份校样 WAV 写入目录
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"example.com/pitch-rail/internal/workbench"
)

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func main() {
	dir := flag.String("dir", "", "把四份校样 WAV 写入该目录")
	flag.Parse()

	if *dir != "" {
		if err := os.MkdirAll(*dir, 0o755); err != nil {
			fatal(err)
		}
	}

	failed := 0
	for _, info := range workbench.ProofList() {
		req, meta, err := workbench.ProofRequest(info.ID)
		if err != nil {
			fatal(err)
		}
		if *dir != "" {
			path := filepath.Join(*dir, meta.ID+".wav")
			if err := os.WriteFile(path, req.WAV, 0o644); err != nil {
				fatal(err)
			}
			fmt.Printf("已写出校样 %s\n", path)
		}
		out, err := workbench.Run(req)
		if err != nil {
			fatal(err)
		}
		rv := out.Review
		fmt.Printf("\n== %s · %s ==\n", meta.ID, meta.Title)
		fmt.Printf("参数 A4=%.0f Low=%.0f High=%.0f hop=%dms  帧=%d\n",
			rv.A4, rv.Low, rv.High, rv.HopMS, rv.FrameCount)
		fmt.Printf("计数 可信单唱 %d 帧/%d 段；已确认双声 %d 帧/%d 段；待核 %d 帧/%d 段\n",
			rv.Summary.SoloFrames, rv.Summary.SoloSegments,
			rv.Summary.DualFrames, rv.Summary.DualSegments,
			rv.Summary.ReviewFrames, rv.Summary.ReviewSegments)
		for _, s := range rv.Segments {
			score := ""
			if s.Bias != nil {
				score = fmt.Sprintf(" 平均音分 %+.2f ± %.2f", *s.Bias, *s.Spread)
			}
			voices := ""
			for _, v := range s.Voices {
				voices += fmt.Sprintf(" %s(%.1fHz)", v.Label, v.Hz)
			}
			fmt.Printf("  - %-7s %-26s [%6.3f, %6.3f] %3d 帧%s%s 点听=%v\n",
				s.Status, s.Label, s.Start, s.End, s.Frames, score, voices, s.Audition)
		}
		if err := checkExpectation(meta.ID, rv); err != nil {
			fmt.Printf("  [验收失败] %v\n", err)
			failed++
		} else {
			fmt.Printf("  [验收通过] %s\n", meta.Expect)
		}
	}
	if failed > 0 {
		fmt.Printf("\n%d 份校样未通过验收\n", failed)
		os.Exit(1)
	}
	fmt.Println("\n四份校样全部通过单声部复核验收。")
}

func checkExpectation(id string, rv *workbench.ReviewReport) error {
	segs := func(status string) []workbench.ReviewSegment {
		var out []workbench.ReviewSegment
		for _, s := range rv.Segments {
			if s.Status == status {
				out = append(out, s)
			}
		}
		return out
	}
	switch id {
	case "main":
		d := segs("dual")
		if len(d) != 1 {
			return fmt.Errorf("双声段数量=%d，期望 1", len(d))
		}
		if abs(d[0].Start-0.70) > 0.05 || abs(d[0].End-2.00) > 0.05 {
			return fmt.Errorf("双声边界 [%.3f,%.3f] 超出 ±50ms", d[0].Start, d[0].End)
		}
		s := segs("solo")
		if len(s) != 2 || s[0].Label != "A4" || s[1].Label != "A4" {
			return fmt.Errorf("两侧单唱段异常: %+v", s)
		}
		if len(d[0].Voices) != 2 {
			return fmt.Errorf("双声段声部数=%d", len(d[0].Voices))
		}
	case "control-strength":
		if len(segs("dual")) != 0 || len(segs("review")) != 0 {
			return fmt.Errorf("纯单唱强弱变化不应产生双声/待核")
		}
		if len(segs("solo")) != 1 || rv.Summary.SoloFrames != rv.FrameCount {
			return fmt.Errorf("应对全部帧计为可信单唱")
		}
	case "control-blip":
		if len(segs("dual")) != 0 {
			return fmt.Errorf("20ms 混入不应确认双声")
		}
		r := segs("review")
		if len(r) != 1 || r[0].End-r[0].Start > 0.25 {
			return fmt.Errorf("应只有一个紧贴混入的待核段: %+v", r)
		}
		s := segs("solo")
		if len(s) != 2 || s[0].Label != "A4" || s[1].Label != "A4" {
			return fmt.Errorf("前后应保留两个 A4 单唱段")
		}
	case "control-timbre":
		if len(segs("dual")) != 0 {
			return fmt.Errorf("音色歧义中段不应确认双声")
		}
		r := segs("review")
		if len(r) != 1 || abs(r[0].Start-0.70) > 0.05 || abs(r[0].End-2.00) > 0.05 {
			return fmt.Errorf("中段应整段待核且边界 ±50ms: %+v", r)
		}
		s := segs("solo")
		if len(s) != 2 || s[0].Label != "A4" || s[1].Label != "A4" {
			return fmt.Errorf("前后应保留两个 A4 单唱段")
		}
	}
	return nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "proofcheck:", err)
	os.Exit(2)
}
