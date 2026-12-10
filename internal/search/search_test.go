package search

import (
	"context"
	"strings"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
)

// storeWithTools returns an in-memory store pre-populated with test tools.
func storeWithTools(t *testing.T, tools []catalog.Tool) catalog.Store {
	t.Helper()
	store := catalog.NewMemory()
	for _, tool := range tools {
		if err := store.PutTool(context.Background(), tool); err != nil {
			t.Fatalf("PutTool(%s) = %v", tool.ToolRef, err)
		}
	}
	return store
}

func TestEngine_Find_RankingOrdersByLexicalRelevance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{
			ToolRef:            "jira.search_issues",
			ServerID:           "jira",
			DownstreamToolName: "search_issues",
			Title:              "Search Jira Issues",
			Description:        "Search for issues in Jira using JQL",
		},
		{
			ToolRef:            "atlassian.confluence_search",
			ServerID:           "atlassian",
			DownstreamToolName: "confluence_search",
			Title:              "Search Confluence",
			Description:        "Search Confluence wiki pages for internal documentation",
		},
		{
			ToolRef:            "github.search_code",
			ServerID:           "github",
			DownstreamToolName: "search_code",
			Title:              "Search GitHub Code",
			Description:        "Find code across GitHub repositories",
		},
		{
			ToolRef:            "slack.send_message",
			ServerID:           "slack",
			DownstreamToolName: "send_message",
			Title:              "Send Slack Message",
			Description:        "Send a message to a Slack channel",
		},
	})

	engine := New(store, nil)
	ranking, err := engine.Find(ctx, "search confluence wiki")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if len(ranking.Entries) < 3 {
		t.Fatalf("Find() returned %d entries, want at least 3", len(ranking.Entries))
	}

	top := ranking.Entries[0]
	if !strings.Contains(top.Tool.ToolRef, "confluence") {
		t.Errorf("top entry = %s, want confluence_search", top.Tool.ToolRef)
	}
	if top.LexicalScore <= 0 {
		t.Errorf("top lexical score = %v, want > 0", top.LexicalScore)
	}
}

func TestEngine_Find_IncludesMatchedTermsAndFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{
			ToolRef:            "atlassian.confluence_search",
			ServerID:           "atlassian",
			DownstreamToolName: "confluence_search",
			Title:              "Search Confluence",
			Description:        "Search Confluence wiki pages for internal documentation",
			CapabilityText:     []string{"wiki", "confluence"},
		},
	})

	engine := New(store, nil)
	ranking, err := engine.Find(ctx, "search confluence")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if len(ranking.Entries) == 0 {
		t.Fatal("Find() returned no entries")
	}

	e := ranking.Entries[0]
	if len(e.MatchedTerms) == 0 {
		t.Error("matched terms empty, want at least one matched term")
	}
	if len(e.TopContributingFields) == 0 {
		t.Error("top contributing fields empty")
	}
	if e.Reason == "" {
		t.Error("reason empty")
	}
	if strings.ToLower(e.Reason) == "search confluence" {
		t.Errorf("reason %q echoes the query, should name matched terms", e.Reason)
	}
}

func TestEngine_Find_EmptyCatalogReturnsNoEntries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := catalog.NewMemory()
	engine := New(store, nil)
	ranking, err := engine.Find(ctx, "anything")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if len(ranking.Entries) != 0 {
		t.Errorf("entries = %d, want 0 for empty catalog", len(ranking.Entries))
	}
}

func TestEngine_Find_FieldBoostsToolRefOverDescription(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{
			ToolRef:            "xyz.obscure",
			ServerID:           "xyz",
			DownstreamToolName: "obscure",
			Title:              "Widget",
			Description:        "keywordmatch here",
		},
		{
			ToolRef:            "keywordmatch.service",
			ServerID:           "svc",
			DownstreamToolName: "service",
			Title:              "Something",
			Description:        "other things",
		},
	})

	engine := New(store, nil)
	ranking, err := engine.Find(ctx, "keywordmatch")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if len(ranking.Entries) < 2 {
		t.Fatalf("entries = %d, want at least 2", len(ranking.Entries))
	}
	top := ranking.Entries[0]
	if top.Tool.ToolRef != "keywordmatch.service" {
		t.Errorf("top toolRef = %s, want keywordmatch.service (toolRef boost > description)", top.Tool.ToolRef)
	}
}

