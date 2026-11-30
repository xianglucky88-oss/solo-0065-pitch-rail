package workbench

import (
	"encoding/binary"
	"fmt"
)

type waveFormat struct{ channels, rate int }

func format(c waveChunks) (waveFormat, error) {
	b := c.format
	le := binary.LittleEndian
	if len(b) < 16 || le.Uint16(b) != 1 || le.Uint16(b[14:]) != 16 {
		return waveFormat{}, fmt.Errorf("只支持 PCM16 WAV")
	}
	ch, rate := int(le.Uint16(b[2:])), int(le.Uint32(b[4:]))
	stride := 2 * ch
	if ch < 1 || ch > 2 || rate < 8000 || rate > 48000 || int(le.Uint16(b[12:])) != stride || int(le.Uint32(b[8:])) != rate*stride || len(c.data)%stride != 0 || len(c.data) < rate*stride/10 || len(c.data) > 12*rate*stride {
		return waveFormat{}, fmt.Errorf("支持 1–2 声道、8–48 kHz、0.1–12 秒的完整采样帧")
	}
	return waveFormat{ch, rate}, nil
}
