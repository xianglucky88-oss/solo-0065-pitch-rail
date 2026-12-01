package workbench

import "encoding/binary"

func mono(data []byte, f waveFormat) []float64 {
	out := make([]float64, len(data)/(2*f.channels))
	for i := range out {
		sum := 0
		for j := 0; j < f.channels; j++ {
			sum += int(int16(binary.LittleEndian.Uint16(data[2*(i*f.channels+j):])))
		}
		out[i] = float64(sum) / float64(f.channels*32768)
	}
	return out
}

// decodeChannels returns one normalized sample slice per microphone channel,
// in the WAV's native sample rate. Keeping the channels apart is essential
// when two microphones capture the same sustained note in opposite phase:
// their average would cancel the pitched signal.
func decodeChannels(data []byte, f waveFormat) [][]float64 {
	frames := len(data) / (2 * f.channels)
	out := make([][]float64, f.channels)
	for c := range out {
		out[c] = make([]float64, frames)
	}
	for i := 0; i < frames; i++ {
		for c := 0; c < f.channels; c++ {
			raw := binary.LittleEndian.Uint16(data[2*(i*f.channels+c):])
			out[c][i] = float64(int16(raw)) / 32768.0
		}
	}
	return out
}

// channelName reports the stable, user-facing name of a channel index.
// Mono recordings have a single "mono" source; stereo uses left/right,
// matching the WAV channel order (channel 0 = 左路 / left microphone).
func channelName(index, count int) string {
	if count <= 1 {
		return "mono"
	}
	if index == 0 {
		return "left"
	}
	return "right"
}
