package workbench

import "encoding/binary"

// monoFrame 取零基源采样帧 pos（一个时间点上的全部声道）并按现有
// mono() 的方式混成归一化单声道值。交接件重算必须与整份录音逐位一致，
// 因此这里的整数求和与除法顺序与 mono 完全相同。
func monoFrame(data []byte, stride, channels, pos int) float64 {
	sum := 0
	base := pos * stride
	for j := 0; j < channels; j++ {
		sum += int(int16(binary.LittleEndian.Uint16(data[base+2*j:])))
	}
	return float64(sum) / float64(channels*32768)
}

func mono(data []byte, f waveFormat) []float64 {
	stride := 2 * f.channels
	out := make([]float64, len(data)/stride)
	for i := range out {
		out[i] = monoFrame(data, stride, f.channels, i)
	}
	return out
}
