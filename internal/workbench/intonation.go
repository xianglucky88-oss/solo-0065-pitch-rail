package workbench

import "math"

func tuning(hz, a4 float64) (int, float64) {
	exact := 69 + 12*math.Log2(hz/a4)
	midi := int(math.Round(exact))
	return midi, 100 * (exact - float64(midi))
}
