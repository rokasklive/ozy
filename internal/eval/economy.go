package eval

import (
	"context"
)

// TokenEconomyMetrics are the SPEC.md §13 token-economy numbers, computed
// deterministically from captured schemas and payloads with a documented,
// swappable estimator. The headline is the startup reduction: Ozy advertises
// two tool schemas where direct-MCP loads the entire downstream universe.
type TokenEconomyMetrics struct {
	Estimator             string  `json:"estimator"`
	DirectStartupTokens   int     `json:"directStartupTokens"`
	OzyStartupTokens      int     `json:"ozyStartupTokens"`
	StartupReductionRatio float64 `json:"startupReductionRatio"`
	DirectTokensToSuccess int     `json:"directTokensToSuccess"`
	OzyTokensToSuccess    int     `json:"ozyTokensToSuccess"`
	LargestPayloadTokens  int     `json:"largestPayloadTokens"`
	BrokerCalls           int     `json:"brokerCalls"`
}

// Representative task used for the per-task tokens-to-success measurement. The
// toolRef and arguments are fixed (not ranking-dependent) so the number reflects
// payload economy, not discovery accuracy, which the discovery family owns.
const (
	econQuery   = "search confluence wiki pages for the deployment runbook"
	econToolRef = "confluence.search_pages"
)

var econArgs = map[string]any{"query": "deployment runbook"}

// RunTokenEconomy measures startup and per-task token economy for the direct-MCP
// baseline (all downstream schemas) versus the Ozy broker path (two tools with an exact schema lookup when needed). Deterministic for a fixed corpus and estimator.
func RunTokenEconomy(ctx context.Context, corpus *Corpus, est TokenEstimator) (*TokenEconomyMetrics, error) {
	if est == nil {
		est = DefaultEstimator
	}

	directStartup := 0
	for _, t := range corpus.Catalog.Tools {
		directStartup += estimateJSON(est, toolSchemaDoc(t))
	}
	bk, err := newCorpusBroker(corpus, nil)
	if err != nil {
		return nil, err
	}
	probe, err := newMCPProbe(ctx, bk)
	if err != nil {
		return nil, err
	}
	defer probe.Close()
	definitions, err := probe.session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	ozyStartup := 0
	for _, def := range definitions.Tools {
		ozyStartup += estimateJSON(est, map[string]any{
			"name": def.Name, "description": def.Description, "inputSchema": def.InputSchema,
		})
	}
	find, err := bk.FindTool(ctx, econQuery)
	if err != nil {
		return nil, err
	}
	lookupTokens := 0
	calls := 2
	if find.Selected == nil || find.Selected.ToolRef != econToolRef || find.Selected.InputSchema == nil {
		lookup, err := bk.DescribeTool(ctx, econToolRef)
		if err != nil {
			return nil, err
		}
		calls++
		lookupTokens = estimateJSON(est, lookup)
	}
	call, cerr := bk.CallTool(ctx, econToolRef, econArgs)
	if cerr != nil {
		return nil, cerr
	}

	findTok := estimateJSON(est, find)
	callTok := estimateJSON(est, call)
	resultTok := estimateJSON(est, call.Result)

	m := &TokenEconomyMetrics{
		Estimator:             est.Name(),
		DirectStartupTokens:   directStartup,
		OzyStartupTokens:      ozyStartup,
		DirectTokensToSuccess: directStartup + resultTok,
		OzyTokensToSuccess:    ozyStartup + findTok + lookupTokens + callTok,
		LargestPayloadTokens:  max(findTok, lookupTokens, callTok),
		BrokerCalls:           calls,
	}
	if directStartup > 0 {
		m.StartupReductionRatio = 1 - float64(ozyStartup)/float64(directStartup)
	}
	return m, nil
}

// toolSchemaDoc is what an agent loads per downstream tool at startup on the
// direct-MCP path: name, description, and full input schema.
func toolSchemaDoc(t CatalogTool) map[string]any {
	return map[string]any{
		"name":        t.ToolRef,
		"description": t.Description,
		"inputSchema": t.InputSchema,
	}
}
