package workbench

import "fmt"

func validate(r request) error {
	// 音域下限允许到 25 Hz，覆盖任务要求的 32.7 Hz（C1）宽音域练习。
	if r.A4 < 400 || r.A4 > 480 || r.Low < 25 || r.Low > 2000 || r.High < 60 || r.High > 4000 || r.High-r.Low < 30 || r.Threshold < .4 || r.Threshold > .98 || r.HopMS < 10 || r.HopMS > 40 {
		return fmt.Errorf("基准频率、搜索区间、可信度或帧间隔超出范围")
	}
	return nil
}
