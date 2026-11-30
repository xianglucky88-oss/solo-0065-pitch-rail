package workbench

const analysisRate = 8000
const frameSize = 384

func windowStarts(count, hop int) []int {
	starts := []int{}
	for i := 0; i+frameSize <= count; i += hop {
		starts = append(starts, i)
	}
	return starts
}
