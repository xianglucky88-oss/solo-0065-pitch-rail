package workbench

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"
)

// 核对脚本的固定参数：44.1 kHz 双声道 PCM16 WAV、17 ms 帧间隔、
// 三个中心 1.231 / 1.248 / 6.841 s，以及两个关键源采样帧位置。
const (
	ScenarioRate           = 44100
	ScenarioChannels       = 2
	ScenarioSeconds        = 8
	ScenarioHopMS          = 17
	ScenarioCenterFirst    = 1.231
	ScenarioCenterSecond   = 1.248
	ScenarioCenterThird    = 6.841
	ScenarioSharedFrame    = 54000  // 前两窗共用
	ScenarioExclusiveFrame = 301000 // 仅第三窗独占
)

// ScenarioBundle 是完整核对场景的全部工件：源 WAV、设置、选窗、
// 完整/缺帧主件以及正确/错批恢复件。
type ScenarioBundle struct {
	WAV                  []byte           `json:"wav"`
	WrongWAV             []byte           `json:"-"`
	Settings             Settings         `json:"settings"`
	Selections           []Selection      `json:"selections"`
	Centers              []float64        `json:"centers"`
	FrameIndices         []int            `json:"frameIndices"`
	MainComplete         *Handover        `json:"mainComplete"`
	MainMissingShared    *Handover        `json:"mainMissingShared"`
	MainMissingExclusive *Handover        `json:"mainMissingExclusive"`
	RecoveryShared       *Recovery        `json:"recoveryShared"`
	RecoveryWrong        *Recovery        `json:"recoveryWrong"`
	Baseline             []WindowBaseline `json:"baseline"`
	SourceFrames         int              `json:"sourceFrames"`
}

// CheckResult 是一条核对结论。
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type checkRecorder struct {
	results []CheckResult
}

func (c *checkRecorder) check(name string, ok bool, detail string) {
	c.results = append(c.results, CheckResult{Name: name, OK: ok, Detail: detail})
}

func scenarioSettings() Settings {
	return Settings{A4: 440, Low: 80, High: 1000, Threshold: 0.6, HopMS: ScenarioHopMS}
}

// scenarioTone 生成带少量谐波的稳态音；左右声道内容不同，以真正
//
//	exercised 双声道原值恢复。
func scenarioTone(t, freq, phase, amplitude float64, harmonicRatio float64) float64 {
	return amplitude * (math.Sin(2*math.Pi*freq*t+phase) +
		harmonicRatio*math.Sin(2*math.Pi*2*freq*t+phase*0.7))
}

func regionEnvelope(t, center, halfWidth, fade float64) float64 {
	d := math.Abs(t - center)
	if d >= halfWidth {
		return 0
	}
	if d > halfWidth-fade {
		return (halfWidth - d) / fade
	}
	return 1
}

// GenerateScenarioWAV 生成核对用 WAV。alt=true 时生成“选窗位置相同、
// 录音内容不同”的错批录音（不同音高、不同声道配比与相位）。
func GenerateScenarioWAV(alt bool) []byte {
	rate, ch := ScenarioRate, ScenarioChannels
	frames := rate * ScenarioSeconds
	pcm := make([]byte, frames*2*ch)
	le := binary.LittleEndian
	for i := 0; i < frames; i++ {
		t := float64(i) / float64(rate)
		var left, right float64
		if !alt {
			envA := regionEnvelope(t, 1.24, 0.16, 0.02)
			envB := regionEnvelope(t, 6.84, 0.14, 0.02)
			if envA > 0 {
				left += envA * scenarioTone(t, 440, 0, 11800, 0.22)
				right += envA * scenarioTone(t, 440, 0.35, 9800, 0.18)
			}
			if envB > 0 {
				left += envB * scenarioTone(t, 392, 0, 11800, 0.25)
				right += envB * scenarioTone(t, 392, 0.2, 10200, 0.2)
			}
		} else {
			envA := regionEnvelope(t, 1.24, 0.16, 0.02)
			envB := regionEnvelope(t, 6.84, 0.14, 0.02)
			if envA > 0 {
				// 不同内容：C5 523.25 Hz，左右配比互换、相位不同。
				left += envA * scenarioTone(t, 523.25, 0.6, 9600, 0.3)
				right += envA * scenarioTone(t, 523.25, 0.0, 12400, 0.15)
			}
			if envB > 0 {
				left += envB * scenarioTone(t, 329.63, 0.1, 10400, 0.2)
				right += envB * scenarioTone(t, 329.63, 0.5, 11600, 0.28)
			}
		}
		for c := 0; c < ch; c++ {
			v := left
			if c == 1 {
				v = right
			}
			if v > 32767 {
				v = 32767
			}
			if v < -32768 {
				v = -32768
			}
			le.PutUint16(pcm[(i*ch+c)*2:], uint16(int16(v)))
		}
	}
	return wavePCM(ch, rate, pcm)
}

