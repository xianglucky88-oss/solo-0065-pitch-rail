// Command handovercheck 用 44.1 kHz 双声道 PCM16 合成录音，按任务
// 叙述的完整脚本核对交接主件/恢复件的证据状态、重算一致性与连续
// 复听断点语义。全部检查通过时退出码为 0。
package main

import (
	"fmt"
	"os"

	"example.com/pitch-rail/internal/workbench"
)

func main() {
	results := workbench.RunAcceptanceChecks()
	failed := 0
	for _, r := range results {
		mark := "PASS"
		if !r.OK {
			mark = "FAIL"
			failed++
		}
		fmt.Printf("[%s] %s", mark, r.Name)
		if r.Detail != "" {
			fmt.Printf(" — %s", r.Detail)
		}
		fmt.Println()
	}
	if failed > 0 {
		fmt.Printf("\n%d 项核对失败\n", failed)
		os.Exit(1)
	}
	fmt.Printf("\n全部 %d 项核对通过\n", len(results))
}
