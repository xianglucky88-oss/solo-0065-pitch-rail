package workbench

import "math"

// 轻量基 2 FFT，用于复核模式的分音/谐波族证据。
// 分析帧固定 384 采样（8 kHz 下 48 ms），零填充到 512 点。

const spectrumSize = 512

type spectralPeak struct {
	hz  float64
	mag float64
	bin int
}

type spectrum struct {
	binHz float64
	mag   []float64
	peaks []spectralPeak
}

func fftInPlace(re, im []float64) {
	n := len(re)
	if n <= 1 {
		return
	}
	// 位逆序置换
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		half := length >> 1
		angle := -2 * math.Pi / float64(length)
		wr, wi := math.Cos(angle), math.Sin(angle)
		for start := 0; start < n; start += length {
			curR, curI := 1.0, 0.0
			for k := 0; k < half; k++ {
				a := start + k
				b := a + half
				tr := re[b]*curR - im[b]*curI
				ti := re[b]*curI + im[b]*curR
				re[b] = re[a] - tr
				im[b] = im[a] - ti
				re[a] += tr
				im[a] += ti
				nextR := curR*wr - curI*wi
				curI = curR*wi + curI*wr
				curR = nextR
			}
		}
	}
}

// frameSpectrum 对一帧（长度通常为 frameSize）加 Hann 窗并零填充做 FFT，
// 然后抽取强谱峰。maxHz 限制参与峰检测的最高频率。
func frameSpectrum(samples []float64, rate int, maxHz float64) spectrum {
	n := spectrumSize
	re := make([]float64, n)
	im := make([]float64, n)
	m := len(samples)
	mean := 0.0
	for _, s := range samples {
		mean += s
	}
	mean /= float64(m)
	for i, s := range samples {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(m-1))
		re[i] = (s - mean) * w
	}
	fftInPlace(re, im)
	mag := make([]float64, n/2+1)
	maxMag := 0.0
	maxBin := 1
	for b := 0; b <= n/2; b++ {
		mag[b] = math.Hypot(re[b], im[b])
		if b > 0 && mag[b] > maxMag {
			maxMag = mag[b]
			maxBin = b
		}
	}
	binHz := float64(rate) / float64(n)
	out := spectrum{binHz: binHz, mag: mag}
	if maxMag <= 0 {
		return out
	}
	peakFloor := 0.10 * maxMag
	maxBinFreq := int(math.Ceil(maxHz / binHz))
	if maxBinFreq > n/2 {
		maxBinFreq = n / 2
	}
	for b := 2; b <= maxBinFreq; b++ {
		if mag[b] < peakFloor || mag[b] < mag[b-1] || mag[b] < mag[b+1] {
			continue
		}
		// 抛物线插值细化峰位
		alpha := mag[b-1] - 2*mag[b] + mag[b+1]
		delta := 0.0
		if alpha < -1e-12 {
			delta = 0.5 * (mag[b-1] - mag[b+1]) / alpha
			delta = math.Max(-1, math.Min(1, delta))
		}
		hz := (float64(b) + delta) * binHz
		out.peaks = append(out.peaks, spectralPeak{hz: hz, mag: mag[b], bin: b})
	}
	_ = maxBin
	return out
}

// peakNear 判断在谱峰中是否存在接近 hz 的峰，返回最近峰与相对幅度。
func peakNear(peaks []spectralPeak, hz, tol, maxMag float64) (spectralPeak, bool) {
	best := spectralPeak{}
	found := false
	bestDist := tol
	for _, p := range peaks {
		d := math.Abs(p.hz - hz)
		if d <= bestDist {
			bestDist = d
			best = p
			found = true
		}
	}
	if found && maxMag > 0 {
		best.mag /= maxMag
	}
	return best, found
}
