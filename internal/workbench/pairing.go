package workbench

// noteMatch is an order-preserving correspondence between a note in the
// first take and a note in the second take. Both indices refer to positions
// in the analysed note lists, not to pitch names.
type noteMatch struct {
	A int `json:"a"`
	B int `json:"b"`
}

type pairOption struct {
	Matches  []noteMatch `json:"matches"`
	OmittedA []int       `json:"omittedA"`
	OmittedB []int       `json:"omittedB"`
}

// alignResult carries whether enumeration stopped early, so the message can
// say "at least" instead of claiming an exact count.
type alignResult struct {
	Options   []pairOption
	Truncated bool
}

// alignNotes returns every distinct maximum-cardinality order-preserving
// correspondence between two note label sequences. A note may be skipped
// on either side, so omissions never force the remaining notes out of order.
// Multiple results mean the recording itself cannot decide the pairing.
func alignNotes(a, b []string) alignResult {
	n, m := len(a), len(b)
	suffix := make([][]int, n+1)
	for i := range suffix {
		suffix[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := max(suffix[i+1][j], suffix[i][j+1])
			if a[i] == b[j] {
				best = max(best, 1+suffix[i+1][j+1])
			}
			suffix[i][j] = best
		}
	}
	if suffix[0][0] == 0 {
		return alignResult{Options: []pairOption{completion(nil, n, m)}}
	}
	out := []pairOption{}
	const limit = 200
	overflow := false
	var walk func(i, j int, picked []noteMatch)
	walk = func(i, j int, picked []noteMatch) {
		if overflow {
			return
		}
		remaining := suffix[i][j]
		if remaining == 0 {
			out = append(out, completion(picked, n, m))
			if len(out) > limit {
				overflow = true
			}
			return
		}
		for p := i; p < n; p++ {
			for q := j; q < m; q++ {
				if a[p] != b[q] || 1+suffix[p+1][q+1] != remaining {
					continue
				}
				next := make([]noteMatch, len(picked)+1)
				copy(next, picked)
				next[len(picked)] = noteMatch{p, q}
				walk(p+1, q+1, next)
				if overflow {
					return
				}
			}
		}
	}
	walk(0, 0, nil)
	if overflow {
		out = out[:limit]
	}
	return alignResult{Options: out, Truncated: overflow}
}

func completion(matches []noteMatch, n, m int) pairOption {
	usedA := make([]bool, n)
	usedB := make([]bool, m)
	for _, pair := range matches {
		usedA[pair.A] = true
		usedB[pair.B] = true
	}
	omittedA := []int{}
	omittedB := []int{}
	for i := range usedA {
		if !usedA[i] {
			omittedA = append(omittedA, i)
		}
	}
	for i := range usedB {
		if !usedB[i] {
			omittedB = append(omittedB, i)
		}
	}
	if matches == nil {
		matches = []noteMatch{}
	}
	return pairOption{matches, omittedA, omittedB}
}

// applyMapping validates a user-supplied correspondence. Order is required on
// both sides, but pitch labels are intentionally not re-checked: a correction
// may deliberately pair notes whose estimated labels disagree.
func applyMapping(mapping [][2]int, n, m int) (pairOption, error) {
	seenA := make([]bool, n)
	seenB := make([]bool, m)
	matches := make([]noteMatch, 0, len(mapping))
	lastA, lastB := -1, -1
	for _, pair := range mapping {
		a, b := pair[0], pair[1]
		if a < 0 || a >= n || b < 0 || b >= m {
			return pairOption{}, pairError("对应关系超出音符编号范围")
		}
		if seenA[a] || seenB[b] {
			return pairOption{}, pairError("同一音符不能在对应关系中重复出现")
		}
		if a <= lastA || b <= lastB {
			return pairOption{}, pairError("对应关系必须保持两遍的音符顺序")
		}
		seenA[a], seenB[b] = true, true
		lastA, lastB = a, b
		matches = append(matches, noteMatch{a, b})
	}
	return completion(matches, n, m), nil
}

type pairError string

func (e pairError) Error() string { return string(e) }