// BuildScenario 组装完整核对场景。
func BuildScenario() (*ScenarioBundle, error) {
	wav := GenerateScenarioWAV(false)
	wrongWAV := GenerateScenarioWAV(true)
	settings := scenarioSettings()
	centers := []float64{ScenarioCenterFirst, ScenarioCenterSecond, ScenarioCenterThird}
	selections := make([]Selection, 0, len(centers))
	indices := make([]int, 0, len(centers))
	for _, c := range centers {
		fi := resolveFrameIndex(c, settings.HopMS)
		indices = append(indices, fi)
		fiPtr := fi
		selections = append(selections, Selection{Center: c, FrameIndex: &fiPtr})
	}

	built, err := BuildHandover(BuildRequest{
		WAV:        wav,
		A4:         settings.A4,
		Low:        settings.Low,
		High:       settings.High,
		Threshold:  settings.Threshold,
		HopMS:      settings.HopMS,
		BatchID:    "scenario-batch-386615",
		Selections: selections,
	})
	if err != nil {
		return nil, fmt.Errorf("构建完整主件失败: %w", err)
	}
	mainComplete := built.Handover

	mainMissingShared, err := RemovePositions(mainComplete, ScenarioSharedFrame)
	if err != nil {
		return nil, fmt.Errorf("构造缺共用帧主件失败: %w", err)
	}
	mainMissingExclusive, err := RemovePositions(mainComplete, ScenarioExclusiveFrame)
	if err != nil {
		return nil, fmt.Errorf("构造缺独占帧主件失败: %w", err)
	}
	recoveryShared, err := BuildRecovery(RecoveryRequest{
		WAV: wav, BatchID: mainComplete.BatchID, Positions: []int{ScenarioSharedFrame},
	})
	if err != nil {
		return nil, fmt.Errorf("构建正确恢复件失败: %w", err)
	}
	recoveryWrong, err := BuildRecovery(RecoveryRequest{
		WAV: wrongWAV, BatchID: "scenario-wrong-batch-recording", Positions: []int{ScenarioSharedFrame},
	})
	if err != nil {
		return nil, fmt.Errorf("构建错批恢复件失败: %w", err)
	}
	return &ScenarioBundle{
		WAV:                  wav,
		WrongWAV:             wrongWAV,
		Settings:             settings,
		Selections:           selections,
		Centers:              centers,
		FrameIndices:         indices,
		MainComplete:         mainComplete,
		MainMissingShared:    mainMissingShared,
		MainMissingExclusive: mainMissingExclusive,
		RecoveryShared:       recoveryShared,
		RecoveryWrong:        recoveryWrong,
		Baseline:             built.Windows,
		SourceFrames:         ScenarioRate * ScenarioSeconds,
	}, nil
}

func positionsFromRuns(runs []PlayRun) map[int]int {
	counts := map[int]int{}
	for _, r := range runs {
		for p := r.Start; p < r.End; p++ {
			counts[p]++
		}
	}
	return counts
}

func wavDataSlice(wav []byte, pos, frames, channels int) []byte {
	stride := 2 * channels
	// 场景 WAV 由 wavePCM 写出，data 块从偏移 44 开始。
	start := 44 + pos*stride
	end := 44 + (pos+frames)*stride
	return wav[start:end]
}