func TestEngine_Find_ScoresAreDifferentForDifferentQueries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{
			ToolRef:            "github.search_code",
			ServerID:           "github",
			DownstreamToolName: "search_code",
			Title:              "GitHub Code Search",
			Description:        "Find code across GitHub repositories",
		},
		{
			ToolRef:            "slack.send_message",
			ServerID:           "slack",
			DownstreamToolName: "send_message",
			Title:              "Send Message",
			Description:        "Send slack messages",
		},
	})

	engine := New(store, nil)

	r1, _ := engine.Find(ctx, "github code search")
	r2, _ := engine.Find(ctx, "slack message")

	if len(r1.Entries) == 0 || len(r2.Entries) == 0 {
		t.Fatal("empty results")
	}
	if !strings.Contains(strings.ToLower(r1.Entries[0].Tool.ToolRef), "github") {
		t.Errorf("top for github query = %s, want github", r1.Entries[0].Tool.ToolRef)
	}
	if !strings.Contains(strings.ToLower(r2.Entries[0].Tool.ToolRef), "slack") {
		t.Errorf("top for slack query = %s, want slack", r2.Entries[0].Tool.ToolRef)
	}
}

// fakeSemantic is a configurable Semantic provider used to test hybrid ordering,
// component-floor gating, and degradation.
type fakeSemantic struct {
	hits      []SemanticHit
	available bool
	err       error
}

func (f *fakeSemantic) Query(_ context.Context, _ string, _ int, _ Filter) ([]SemanticHit, error) {
	return f.hits, f.err
}

func (f *fakeSemantic) Available() bool { return f.available }

func TestEngine_Find_LexicalOnlyWhenSemanticUnavailable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "a.search", ServerID: "a", DownstreamToolName: "search", Title: "Search", Description: "search tool"},
		{ToolRef: "b.other", ServerID: "b", DownstreamToolName: "other", Title: "Other", Description: "other tool"},
	})
	sem := &fakeSemantic{available: false}
	engine := New(store, sem)
	ranking, err := engine.Find(ctx, "search")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if ranking.SemanticAvailable {
		t.Error("SemanticAvailable should be false when provider reports unavailable")
	}
	if len(ranking.Entries) < 2 {
		t.Fatal("not enough entries")
	}
}

func TestEngine_Find_PerQuerySemanticFailureDegradesToLexical(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "a.search", ServerID: "a", DownstreamToolName: "search", Title: "Search", Description: "search tool"},
	})
	sem := &fakeSemantic{available: true, err: context.DeadlineExceeded}
	engine := New(store, sem)
	ranking, err := engine.Find(ctx, "search")
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	if !ranking.SemanticAvailable {
		t.Error("SemanticAvailable should be true (provider is up)")
	}
	if !ranking.SemanticDegraded {
		t.Error("SemanticDegraded should be true (this query failed)")
	}
	if len(ranking.Entries) == 0 {
		t.Fatal("should still rank lexically")
	}
}

func TestEngineBlendsScoreGaps(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "a.search_alpha", ServerID: "a", DownstreamToolName: "search_alpha", Title: "Search alpha"},
		{ToolRef: "b.search_beta", ServerID: "b", DownstreamToolName: "search_beta", Title: "Search beta", Description: "Search alpha."},
	})
	for _, tc := range []struct {
		name, want       string
		lexicalTopCosine float64
	}{
		{name: "strong lexical match breaks near semantic tie", want: "a.search_alpha", lexicalTopCosine: 0.695},
		{name: "large semantic gap outweighs lexical advantage", want: "b.search_beta", lexicalTopCosine: 0.45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sem := &fakeSemantic{available: true, hits: []SemanticHit{
				{ToolRef: "b.search_beta", Score: 0.70},
				{ToolRef: "a.search_alpha", Score: tc.lexicalTopCosine},
			}}
			ranking, err := New(store, sem).Find(context.Background(), "search alpha")
			if err != nil {
				t.Fatal(err)
			}
			if !ranking.SemanticAvailable || ranking.SemanticDegraded || len(ranking.Entries) != 2 {
				t.Fatalf("unexpected ranking: %+v", ranking)
			}
			if got := ranking.Entries[0].Tool.ToolRef; got != tc.want {
				t.Errorf("top = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestDecide_UseDecision(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "Best Match", Description: "matches perfectly"},
		{ToolRef: "b.tool2", Title: "Runner Up", Description: "somewhat related"},
	}
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 80, FusedScore: 0.80, Reason: "matched perfectly"},
		{Tool: tools[1], LexicalScore: 5, FusedScore: 0.45, Reason: "somewhat related"},
	}
	ranking := &Ranking{Entries: entries}
	d := Decide(ranking)
	if d.Verdict != DecisionUse {
		t.Fatalf("verdict = %s, want use", d.Verdict)
	}
	if d.Selected == nil {
		t.Fatal("selected is nil")
	}
	if d.Selected.Tool.ToolRef != "a.tool1" {
		t.Errorf("selected = %s, want a.tool1", d.Selected.Tool.ToolRef)
	}
	if d.RunnerUp == nil {
		t.Fatal("runner-up is nil")
	}
	if d.RunnerUp.Tool.ToolRef != "b.tool2" {
		t.Errorf("runner-up = %s, want b.tool2", d.RunnerUp.Tool.ToolRef)
	}
	if d.Confidence == "" {
		t.Error("confidence should be set")
	}
}

