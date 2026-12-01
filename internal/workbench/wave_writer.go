package workbench

import "encoding/binary"

func wave(samples []int16, rate int) []byte {
	return waveChannels([][]int16{samples}, rate)
}

// waveChannels encodes one or two interleaved PCM16 channels as a WAV byte
// slice. Every channel must have the same number of samples.
func waveChannels(channels [][]int16, rate int) []byte {
	ch := len(channels)
	frames := len(channels[0])
	dataLen := frames * ch * 2
	b := make([]byte, 44+dataLen)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1) // PCM
	le.PutUint16(b[22:], uint16(ch))
	le.PutUint32(b[24:], uint32(rate))
	le.PutUint32(b[28:], uint32(rate*ch*2))
	le.PutUint16(b[32:], uint16(ch*2))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(dataLen))
	for i := 0; i < frames; i++ {
		for c := 0; c < ch; c++ {
			le.PutUint16(b[44+(i*ch+c)*2:], uint16(channels[c][i]))
		}
	}
	return b
}
