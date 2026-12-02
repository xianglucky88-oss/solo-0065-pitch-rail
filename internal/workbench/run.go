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
	samples := mono(c.data, f)
	frames := analyze(resample(samples, f.rate), r)
	notes := intervals(frames, float64(r.HopMS)/1000, r.A4)
	segments := referenceSegments(samples, f.rate, notes, r.A4)
	ref := referenceSamples(len(samples), f.rate, segments)
	return result{
		Frames:       frames,
		Notes:        notes,
		CSV:          export(frames),
		A4:           r.A4,
		Rate:         f.rate,
		Channels:     f.channels,
		Duration:     float64(len(samples)) / float64(f.rate),
		Reference:    segments,
		ReferenceWAV: wave(ref, f.rate),
	}, nil
}
