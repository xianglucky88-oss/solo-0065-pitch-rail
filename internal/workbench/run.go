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
	p := plan(audio, r)
	return result{
		Frames:   p.Frames,
		Notes:    p.Notes,
		Regions:  p.Regions,
		CSV:      export(p.Frames),
		Duration: p.Duration,
	}, nil
}

// withDefaults 为省略的数值字段填入与宽音域验收一致的默认值；
// 显式提供但越界的值仍由 validate 拒绝。
func withDefaults(r request) request {
	if r.A4 == 0 {
		r.A4 = 440
	}
	if r.Low == 0 {
		r.Low = 32
	}
	if r.High == 0 {
		r.High = 1000
	}
	if r.Threshold == 0 {
		r.Threshold = 0.74
	}
	if r.HopMS == 0 {
		r.HopMS = 20
	}
	return r
}
