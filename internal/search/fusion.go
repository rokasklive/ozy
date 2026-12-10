package search

import (
	"fmt"
	"sort"
)

// Tunable fusion parameters — conservative defaults, calibrated by evals.
const (
	// LexSatK is the saturation constant for lexical score → [0,1] mapping.
	LexSatK = 6.0

	// LexicalRelevanceFloor is the minimum normalized lexical score for the
	// top tool to count as a "real" match. A score of about 3.23 clears this floor.
	LexicalRelevanceFloor = 0.35

	// SemanticRelevanceFloor is the minimum cosine similarity for the top
	// tool to count as a "real" match on the semantic leg alone. Cosine is
	// in [-1, 1]. This floor is calibrated against Ozy’s bundled BGE model.
	SemanticRelevanceFloor = 0.57

	// SeparationMargin is the smallest meaningful gap between blended scores.
	SeparationMargin = 0.015

	// HighConfidenceThreshold applies when both retrieval signals qualify.
	HighConfidenceThreshold = 0.70
	semanticWeight          = 0.80
)

// normalizeLexical maps a raw BM25 score to [0,1] using saturating transform s/(s+k).
func normalizeLexical(score float64) float64 {
	if score <= 0 {
		return 0
	}
	return score / (score + LexSatK)
}

// BGE cosine and saturated BM25 use different scales. Anchor the semantic
// score to the observed range before interpolating, keeping the eligibility
// floors independent from ordering.
func blendScores(lexical, cosine float64) float64 {
	semantic := max(0, min(1, (cosine-0.45)/0.35))
	return (1-semanticWeight)*normalizeLexical(lexical) + semanticWeight*semantic
}

// Decision values for the ranking outcome.
const (
	DecisionUse          = "use"
	DecisionAmbiguous    = "ambiguous"
	DecisionNoGoodMatch  = "no_good_match"
	DecisionCatalogEmpty = "catalog_empty"
)

// Decision is the broker-facing result derived from a Ranking.
type Decision struct {
	Verdict    string
	Selected   *RankedEntry
	RunnerUp   *RankedEntry
	Confidence string
	Matches    []*RankedEntry
}

// Decide filters weak matches before selecting a tool or asking the agent to
// disambiguate. Ranking scores provide ordering, with independent eligibility checks.
func Decide(ranking *Ranking) *Decision {
	if len(ranking.Entries) == 0 {
		return &Decision{Verdict: DecisionCatalogEmpty}
	}

	d := &Decision{Verdict: DecisionNoGoodMatch}
	for i := range ranking.Entries {
		entry := &ranking.Entries[i]
		if !entry.Incompatible && passesComponentFloor(entry) {
			d.Matches = append(d.Matches, entry)
		}
	}
	if len(d.Matches) == 0 {
		return d
	}
	d.Selected = d.Matches[0]
	if len(d.Matches) > 1 {
		d.RunnerUp = d.Matches[1]
		if d.Selected.FusedScore-d.RunnerUp.FusedScore < SeparationMargin {
			d.Verdict = DecisionAmbiguous
			return d
		}
	}
	d.Verdict = DecisionUse
	d.Confidence = "medium"
	if d.Selected.FusedScore >= HighConfidenceThreshold &&
		normalizeLexical(d.Selected.LexicalScore) >= LexicalRelevanceFloor && d.Selected.SemanticScore >= SemanticRelevanceFloor {
		d.Confidence = "high"
	}
	return d
}

// passesComponentFloor returns true if the entry clears either the lexical
// relevance floor or the semantic cosine floor.
func passesComponentFloor(e *RankedEntry) bool {
	return normalizeLexical(e.LexicalScore) >= LexicalRelevanceFloor ||
		e.SemanticScore >= SemanticRelevanceFloor
}

// formatDecision produces a human-readable reason for the decision.
func formatDecision(d *Decision, query string) string {
	switch d.Verdict {
	case DecisionUse:
		return fmt.Sprintf("Best indexed tool for %s.", query)
	case DecisionAmbiguous:
		if d.Selected != nil && d.RunnerUp != nil {
			return fmt.Sprintf("Multiple tools match %q — top two are too close to separate confidently.", query)
		}
		return fmt.Sprintf("Multiple matches for %q with low separation.", query)
	case DecisionNoGoodMatch:
		return fmt.Sprintf("No indexed tool strongly matches %q.", query)
	case DecisionCatalogEmpty:
		return "The catalog has no indexed tools."
	default:
		return "Unknown decision."
	}
}

// sortedEntries returns entries sorted by fused score descending.
func sortedEntries(entries []RankedEntry) []RankedEntry {
	sorted := make([]RankedEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].FusedScore > sorted[j].FusedScore })
	return sorted
}
