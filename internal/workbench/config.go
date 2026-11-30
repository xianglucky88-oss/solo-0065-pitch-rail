package workbench

import "fmt"

func validate(r request) error {
	if r.A4 < 400 || r.A4 > 480 || r.Low < 55 || r.High > 1500 || r.High-r.Low < 30 || r.Threshold < .4 || r.Threshold > .98 || r.HopMS < 10 || r.HopMS > 40 {
		return fmt.Errorf("基准频率、搜索区间、可信度或帧间隔超出范围")
	}
	return nil
}
