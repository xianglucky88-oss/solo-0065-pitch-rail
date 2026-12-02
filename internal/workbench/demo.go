package workbench

import "math"

// demo 生成一段单声部练习：先是连续有声、带颤音并有一次平滑加重的长音，
// 随后是两个实际重新起音的同名音，交界处仍有周期、没有掉到静音。
func demo() request {
	const rate = 8000
	samples := make([]int16, rate*4)
	phase := 0.0
	for i := range samples {
		t := float64(i) / rate
		envelope := 0.0
		f := 440.0
		// 长音 A4：0.10–1.70 s，颤音 1%，0.90 s 附近平滑加重约 9 dB。
		if t >= .1 && t < 1.7 {
			f = 440 * (1 + .01*math.Sin(2*math.Pi*5.5*t))
			envelope = min(1, (t-.1)/.03)
			envelope *= min(1, (1.7-t)/.03)
			envelope *= 1 + 1.8*math.Exp(-math.Pow((t-.9)/.09, 2))
		}
		// 两个重新起音的 A4：1.95–2.40 s 与 2.40–2.90 s，换弓处回落到约 -6 dB。
		if t >= 1.95 && t < 2.9 {
			f = 440 * (1 + .002*math.Sin(2*math.Pi*5*t))
			envelope = min(1, (t-1.95)/.03) * min(1, (2.9-t)/.03)
			if t > 2.38 && t < 2.4 {
				envelope *= 1 - .5*math.Pow(math.Sin(math.Pi/2*(t-2.38)/.02), 2)
			}
			if t >= 2.4 && t < 2.42 {
				envelope *= .5 + .5*math.Pow(math.Sin(math.Pi/2*(t-2.4)/.02), 2)
			}
		}
		phase += 2 * math.Pi * f / rate
		samples[i] = int16(envelope * 10000 * (math.Sin(phase) + .26*math.Sin(2*phase)))
	}
	return request{wave(samples, rate), 440, 80, 900, .74, 20}
}
