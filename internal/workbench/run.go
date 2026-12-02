package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	samples, err := loadAnalysisSamples(r.WAV)
	if err != nil {
		return result{}, err
	}
	frames := analyze(samples, r)
	review := analyzeReview(samples, r)
	return result{
		Frames: frames,
		Notes:  intervals(frames, float64(r.HopMS)/1000),
		CSV:    export(frames),
		Review: &review,
	}, nil
}

// loadAnalysisSamples 解码 PCM16 WAV、取单声道并统一重采样到 8 kHz，
// 常规分帧分析与推弦复核细帧分析共用同一份样点。
func loadAnalysisSamples(wav []byte) ([]float64, error) {
	c, err := chunks(wav)
	if err != nil {
		return nil, err
	}
	f, err := format(c)
	if err != nil {
		return nil, err
	}
	return resample(mono(c.data, f), f.rate), nil
}
