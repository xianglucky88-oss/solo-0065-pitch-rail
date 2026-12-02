package workbench

import "fmt"

// proofSession 按题目给定的两种校样形态建立排练会话。
// mode == "periodic" 时共同校时段严格每 8 帧重复，B 进入待核；
// 否则三次短敲击只支持一个整帧落点，B 直接定为 8000。
func proofSession(mode string) (*rehearsalSession, error) {
	spec := proofSpecUnique()
	if mode == "periodic" {
		spec = proofSpecPeriodic()
	}
	aWAV, bWAV, cWAV, bLo, bHi := buildProof(spec)

	aSamples, err := decodeMono(aWAV)
	if err != nil {
		return nil, err
	}
	bSamples, err := decodeMono(bWAV)
	if err != nil {
		return nil, err
	}
	cSamples, err := decodeMono(cWAV)
	if err != nil {
		return nil, err
	}

	var calibLocal, calibLen int
	if spec.periodic {
		// 周期对照：在扩大后的整段对照窗上比对，使每 8 帧的落点得到完全相等的分数。
		margin := calibMargin + (proofRangeHi - proofBOffset)
		calibLocal = calibStart - margin
		calibLen = calibLength + 2*margin
	} else {
		// 敲击模式：只在三次敲击的完整起落上比对，静音不参与。
		calibLocal = 8450 - strikeSearchPad
		calibLen = (10150 + strikeFrames + strikeSearchPad) - calibLocal
	}
	bAlign := alignClip(aSamples, bSamples, bLo, bHi, calibLocal, calibLen, spec.periodic)

	a := &Clip{
		ID: "A", samples: aSamples, start: 0, lo: 0, hi: 0, status: "exact",
	}
	b := &Clip{
		ID: "B", samples: bSamples, lo: bLo, hi: bHi,
	}
	c := &Clip{
		ID: "C", samples: cSamples, start: cStartRehearsal,
		lo: cStartRehearsal, hi: cStartRehearsal, status: "exact",
	}
	return newRehearsal(a, b, c, bAlign), nil
}

func decodeMono(wav []byte) ([]float64, error) {
	c, err := chunks(wav)
	if err != nil {
		return nil, err
	}
	f, err := format(c)
	if err != nil {
		return nil, err
	}
	if f.rate != proofRate || f.channels != 1 {
		return nil, fmt.Errorf("校样只接受 8 kHz 单声道 PCM16 WAV")
	}
	return mono(c.data, f), nil
}