// RunAcceptanceChecks 按任务叙述的顺序执行全部核对点，返回逐条结论。
// 同一套检查被 go test、CLI 核对命令与（可选的）人工核对复用。
func RunAcceptanceChecks() []CheckResult {
	cr := &checkRecorder{}
	b, err := BuildScenario()
	if err != nil {
		cr.check("场景构建", false, err.Error())
		return cr.results
	}

	// 1. 几何：三个中心精确吸附到第 71/72/401 帧；关键帧归属正确。
	wantIndices := []int{71, 72, 401}
	cr.check("中心吸附帧序号 71/72/401", reflect.DeepEqual(b.FrameIndices, wantIndices),
		fmt.Sprintf("实际 %v", b.FrameIndices))
	w := b.MainComplete.Windows
	wantRanges := []PlaySegment{{53228, 55346}, {53978, 56096}, {300629, 302747}}
	gotRanges := []PlaySegment{{w[0].Start, w[0].End}, {w[1].Start, w[1].End}, {w[2].Start, w[2].End}}
	cr.check("三窗必需源区间与重采样支撑一致", reflect.DeepEqual(gotRanges, wantRanges),
		fmt.Sprintf("实际 %+v", gotRanges))
	sharedInFirst := w[0].Start <= ScenarioSharedFrame && ScenarioSharedFrame < w[0].End
	sharedInSecond := w[1].Start <= ScenarioSharedFrame && ScenarioSharedFrame < w[1].End
	sharedInThird := w[2].Start <= ScenarioSharedFrame && ScenarioSharedFrame < w[2].End
	exclInThird := w[2].Start <= ScenarioExclusiveFrame && ScenarioExclusiveFrame < w[2].End
	exclInFirstTwo := (w[0].Start <= ScenarioExclusiveFrame && ScenarioExclusiveFrame < w[0].End) ||
		(w[1].Start <= ScenarioExclusiveFrame && ScenarioExclusiveFrame < w[1].End)
	cr.check("帧 54000 为前两窗共用、不在第三窗", sharedInFirst && sharedInSecond && !sharedInThird,
		fmt.Sprintf("w1=%v w2=%v w3=%v", sharedInFirst, sharedInSecond, sharedInThird))
	cr.check("帧 301000 仅第三窗独占", exclInThird && !exclInFirstTwo,
		fmt.Sprintf("w3=%v 前两窗=%v", exclInThird, exclInFirstTwo))

	// 整份源录音的参照结果（实际重算 /api/run 同一条分析路径）。
	fullReq := b.Settings.toRequest()
	fullReq.WAV = b.WAV
	fullOut, err := run(fullReq)
	if err != nil {
		cr.check("整份源录音参照分析", false, err.Error())
		return cr.results
	}

	// 2. 完整主件：三窗均可复测，结果与整份源录音对应窗逐值一致。
	rComplete, err := ReviewHandover(b.MainComplete)
	if err != nil {
		cr.check("完整主件复查", false, err.Error())
		return cr.results
	}
	allReady := rComplete.ReadyCount == 3
	var equalDetails []string
	for i, wr := range rComplete.Windows {
		if wr.Status != WindowReady || wr.Result == nil {
			allReady = false
			equalDetails = append(equalDetails, fmt.Sprintf("窗%d 状态=%s", i+1, wr.Status))
			continue
		}
		want := fullOut.Frames[b.FrameIndices[i]]
		if !reflect.DeepEqual(*wr.Result, want) {
			allReady = false
			equalDetails = append(equalDetails, fmt.Sprintf("窗%d 重算=%+v 整份=%+v", i+1, *wr.Result, want))
		}
		if wr.Result.Hz == nil {
			allReady = false
			equalDetails = append(equalDetails, fmt.Sprintf("窗%d 判为无声", i+1))
		}
	}
	cr.check("完整主件三窗可复测且与整份源录音一致（有声/频率/置信）", allReady,
		"逐值 DeepEqual 通过；"+joinDetail(equalDetails))
	for i, wr := range rComplete.Windows {
		target := []float64{440, 440, 392}[i]
		if wr.Result != nil && wr.Result.Hz != nil {
			hz := *wr.Result.Hz
			cr.check(fmt.Sprintf("窗%d 频率接近合成音 %.0f Hz", i+1, target),
				math.Abs(hz-target) < 2.0 && wr.Result.Confidence >= b.Settings.Threshold,
				fmt.Sprintf("hz=%.3f confidence=%.4f", hz, wr.Result.Confidence))
		}
	}

	// 3. 完整计划：依次听前两窗并集与第三窗，重叠只听一次，未选时段跳过。
	wantPlanSegs := []PlaySegment{{53228, 56096}, {300629, 302747}}
	planOK := reflect.DeepEqual(rComplete.Plan.Segments, wantPlanSegs) &&
		rComplete.Plan.Breakpoint == nil && rComplete.Plan.EarliestStart == 53228
	cr.check("完整复听计划为前两窗并集+第三窗且无断点", planOK,
		fmt.Sprintf("segments=%+v breakpoint=%v", rComplete.Plan.Segments, rComplete.Plan.Breakpoint))
	session := NewContinuousSession(rComplete)
	firstParts := session.Resume(rComplete)
	counts := positionsFromRuns(session.Played)
	unionOK := len(session.Played) == 2 &&
		session.Played[0] == PlayRun{53228, 56096} &&
		session.Played[1] == PlayRun{300629, 302747} &&
		session.Finished && len(counts) == 4986
	onceOK := counts[ScenarioSharedFrame] == 1 && counts[53978] == 1 && counts[55345] == 1 && counts[301000] == 1
	gapSkipped := counts[56096] == 0 && counts[300628] == 0 && counts[300000] == 0
	cr.check("完整一轮：重叠样本只听一次、中间未选时段不听", unionOK && onceOK && gapSkipped,
		fmt.Sprintf("parts=%+v 帧数=%d 54000计数=%d", firstParts, len(counts), counts[ScenarioSharedFrame]))

	// 4. 缺共用帧主件：前两窗缺证，第三窗完好。
	rMS, err := ReviewHandover(b.MainMissingShared)
	if err != nil {
		cr.check("缺共用帧主件复查", false, err.Error())
		return cr.results
	}
	w0, w1, w2 := rMS.Windows[0], rMS.Windows[1], rMS.Windows[2]
	missingOK := w0.Status == WindowMissingSamples && reflect.DeepEqual(w0.Missing, []int{54000}) &&
		w1.Status == WindowMissingSamples && reflect.DeepEqual(w1.Missing, []int{54000}) &&
		w2.Status == WindowReady && w2.Result != nil &&
		reflect.DeepEqual(*w2.Result, fullOut.Frames[401])
	bpOK := rMS.Plan.Breakpoint != nil && *rMS.Plan.Breakpoint == ScenarioSharedFrame &&
		reflect.DeepEqual(rMS.Plan.Missing, []int{ScenarioSharedFrame})
	cr.check("删帧 54000 后前两窗缺证、第三窗仍可复测且值一致", missingOK && bpOK,
		fmt.Sprintf("w0=%s%v w1=%s%v w2=%s bp=%v", w0.Status, w0.Missing, w1.Status, w1.Missing, w2.Status, rMS.Plan.Breakpoint))

	// 5. 从开头连续复听：听完第 53999 帧即停在 54000。
	stopSession := NewContinuousSession(rMS)
	stopParts := stopSession.Resume(rMS)
	stopOK := len(stopParts) == 1 && stopParts[0] == PlayRun{Start: 53228, End: 54000} &&
		stopSession.Stopped && stopSession.StopAt != nil && *stopSession.StopAt == 54000 &&
		stopSession.Cursor == 54000 && stopSession.PlayedFrameCount() == 772
	cr.check("从开头复听：听完第 53999 帧后停在断点 54000", stopOK,
		fmt.Sprintf("parts=%+v stopAt=%v cursor=%d", stopParts, stopSession.StopAt, stopSession.Cursor))

	// 6. 单独点听第三窗：内容为原区间，且不移动连续断点。
	audWAV, audReview, err := AuditionWAV(b.MainMissingShared, 401)
	if err != nil {
		cr.check("单独点听第三窗", false, err.Error())
	} else {
		wantPCM := wavDataSlice(b.WAV, 300629, 302747-300629, ScenarioChannels)
		gotPCM := audWAV[44:]
		audOK := audReview.Status == WindowReady && reflect.DeepEqual(gotPCM, wantPCM) &&
			stopSession.Cursor == 54000 && stopSession.Stopped
		cr.check("单独点听第三窗到末尾且不挪动连续断点", audOK,
			fmt.Sprintf("wavBytes=%d 区间PCM=%d cursor=%d", len(audWAV), len(wantPCM), stopSession.Cursor))
	}

	// 7. 错批恢复件：批次/内容不符被拒，状态与断点不变。
	_, _, err = ApplyRecovery(b.MainMissingShared, b.RecoveryWrong)
	wrongRejected := errors.Is(err, ErrBatchMismatch)
	resumeParts := stopSession.Resume(rMS)
	wrongStateOK := wrongRejected && len(resumeParts) == 0 && stopSession.Stopped &&
		stopSession.StopAt != nil && *stopSession.StopAt == 54000 && len(stopSession.Played) == 1
	cr.check("错批恢复件被拒，前两窗仍缺证、连续复听停在同一断点", wrongStateOK,
		fmt.Sprintf("applyErr=%v resumeParts=%+v", err, resumeParts))

	// 8. 正确恢复件：证据更新，前两窗复测值恢复，位置全部声道原值补回。
	hRec, report, err := ApplyRecovery(b.MainMissingShared, b.RecoveryShared)
	if err != nil {
		cr.check("应用正确恢复件", false, err.Error())
		return cr.results
	}
	rRec, err := ReviewHandover(hRec)
	if err != nil {
		cr.check("恢复后复查", false, err.Error())
		return cr.results
	}
	restoredOK := report != nil && reflect.DeepEqual(report.Applied, []int{54000}) && rRec.ReadyCount == 3
	var restoredDetail []string
	for i, wr := range rRec.Windows {
		want := fullOut.Frames[b.FrameIndices[i]]
		if wr.Status != WindowReady || wr.Result == nil || !reflect.DeepEqual(*wr.Result, want) {
			restoredOK = false
			restoredDetail = append(restoredDetail, fmt.Sprintf("窗%d", i+1))
		}
	}
	stRec, _ := newSampleStore(hRec)
	gotFrame, ok := stRec.frameBytes(ScenarioSharedFrame)
	wantFrame := wavDataSlice(b.WAV, ScenarioSharedFrame, 1, ScenarioChannels)
	bytesOK := ok && reflect.DeepEqual(gotFrame, wantFrame) && len(gotFrame) == 2*ScenarioChannels
	// 同时核对恢复件携带的就是双声道原值。
	recFrameBytes, _ := decodeBase64PCM(b.RecoveryShared.Frames[0].PCM)
	bytesOK = bytesOK && reflect.DeepEqual(recFrameBytes, wantFrame)
	cr.check("正确恢复后前两窗复测值恢复且 54000 双声道原值补回",
		restoredOK && bytesOK, "逐值一致；"+joinDetail(restoredDetail))

	// 9. 点继续：第一帧是刚恢复的 54000；余下重叠原声只听一次；第三窗出现一次。
	resumeAfter := stopSession.Resume(rRec)
	resumeOK := len(resumeAfter) == 2 &&
		resumeAfter[0] == PlayRun{Start: 54000, End: 56096} &&
		resumeAfter[1] == PlayRun{Start: 300629, End: 302747} &&
		resumeAfter[0].Start == ScenarioSharedFrame && stopSession.Finished
	totalCounts := positionsFromRuns(stopSession.Played)
	roundOK := len(totalCounts) == 4986 && totalCounts[54000] == 1 &&
		totalCounts[53999] == 1 && totalCounts[301000] == 1 &&
		totalCounts[56096] == 0 // 未选间隔仍未出现
	cr.check("继续后从第 54000 帧双声道起听，重叠只听一次，第三窗出现一次",
		resumeOK && roundOK, fmt.Sprintf("resume=%+v 总帧数=%d", resumeAfter, len(totalCounts)))

	// 10. 独占帧缺失主件 + 同批（仅含 54000 的）恢复件：只有第三窗缺证，
	//     复听到第 300999 帧后仍停下。
	hME, _, err := ApplyRecovery(b.MainMissingExclusive, b.RecoveryShared)
	if err != nil {
		cr.check("独占缺帧主件应用同批恢复件", false, err.Error())
		return cr.results
	}
	rME, err := ReviewHandover(hME)
	if err != nil {
		cr.check("独占缺帧复查", false, err.Error())
		return cr.results
	}
	meWindowsOK := rME.Windows[0].Status == WindowReady && rME.Windows[1].Status == WindowReady &&
		rME.Windows[2].Status == WindowMissingSamples && reflect.DeepEqual(rME.Windows[2].Missing, []int{301000}) &&
		rME.Plan.Breakpoint != nil && *rME.Plan.Breakpoint == ScenarioExclusiveFrame
	meSession := NewContinuousSession(rME)
	meParts := meSession.Resume(rME)
	meStopOK := len(meParts) == 2 &&
		meParts[0] == PlayRun{Start: 53228, End: 56096} &&
		meParts[1] == PlayRun{Start: 300629, End: 301000} &&
		meSession.Stopped && *meSession.StopAt == 301000 &&
		meParts[1].End-1 == 300999
	cr.check("仅删第三窗独占帧 301000 时，同批恢复件不补该位置，复听至 300999 后停",
		meWindowsOK && meStopOK, fmt.Sprintf("parts=%+v bp=%v", meParts, rME.Plan.Breakpoint))

	// 11. 设置缺失：所有窗都被标出。
	noSettings := *b.MainComplete
	noSettings.Settings = Settings{}
	rNoSet, err := ReviewHandover(&noSettings)
	settingMarked := err == nil && !rNoSet.SettingsOK && rNoSet.ReadyCount == 0
	for _, wr := range rNoSet.Windows {
		if wr.Status != WindowMissingSettings {
			settingMarked = false
		}
	}
	cr.check("当次设置缺失时标出全部受影响窗", settingMarked, rNoSet.SettingsError)

	return cr.results
}

func joinDetail(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	out := ""
	for _, p := range parts {
		out += p + "；"
	}
	return out
}

// ScenarioCheckFailed 用于 CLI/测试汇总。
func ScenarioCheckFailed(results []CheckResult) int {
	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	return failed
}
