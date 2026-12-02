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
	source := resample(mono(c.data, f), f.rate)
	hop := float64(r.HopMS) / 1000
	if r.Calibrated {
		clk, err := buildClock(r.Anchors, len(source))
		if err != nil {
			return result{}, err
		}
		samples := correct(source, clk)
		frames := analyze(samples, r, func(at int) int64 {
			return int64(clk.sampleAt(float64(at) / analysisRate))
		})
		notes := intervals(frames, hop)
		stampNotes(notes, func(t float64) int64 { return clampSample(clk.sampleAt(t), len(source)) })
		return result{frames, notes, export(frames), true, append([]Anchor(nil), r.Anchors...), f.rate}, nil
	}
	frames := analyze(source, r, func(at int) int64 {
		return int64(mathRound(float64(at) * float64(f.rate) / analysisRate))
	})
	notes := intervals(frames, hop)
	stampNotes(notes, func(t float64) int64 {
		return clampSample(t*float64(f.rate), len(source))
	})
	return result{frames, notes, export(frames), false, nil, f.rate}, nil
}

func mathRound(x float64) float64 {
	if x < 0 {
		return float64(int64(x - 0.5))
	}
	return float64(int64(x + 0.5))
}

func clampSample(s float64, count int) int64 {
	n := int64(s)
	if n < 0 {
		return 0
	}
	if count > 0 && n > int64(count-1) {
		return int64(count - 1)
	}
	return n
}
