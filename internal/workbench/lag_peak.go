package workbench

func pickPeak(values []float64, lo, hi int) int {
	best := 0
	for lag := lo; lag <= hi; lag++ {
		if values[lag] >= values[lag-1] && values[lag] >= values[lag+1] && (best == 0 || values[lag] > values[best]) {
			best = lag
		}
	}
	if best == 0 {
		return 0
	}
	for lag := lo; lag < best; lag++ {
		if values[lag] >= values[lag-1] && values[lag] >= values[lag+1] && values[lag] >= values[best]-.045 {
			return lag
		}
	}
	return best
}
