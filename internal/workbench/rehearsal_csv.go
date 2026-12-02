package workbench

import (
	"bytes"
	"encoding/csv"
	"strconv"
)

// rehearsalCSV 输出逐帧下载：可核对有原声的分析帧中心来自哪一段、该段零基帧号；
// 录到的静音同样标注来源，缺录处来源列留空。
func rehearsalCSV(frames []RehearsalFrame) []byte {
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"frame", "seconds", "clip", "srcFrame", "hz", "note", "cents", "confidence", "status"})
	for _, f := range frames {
		status := "missing"
		if f.HasSource {
			switch {
			case f.MIDINote != nil:
				status = "pitch"
			case f.Silent:
				status = "silence"
			default:
				status = "source"
			}
		}
		row := []string{
			itoa(f.Frame), fmtFloat(f.Time, 3), f.ClipID, "",
			"", f.Note, "", fmtFloat(f.Confidence, 4), status,
		}
		if f.HasSource {
			row[3] = itoa(f.SourceFrame)
		}
		if f.Hz != nil {
			row[4] = fmtFloat(*f.Hz, 3)
		}
		if f.Cents != nil {
			row[6] = fmtFloat(*f.Cents, 2)
		}
		_ = w.Write(row)
	}
	w.Flush()
	return buffer.Bytes()
}

func itoa(n int) string {
	if n < 0 {
		return ""
	}
	return strconv.Itoa(n)
}
