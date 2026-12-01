package workbench

import (
	"bytes"
	"encoding/csv"
	"strconv"
)

func export(frames []Frame) []byte {
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"seconds", "hz", "confidence", "note", "cents", "channel", "flag"})
	for _, f := range frames {
		row := []string{fmtFloat(f.Time, 3), "", fmtFloat(f.Confidence, 4), "", "", f.Channel, f.Flag}
		if f.Hz != nil {
			row[1] = fmtFloat(*f.Hz, 3)
			row[3] = noteName(*f.MIDINote)
			row[4] = fmtFloat(*f.Cents, 2)
		}
		if f.Review && row[6] == "" {
			row[6] = "review"
		}
		_ = w.Write(row)
	}
	w.Flush()
	return buffer.Bytes()
}
func fmtFloat(x float64, p int) string { return strconv.FormatFloat(x, 'f', p, 64) }
