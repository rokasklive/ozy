package eval

import (
	"context"
	"fmt"
	"slices"

	"github.com/rokasklive/ozy/internal/search"
)

// HygieneFinding flags a semantic intent whose expected tool qualifies first
// in the lexical-only search.
type HygieneFinding struct {
	Intent   string `json:"intent"`
	Category string `json:"category"`
	Issue    string `json:"issue"`
}

// Hygiene runs the lexical-only baseline over the corpus and returns findings
// where a semantic-paraphrase intent is already won at rank 1 by lexical search.
// It keeps the "semantic" gold set honest: a genuine semantic case must give the
// semantic leg something to do. Returns an error only if the engine fails.
func Hygiene(corpus *Corpus) ([]HygieneFinding, error) {
	store, err := corpus.Store()
	if err != nil {
		return nil, err
	}
	engine := search.New(store, nil) // lexical only by construction
	ctx := context.Background()

	var findings []HygieneFinding
	for _, c := range corpus.Discovery {
		if c.Category != CategorySemantic {
			continue
		}
		ranking, err := engine.Find(ctx, c.Intent)
		if err != nil {
			return nil, err
		}
		selected := search.Decide(ranking).Selected
		if selected != nil && slices.Contains(c.Acceptable, selected.Tool.ToolRef) {
			findings = append(findings, HygieneFinding{
				Intent:   c.Intent,
				Category: c.Category,
				Issue:    fmt.Sprintf("lexical-only search already qualifies an acceptable tool at rank one (%s)", selected.Tool.ToolRef),
			})
		}
	}
	return findings, nil
}
