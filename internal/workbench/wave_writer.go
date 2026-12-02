package workbench

import "encoding/binary"

// wavePCM 用已交织的 PCM16 小端字节（每帧 channels*2 字节）写 WAV。
func wavePCM(channels, rate int, pcm []byte) []byte {
	blockAlign := 2 * channels
	b := make([]byte, 44+len(pcm))
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1) // PCM
	le.PutUint16(b[22:], uint16(channels))
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint32(b[28:], uint32(rate*blockAlign))
	le.PutUint16(b[32:], uint16(blockAlign))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(len(pcm)))
	copy(b[44:], pcm)
	return b
}

func wave(samples []int16, rate int) []byte {
	pcm := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(v))
	}
	return wavePCM(1, rate, pcm)
}
