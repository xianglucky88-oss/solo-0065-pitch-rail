package workbench

import (
	"encoding/binary"
	"fmt"
)

type waveChunks struct{ format, data []byte }

func chunks(w []byte) (waveChunks, error) {
	if len(w) < 12 || string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" || uint64(binary.LittleEndian.Uint32(w[4:]))+8 != uint64(len(w)) {
		return waveChunks{}, fmt.Errorf("WAV 容器无效或长度不匹配")
	}
	var out waveChunks
	for at := 12; at < len(w); {
		if len(w)-at < 8 {
			return out, fmt.Errorf("WAV 块头截断")
		}
		size := uint64(binary.LittleEndian.Uint32(w[at+4:]))
		end := uint64(at) + 8 + size
		if end+size%2 > uint64(len(w)) {
			return out, fmt.Errorf("WAV 块超过容器长度")
		}
		switch string(w[at : at+4]) {
		case "fmt ":
			if out.format == nil {
				out.format = w[at+8 : end]
			}
		case "data":
			if out.data == nil {
				out.data = w[at+8 : end]
			}
		}
		at = int(end + size%2)
	}
	return out, nil
}
