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

	raw := decodeChannels(c.data, f)
	channels := make([][]float64, f.channels)
	for i, ch := range raw {
		channels[i] = resample(ch, f.rate)
	}
	duration := float64(len(raw[0])) / float64(f.rate)
	hopSec := float64(r.HopMS) / 1000

	frames, traces := analyzeTracks(channels, r)
	notes := buildNotes(frames, traces, hopSec, f, r.A4)
	marks := attachDefects(notes, frames, channels, traces, hopSec, duration)

	return result{
		Frames:   frames,
		Notes:    notes,
		CSV:      export(frames),
		Channels: f.channels,
		Rate:     f.rate,
		Duration: duration,
		Marks:    marks,
	}, nil
}
