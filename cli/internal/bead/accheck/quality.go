package accheck

// DefaultACQualityMinScore is the default fraction of AC items that must be
// mechanically classifiable (non-prose) for the pre-claim quality gate to pass.
const DefaultACQualityMinScore = 0.5

// ACQualityItem holds the classification of one parsed AC line.
type ACQualityItem struct {
	AC         int    `json:"ac"`
	Text       string `json:"text"`
	Kind       string `json:"kind"`
	Verifiable bool   `json:"verifiable"`
}

// ACQualityResult is the verifiability assessment of a bead's acceptance text.
// Score = VerifiableCount / Total; PassesThreshold = Score >= Threshold.
type ACQualityResult struct {
	Score           float64         `json:"score"`
	VerifiableCount int             `json:"verifiable_count"`
	ProseCount      int             `json:"prose_count"`
	Total           int             `json:"total"`
	Items           []ACQualityItem `json:"items"`
	PassesThreshold bool            `json:"passes_threshold"`
	Threshold       float64         `json:"threshold"`
}

// CheckACQuality parses acceptance text and computes a verifiability score.
// verifiable_count = items classified as test-name | symbol | negative |
// build-gate | mechanical. score = verifiable_count / total; 0 when total == 0.
func CheckACQuality(acceptance string, threshold float64) ACQualityResult {
	items := ParseAcceptance(acceptance)
	total := len(items)
	result := ACQualityResult{
		Threshold: threshold,
		Total:     total,
		Items:     make([]ACQualityItem, 0, total),
	}
	if total == 0 {
		// No ACs to evaluate: pass vacuously. The gate targets beads that have
		// acceptance criteria but those criteria are all prose; absence of ACs
		// is a separate quality signal handled by other checks.
		result.PassesThreshold = true
		return result
	}
	for _, item := range items {
		verifiable := item.Kind != KindProse
		result.Items = append(result.Items, ACQualityItem{
			AC:         item.AC,
			Text:       item.Text,
			Kind:       string(item.Kind),
			Verifiable: verifiable,
		})
		if verifiable {
			result.VerifiableCount++
		} else {
			result.ProseCount++
		}
	}
	result.Score = float64(result.VerifiableCount) / float64(total)
	result.PassesThreshold = result.Score >= threshold
	return result
}