func TestDecide_AmbiguousDecision(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "First"},
		{ToolRef: "b.tool2", Title: "Second"},
	}
	// Two entries with exactly equal blended scores (gap = 0): always ambiguous.
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 50, FusedScore: 0.0328, Reason: "match a"},
		{Tool: tools[1], LexicalScore: 49, FusedScore: 0.0328, Reason: "match b"},
	}
	ranking := &Ranking{Entries: entries}
	d := Decide(ranking)
	if d.Verdict != DecisionAmbiguous {
		t.Fatalf("verdict = %s, want ambiguous (gap = 0)", d.Verdict)
	}
	if d.Selected == nil || d.RunnerUp == nil {
		t.Fatal("both selected and runner-up must be set for ambiguous")
	}
}

func TestDecide_NoGoodMatch_ComponentFloorBelow(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "Some Tool"},
	}
	// Lexical score 0.5 -> normalize = 0.5/(0.5+6) ≈ 0.077, below floor 0.35.
	// Semantic score 0.1, below cosine floor 0.57.
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 0.5, SemanticScore: 0.1, FusedScore: 0.032, Reason: "weak"},
	}
	d := Decide(&Ranking{Entries: entries})
	if d.Verdict != DecisionNoGoodMatch {
		t.Fatalf("verdict = %s, want no_good_match (both component floors below)", d.Verdict)
	}
}

func TestDecide_LexicalFloorPasses(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "Strong Lexical"},
	}
	// Lexical score 20 -> normalize = 20/26 ≈ 0.77, above floor 0.35.
	// Even with no semantic score, should pass the floor.
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 20, FusedScore: 0.032, Reason: "strong"},
	}
	d := Decide(&Ranking{Entries: entries})
	if d.Verdict != DecisionUse {
		t.Fatalf("verdict = %s, want use (lexical floor passes)", d.Verdict)
	}
}

func TestDecide_SemanticFloorPasses(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "No Lexical Match"},
	}
	// Weak lexical (0.5 -> 0.077, below floor) BUT strong semantic (0.7, above
	// 0.57 cosine floor). Should pass via the OR clause.
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 0.5, SemanticScore: 0.7, FusedScore: 0.032, Reason: "semantic match"},
	}
	d := Decide(&Ranking{Entries: entries})
	if d.Verdict != DecisionUse {
		t.Fatalf("verdict = %s, want use (semantic cosine floor passes)", d.Verdict)
	}
}

func TestDecide_CatalogEmptyDecision(t *testing.T) {
	t.Parallel()
	d := Decide(&Ranking{Entries: nil})
	if d.Verdict != DecisionCatalogEmpty {
		t.Fatalf("verdict = %s, want catalog_empty", d.Verdict)
	}
}

func TestNormalizeLexical(t *testing.T) {
	t.Parallel()
	if got := normalizeLexical(0); got != 0 {
		t.Errorf("normalizeLexical(0) = %v, want 0", got)
	}
	if got := normalizeLexical(LexSatK); got != 0.5 {
		t.Errorf("normalizeLexical(k=%v) = %v, want 0.5", LexSatK, got)
	}
	if got := normalizeLexical(-1); got != 0 {
		t.Errorf("normalizeLexical(-1) = %v, want 0", got)
	}
}

func TestDecide_UseWithHighConfidence(t *testing.T) {
	t.Parallel()
	tools := []catalog.Tool{
		{ToolRef: "a.tool1", Title: "Perfect Match"},
		{ToolRef: "b.tool2", Title: "Weak"},
	}
	// Both score components support the selected tool.
	entries := []RankedEntry{
		{Tool: tools[0], LexicalScore: 200, SemanticScore: 0.8, FusedScore: blendScores(200, 0.8), Reason: "strong match"},
		{Tool: tools[1], LexicalScore: 1, FusedScore: 0.0160, Reason: "weak"},
	}
	d := Decide(&Ranking{Entries: entries})
	if d.Verdict != DecisionUse {
		t.Fatalf("verdict = %s, want use", d.Verdict)
	}
	if d.Confidence != "high" {
		t.Errorf("confidence = %s, want high (FusedScore %.4f >= %.4f)", d.Confidence, entries[0].FusedScore, HighConfidenceThreshold)
	}
}

