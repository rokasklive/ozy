package cli

import (
	"context"
	"testing"

	"github.com/rokasklive/ozy/internal/eval"
)

// TestSemanticLegSkipsWhenDisabled verifies the harness records the semantic leg
// as not-run when neither --semantic nor OZY_EVAL_SEMANTIC requests it, and the
// lexical + structural evals still produce a result. No model needed.
func TestSemanticLegSkipsWhenDisabled(t *testing.T) {
	t.Setenv("OZY_EVAL_SEMANTIC", "")
	res, err := eval.Run(context.Background(), eval.Options{Families: []string{eval.FamilyDiscovery}})
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if res.Provenance.SemanticRan {
		t.Error("semantic leg should not run when disabled")
	}
	if res.Discovery == nil || res.Discovery.Overall.N == 0 {
		t.Error("lexical discovery should still run with semantic disabled")
	}
}

// TestBundledHybridDiscoveryRelevance exercises the model used by default.
func TestBundledHybridDiscoveryRelevance(t *testing.T) {
	t.Setenv("OZY_EVAL_SEMANTIC", "")
	ctx := context.Background()
	lex, err := eval.Run(ctx, eval.Options{Families: []string{eval.FamilyDiscovery}})
	if err != nil {
		t.Fatalf("lexical Run error = %v", err)
	}
	sem, err := eval.Run(ctx, eval.Options{
		Families:        []string{eval.FamilyDiscovery},
		Semantic:        true,
		SemanticBuilder: buildEvalEmbeddings,
	})
	if err != nil {
		t.Fatalf("semantic Run error = %v", err)
	}
	if !sem.Provenance.SemanticRan {
		t.Fatal("semantic leg did not run despite being enabled (model unavailable?)")
	}
	lexTop1 := lex.Discovery.ByCategory[eval.CategorySemantic].Top1
	semTop1 := sem.Discovery.ByCategory[eval.CategorySemantic].Top1
	if semTop1 <= lexTop1 {
		t.Errorf("hybrid leg did not improve semantic top-1: lexical=%.3f hybrid=%.3f", lexTop1, semTop1)
	}
	for _, result := range []*eval.RunResult{lex, sem} {
		if got := result.Discovery.ByCategory[eval.CategoryNoMatch].NoMatchCorrectness; got != 1 {
			t.Errorf("%s matched an absent capability (correct refusal rate = %.3f)", result.Provenance.Model, got)
		}
		if got := result.Discovery.ByCategory[eval.CategoryLexical].Top1; got != 1 {
			t.Errorf("%s lexical-query top-1 = %.3f, want 1.0", result.Provenance.Model, got)
		}
	}
	if core := sem.Discovery.ByCategory[eval.CoreValidScope]; core.Top1 <= .80 || core.Top3 <= .88 {
		t.Errorf("hybrid ranking should improve on the previous core baseline: %+v", core)
	}
	if natural := sem.Discovery.ByCategory[eval.CategoryNatural]; natural.Top1 < .92 || natural.Top3 < .92 {
		t.Errorf("hybrid retrieval on natural-language probes regressed: %+v", natural)
	}
	if transfer := sem.Discovery.ByCategory[eval.CategoryTransfer]; transfer.Top1 < 1 || transfer.Top3 < 1 {
		t.Errorf("hybrid retrieval on transfer probes regressed: %+v", transfer)
	}
	if docs := sem.Discovery.ByCategory[eval.CategoryDocuments]; docs.Top1 < .94 || docs.Top3 < .94 {
		t.Errorf("hybrid retrieval on document probes regressed: %+v", docs)
	}
	if calendar := sem.Discovery.ByCategory[eval.CategoryCalendar]; calendar.Top1 < .95 || calendar.Top3 < .95 {
		t.Errorf("hybrid retrieval on calendar probes regressed: %+v", calendar)
	}
}
