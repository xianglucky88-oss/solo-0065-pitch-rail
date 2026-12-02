package workbench

type request struct {
	WAV       []byte  `json:"wav"`
	A4        float64 `json:"a4"`
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Threshold float64 `json:"threshold"`
	HopMS     int     `json:"hopMs"`
}
type result struct {
	Frames       []Frame            `json:"frames"`
	Notes        []Note             `json:"notes"`
	CSV          []byte             `json:"csv"`
	A4           float64            `json:"a4"`
	Rate         int                `json:"rate"`
	Channels     int                `json:"channels"`
	Duration     float64            `json:"duration"`
	Reference    []ReferenceSegment `json:"reference"`
	ReferenceWAV []byte             `json:"referenceWav"`
}
