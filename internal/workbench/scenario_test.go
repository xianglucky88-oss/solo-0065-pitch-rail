package workbench

import (
	"testing"
)

// TestAcceptanceScenario 按任务给出的精确脚本执行端到端核对：
// 44.1 kHz 双声道 PCM16、17 ms 帧间隔、中心 1.231/1.248/6.841 s，
// 共用帧 54000 与独占帧 301000 的删除、错批/正确恢复、断点与继续。
func TestAcceptanceScenario(t *testing.T) {
	results := RunAcceptanceChecks()
	for _, r := range results {
		t.Run(r.Name, func(t *testing.T) {
			if !r.OK {
				t.Fatalf("%s", r.Detail)
			}
		})
	}
	if failed := ScenarioCheckFailed(results); failed != 0 {
		t.Fatalf("%d 项场景核对失败", failed)
	}
}

// TestScenarioGeometryConstants 锁定与叙述一致的关键帧几何，防止
// 分析网格或区间推导被无意改动。
func TestScenarioGeometryConstants(t *testing.T) {
	if got := resolveFrameIndex(ScenarioCenterFirst, ScenarioHopMS); got != 71 {
		t.Fatalf("center 1.231 -> frame %d, want 71", got)
	}
	if got := resolveFrameIndex(ScenarioCenterSecond, ScenarioHopMS); got != 72 {
		t.Fatalf("center 1.248 -> frame %d, want 72", got)
	}
	if got := resolveFrameIndex(ScenarioCenterThird, ScenarioHopMS); got != 401 {
		t.Fatalf("center 6.841 -> frame %d, want 401", got)
	}
	got1, got2 := WindowSourceRange(ScenarioRate, ScenarioHopMS, 71)
	want1, want2 := 53228, 55346
	if got1 != want1 || got2 != want2 {
		t.Fatalf("window 71 range = [%d,%d), want [%d,%d)", got1, got2, want1, want2)
	}
	got1, got2 = WindowSourceRange(ScenarioRate, ScenarioHopMS, 72)
	if got1 != 53978 || got2 != 56096 {
		t.Fatalf("window 72 range = [%d,%d), want [53978,56096)", got1, got2)
	}
	got1, got2 = WindowSourceRange(ScenarioRate, ScenarioHopMS, 401)
	if got1 != 300629 || got2 != 302747 {
		t.Fatalf("window 401 range = [%d,%d), want [300629,302747)", got1, got2)
	}
}
