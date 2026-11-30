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