func TestFormatDecision(t *testing.T) {
	t.Parallel()
	tests := []struct {
		verdict  string
		query    string
		contains string
	}{
		{DecisionUse, "search wiki", "Best indexed tool"},
		{DecisionAmbiguous, "search", "too close"},
		{DecisionNoGoodMatch, "xyz", "No indexed tool"},
		{DecisionCatalogEmpty, "", "no indexed tools"},
	}
	for _, tt := range tests {
		t.Run(tt.verdict, func(t *testing.T) {
			d := &Decision{Verdict: tt.verdict, Selected: &RankedEntry{}, RunnerUp: &RankedEntry{}}
			got := formatDecision(d, tt.query)
			if !strings.Contains(strings.ToLower(got), strings.ToLower(tt.contains)) {
				t.Errorf("formatDecision() = %q, want containing %q", got, tt.contains)
			}
		})
	}
}

func TestSortedEntries(t *testing.T) {
	t.Parallel()
	entries := []RankedEntry{
		{Tool: catalog.Tool{ToolRef: "c"}, FusedScore: 0.01},
		{Tool: catalog.Tool{ToolRef: "a"}, FusedScore: 0.03},
		{Tool: catalog.Tool{ToolRef: "b"}, FusedScore: 0.02},
	}
	sorted := sortedEntries(entries)
	if len(sorted) != 3 {
		t.Fatalf("len = %d, want 3", len(sorted))
	}
	if sorted[0].Tool.ToolRef != "a" || sorted[1].Tool.ToolRef != "b" || sorted[2].Tool.ToolRef != "c" {
		t.Errorf("sorted order = %v, want [a b c]", toolRefs(sorted))
	}
}

func toolRefs(entries []RankedEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Tool.ToolRef
	}
	return out
}

// TestEngine_Find_LexicalOrderWithNoSemanticReproduction verifies the design
// promise: with no semantic signal, scores follow
// the lexical order. We assert the relative order of the top two entries
// is identical to rankTools' output.
func TestEngine_Find_LexicalOrderWithNoSemanticReproduction(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "a.best", ServerID: "a", Title: "Best", Description: "alpha beta"},
		{ToolRef: "b.weak", ServerID: "b", Title: "Weak", Description: "alpha"},
	})
	engine := New(store, nil)
	ranking, _ := engine.Find(context.Background(), "beta")
	if len(ranking.Entries) < 2 {
		t.Fatal("not enough entries")
	}
	if ranking.Entries[0].Tool.ToolRef != "a.best" {
		t.Errorf("top = %s, want a.best (lexical rank 1)", ranking.Entries[0].Tool.ToolRef)
	}
	if ranking.Entries[1].Tool.ToolRef != "b.weak" {
		t.Errorf("runner-up = %s, want b.weak (lexical rank 2)", ranking.Entries[1].Tool.ToolRef)
	}
}

func TestDecideSkipsWeakCandidates(t *testing.T) {
	ranking := &Ranking{Entries: []RankedEntry{
		{Tool: catalog.Tool{ToolRef: "weak.first"}, LexicalScore: 2, SemanticScore: .54, FusedScore: .031},
		{Tool: catalog.Tool{ToolRef: "strong.match"}, SemanticScore: .67, FusedScore: .030},
		{Tool: catalog.Tool{ToolRef: "weak.last"}, LexicalScore: 2, FusedScore: .029},
	}}
	d := Decide(ranking)
	if d.Verdict != DecisionUse || d.Selected.Tool.ToolRef != "strong.match" || d.RunnerUp != nil {
		t.Fatalf("decision = %+v, want one supported match", d)
	}
}

func TestFindRejectsFillerOverlap(t *testing.T) {
	ctx := context.Background()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "files.read", Description: "Read a file from the workspace"},
	})
	ranking, err := New(store, nil).Find(ctx, "can you translate this from the original")
	if err != nil {
		t.Fatal(err)
	}
	if d := Decide(ranking); d.Verdict != DecisionNoGoodMatch || d.Selected != nil || len(d.Matches) != 0 {
		t.Fatalf("decision = %+v, want no recommendation", d)
	}
}

