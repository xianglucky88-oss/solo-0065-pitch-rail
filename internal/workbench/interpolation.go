package workbench

func refine(values []float64, index int) float64 {
	l, v, r := values[index-1], values[index], values[index+1]
	d := l - 2*v + r
	if d >= -1e-12 {
		return float64(index)
	}
	return float64(index) + max(-.5, min(.5, .5*(l-r)/d))
}
