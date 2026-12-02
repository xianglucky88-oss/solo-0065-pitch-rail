package workbench

type request struct {
	WAV        []byte   `json:"wav"`
	A4         float64  `json:"a4"`
	Low        float64  `json:"low"`
	High       float64  `json:"high"`
	Threshold  float64  `json:"threshold"`
	HopMS      int      `json:"hopMs"`
	Calibrated bool     `json:"calibrated"`
	Anchors    []Anchor `json:"anchors"`
}
type result struct {
	Frames     []Frame  `json:"frames"`
	Notes      []Note   `json:"notes"`
	CSV        []byte   `json:"csv"`
	Calibrated bool     `json:"calibrated"`
	Anchors    []Anchor `json:"anchors"`
	NominalHz  int      `json:"nominalHz"`
}
