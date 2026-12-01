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
	Frames []Frame `json:"frames"`
	Notes  []Note  `json:"notes"`
	CSV    []byte  `json:"csv"`

	// Recording/channel context for the evidence player.
	Channels int     `json:"channels"`
	Rate     int     `json:"rate"`
	Duration float64 `json:"duration"`
	Marks    []Mark  `json:"marks"`
}
