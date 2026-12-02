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
	Frames   []Frame  `json:"frames"`
	Notes    []Note   `json:"notes"`
	Regions  []Region `json:"regions"`
	CSV      []byte   `json:"csv"`
	Duration float64  `json:"duration,omitempty"`
}

// PlayRange 是一段可直接复听的原声区间（秒，相对录音起点）。
type PlayRange struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Label string  `json:"label,omitempty"`
}

// Region 描述一个按原声切出的证据段：已确认音符，或证据不足的候选低音段。
type Region struct {
	ID              string      `json:"id"`
	Kind            string      `json:"kind"`   // note | evidence
	Status          string      `json:"status"` // confirmed | insufficient
	Label           string      `json:"label,omitempty"`
	Start           float64     `json:"start"`
	End             float64     `json:"end"`
	Hz              *float64    `json:"hz,omitempty"`
	MIDINote        *int        `json:"midi,omitempty"`
	Cents           *float64    `json:"cents,omitempty"`
	Confidence      float64     `json:"confidence"`
	EvidenceMs      float64     `json:"evidenceMs"`
	RequiredMs      float64     `json:"requiredMs,omitempty"`
	Reason          string      `json:"reason,omitempty"`
	CandidateRanges []PlayRange `json:"candidateRanges,omitempty"`
}
