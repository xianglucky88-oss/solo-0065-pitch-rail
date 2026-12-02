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
	source, err := sourceInfoFromWAV(r.WAV, r.Name)
	if err != nil {
		return result{}, err
	}
	frames := analyze(resample(mono(c.data, f), f.rate), r)
	out := result{
		Frames: frames,
		Notes:  intervals(frames, float64(r.HopMS)/1000),
		CSV:    export(frames),
		Source: &source,
	}
	return out, nil
}
