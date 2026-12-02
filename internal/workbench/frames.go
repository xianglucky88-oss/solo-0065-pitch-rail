package workbench

type Frame struct {
	Time       float64  `json:"time"`
	Hz         *float64 `json:"hz"`
	MIDINote   *int     `json:"midi"`
	Cents      *float64 `json:"cents"`
	Confidence float64  `json:"confidence"`
	// Status 为 voiced（本格有音高判定）、silence（本格为静音）或
	// insufficient（落在证据不足的候选段内，不给音高）。
	Status string `json:"status,omitempty"`
	// EvidenceMs 是本格判定实际使用的干净证据长度（毫秒）。
	EvidenceMs float64 `json:"evidenceMs,omitempty"`
}

func analyze(samples []float64, r request) []Frame {
	return plan(samples, r).Frames
}
