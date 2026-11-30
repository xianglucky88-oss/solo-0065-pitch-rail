package workbench

import (
	"bytes"
	"encoding/csv"
	"strconv"
)

func export(frames []Frame) []byte {
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"seconds", "hz", "confidence", "note", "cents"})
	for _, f := range frames {
		row := []string{fmtFloat(f.Time, 3), "", fmtFloat(f.Confidence, 4), "", ""}
		if f.Hz != nil {
			row[1] = fmtFloat(*f.Hz, 3)
			row[3] = noteName(*f.MIDINote)
			row[4] = fmtFloat(*f.Cents, 2)
		}
		_ = w.Write(row)
	}
	w.Flush()
	return buffer.Bytes()
}
func fmtFloat(x float64, p int) string { return strconv.FormatFloat(x, 'f', p, 64) }