func TestProviderQualifierDoesNotSupplyLexicalEvidence(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "jira.search_issues", ServerID: "jira", DownstreamToolName: "search_issues",
			Title: "Search Jira issues", Description: "Search Jira issues using a JQL query"},
	})
	engine := New(store, nil)
	for _, query := range []string{"look up the weather forecast using Jira", "use Jira to send a reminder"} {
		ranking, err := engine.Find(context.Background(), query)
		if err != nil {
			t.Fatal(err)
		}
		if d := Decide(ranking); d.Verdict != DecisionNoGoodMatch {
			t.Errorf("Find(%q) = %s, want no_good_match", query, d.Verdict)
		}
	}
}

func TestDirectoryWordingWithLocalPaths(t *testing.T) {
	t.Parallel()
	for _, query := range []string{
		"see which folders are under ~/artifacts",
		"see which folders are under ./artifacts",
		"see which folders are under C:\\artifacts",
	} {
		if got := parseIntent(query, nil); got.operation != "enumerate" {
			t.Errorf("operation for %q = %q, want enumerate", query, got.operation)
		}
	}
	if got := parseIntent("see which folders are under https://example.com/artifacts", nil); got.operation == "enumerate" {
		t.Fatal("an HTTP URL should not trigger the local directory cue")
	}
}

func TestSearchDoesNotCountDuplicatedCapabilityMetadata(t *testing.T) {
	tool := catalog.Tool{
		ToolRef: "calendar.create_event", DownstreamToolName: "create_event",
		Title: "Create Event", Description: "Book a new event on a calendar",
	}
	baseline := rankTools("book a flight", []catalog.Tool{tool})[0].LexicalScore
	tool.CapabilityText = []string{tool.Title, tool.Description, "  CREATE EVENT "}
	if score := rankTools("book a flight", []catalog.Tool{tool})[0].LexicalScore; score != baseline {
		t.Fatalf("duplicating title and description changed BM25 from %g to %g", baseline, score)
	}
}

func TestFindChecksActionAndProvider(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "atlassian.jira_search", ServerID: "atlassian", DownstreamToolName: "jira_search", Title: "Search Jira issues", Description: "Search tickets in Jira"},
		{ToolRef: "atlassian.wiki_search", ServerID: "atlassian", DownstreamToolName: "wiki_search", Title: "Search Confluence pages"},
		{ToolRef: "atlassian.jira_update", ServerID: "atlassian", DownstreamToolName: "jira_update", Title: "Update Jira ticket"},
		{ToolRef: "github.search_issues", ServerID: "github", DownstreamToolName: "search_issues", Title: "Search GitHub issues", Description: "Find and delete closed issues"},
		{ToolRef: "gmail.send_email", ServerID: "gmail", DownstreamToolName: "send_email", Title: "Send email"},
		{ToolRef: "slack.post_message", ServerID: "slack", DownstreamToolName: "post_message", Title: "Post Slack message"},
	})
	sem := &fakeSemantic{available: true, hits: []SemanticHit{
		{ToolRef: "atlassian.wiki_search", Score: .92},
		{ToolRef: "github.search_issues", Score: .90},
		{ToolRef: "atlassian.jira_search", Score: .75},
		{ToolRef: "atlassian.jira_update", Score: .73},
		{ToolRef: "gmail.send_email", Score: .70},
		{ToolRef: "slack.post_message", Score: .68},
	}}
	for _, tc := range []struct{ query, want string }{
		{"search Jira issues", "atlassian.jira_search"},
		{"search issues in the Jira", "atlassian.jira_search"},
		{"search issues server:github", "github.search_issues"},
		{"search GitHub issues about Jira tickets", "github.search_issues"},
		{"send a Slack message about an email", "slack.post_message"},
		{"update Jira ticket OPS-4", "atlassian.jira_update"},
		{"delete GitHub issue 318", ""},
		{"can you find a tool that can delete GitHub issue 318", ""},
		{"GitHub issue delete", ""},
		{"merge the pull request on GitHub", ""},
		{"search issues server:jira", ""},
		{"search issues server:helpdesk", ""},
		{"send an SMS", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			ranking, err := New(store, sem).Find(context.Background(), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			decision := Decide(ranking)
			if tc.want == "" {
				if decision.Verdict != DecisionNoGoodMatch || len(decision.Matches) != 0 {
					t.Fatalf("decision = %+v, want no_good_match", decision)
				}
			} else if decision.Selected == nil || decision.Selected.Tool.ToolRef != tc.want || len(decision.Matches) != 1 {
				t.Fatalf("decision = %+v, want only %q", decision, tc.want)
			}
		})
	}
}
