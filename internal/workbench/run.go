package workbench

func run(r request) (result, error) {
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
	frames := analyze(resample(mono(c.data, f), f.rate), r)
	return result{frames, intervals(frames, float64(r.HopMS)/1000), export(frames)}, nil
}
