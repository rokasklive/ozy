package eval

import (
	"context"
	"slices"
	"sort"
	"testing"

	"github.com/rokasklive/ozy/evals"
	"github.com/rokasklive/ozy/internal/embedding"
	"github.com/rokasklive/ozy/internal/search"
)

func TestScoreBlendAgainstGuardedRRF(t *testing.T) {
	ctx := context.Background()
	corpus, err := Load(evals.Data())
	if err != nil {
		t.Fatal(err)
	}
	store, err := corpus.Store()
	if err != nil {
		t.Fatal(err)
	}
	model := embedding.New(store, "")
	defer model.Close()
	engine := search.New(store, model)

	var blend, rrf discoveryAcc
	for _, c := range corpus.Discovery {
		ranking, err := engine.Find(ctx, c.Intent)
		if err != nil {
			t.Fatal(err)
		}
		if !ranking.SemanticAvailable || ranking.SemanticDegraded {
			t.Fatalf("bundled model unavailable for %q", c.Intent)
		}
		recordRanking(&blend, search.Decide(ranking), c)
		recordRanking(&rrf, search.Decide(rankWithRRF(ranking)), c)
	}

	got, baseline := blend.metrics(), rrf.metrics()
	t.Logf("blend top-1 %d/%d, top-3 %d/%d, false matches %d/%d",
		blend.top1, blend.matchN, blend.top3, blend.matchN, blend.nmN-blend.nmRight, blend.nmN)
	t.Logf("guarded RRF top-1 %d/%d, top-3 %d/%d, false matches %d/%d",
		rrf.top1, rrf.matchN, rrf.top3, rrf.matchN, rrf.nmN-rrf.nmRight, rrf.nmN)
	if got.Top1 <= baseline.Top1 || got.Top3 < baseline.Top3 || got.NoMatchCorrectness != 1 {
		t.Fatalf("want blended top-1 gain, top-3 parity or improvement, and every refusal")
	}
}

func recordRanking(acc *discoveryAcc, d *search.Decision, c DiscoveryCase) {
	if c.Category == CategoryNoMatch {
		acc.addNoMatch(d.Verdict == search.DecisionNoGoodMatch)
		return
	}
	refs := make([]string, len(d.Matches))
	for i, match := range d.Matches {
		refs[i] = match.Tool.ToolRef
	}
	acc.addMatchable(firstAcceptableRank(refs, c.Acceptable))
}

// Changing only the ordering isolates the effect of replacing RRF. Keep the
// current vectors, lexical scores, provider and action checks, and floors.
func rankWithRRF(ranking *search.Ranking) *search.Ranking {
	const k = 60.0
	entries := slices.Clone(ranking.Entries)
	votes := make(map[string]float64, len(entries))
	for _, component := range []func(search.RankedEntry) float64{
		func(e search.RankedEntry) float64 { return e.LexicalScore },
		func(e search.RankedEntry) float64 { return e.SemanticScore },
	} {
		sort.Slice(entries, func(i, j int) bool {
			a, b := component(entries[i]), component(entries[j])
			if a == b {
				return entries[i].Tool.ToolRef < entries[j].Tool.ToolRef
			}
			return a > b
		})
		rank := 0
		for _, e := range entries {
			if !e.Incompatible && component(e) > 0 {
				rank++
				votes[e.Tool.ToolRef] += 1 / (k + float64(rank))
			}
		}
	}
	for i := range entries {
		entries[i].FusedScore = votes[entries[i].Tool.ToolRef]
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].FusedScore > entries[j].FusedScore
	})
	return &search.Ranking{Entries: entries}
}
