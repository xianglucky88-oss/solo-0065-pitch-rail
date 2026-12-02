package workbench

func run(r request) (result, error) {
	r = withDefaults(r)
	if err := validate(r); err != nil {
		return result{}, err
	}
	c, err := chunks(r.WAV)
	if err != nil {
		return result{}, err
	}
	f, err := format(c)
	if err != nil {
		return result{}, err
	}
	audio := resample(mono(c.data, f), f.rate)
	frames := analyze(audio, r)
	review := analyzeReview(audio, r)
	return result{
		Frames: frames,
		Notes:  intervals(frames, float64(r.HopMS)/1000),
		CSV:    export(frames),
		Review: &review,
	}, nil
}

// withDefaults 让只给出验收三参数（A4/搜索区间/帧间隔）的请求也能运行；
// 缺省值与单声部复核校样口径一致。
func withDefaults(r request) request {
	if r.A4 == 0 {
		r.A4 = proofA4
	}
	if r.Low == 0 {
		r.Low = proofLow
	}
	if r.High == 0 {
		r.High = proofHigh
	}
	if r.Threshold == 0 {
		r.Threshold = 0.6
	}
	if r.HopMS == 0 {
		r.HopMS = proofHopMS
	}
	return r
}
