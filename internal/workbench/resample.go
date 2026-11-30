package workbench

func resample(in []float64, rate int) []float64 {
	const dst = 8000
	if rate == dst {
		return in
	}
	out := make([]float64, len(in)*dst/rate)
	for i := range out {
		start, end := i*rate, (i+1)*rate
		first, last := start/dst, (end-1)/dst
		for j := first; j <= last; j++ {
			overlap := min(end, (j+1)*dst) - max(start, j*dst)
			out[i] += in[j] * float64(overlap) / float64(rate)
		}
	}
	return out
}
