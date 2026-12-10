package search

import (
	"context"
	"sort"
)

// Find retrieves lexical and semantic evidence and ranks tools by a blend of
// the component scores. Provider and operation checks apply before suggestion.
func (e *Engine) Find(ctx context.Context, query string) (*Ranking, error) {
	tools, err := e.store.Tools(ctx)
	if err != nil {
		return nil, err
	}
	intent := parseIntent(query, tools)
	ranking := &Ranking{Entries: rankTools(intent.lexicalText, tools)}
	byRef := make(map[string]int, len(ranking.Entries))
	refs := make([]string, 0, len(ranking.Entries))
	for i := range ranking.Entries {
		entry := &ranking.Entries[i]
		entry.Incompatible = !intent.compatible(entry.Tool)
		if !entry.Incompatible {
			byRef[entry.Tool.ToolRef] = i
			refs = append(refs, entry.Tool.ToolRef)
		}
	}

	if e.semantic != nil && e.semantic.Available() {
		ranking.SemanticAvailable = true
		if len(byRef) > 0 && intent.text != "" {
			hits, err := e.semantic.Query(ctx, intent.text, len(refs), Filter{ToolRefs: refs})
			if err != nil || hits == nil {
				ranking.SemanticDegraded = true
			}
			for _, hit := range hits {
				if pos, ok := byRef[hit.ToolRef]; ok {
					entry := &ranking.Entries[pos]
					entry.SemanticScore = hit.Score
					if entry.LexicalScore == 0 && hit.Score >= SemanticRelevanceFloor {
						entry.Reason = "Semantic match to indexed tool metadata"
					}
				}
			}
		}
	}
	hybrid := ranking.SemanticAvailable && !ranking.SemanticDegraded && intent.text != ""
	for i := range ranking.Entries {
		entry := &ranking.Entries[i]
		entry.FusedScore = normalizeLexical(entry.LexicalScore)
		if hybrid {
			entry.FusedScore = blendScores(entry.LexicalScore, entry.SemanticScore)
		}
	}
	sort.SliceStable(ranking.Entries, func(i, j int) bool {
		a, b := &ranking.Entries[i], &ranking.Entries[j]
		if a.Incompatible != b.Incompatible {
			return !a.Incompatible
		}
		return a.FusedScore > b.FusedScore
	})
	return ranking, nil
}
