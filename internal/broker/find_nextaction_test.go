package broker

import (
	"context"
	"strings"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
	"github.com/rokasklive/ozy/internal/contract"
	"github.com/rokasklive/ozy/internal/search"
)

// tieSemantic returns equally strong semantic hits.
type tieSemantic struct{ hits []search.SemanticHit }

func (t tieSemantic) Available() bool { return true }

func (t tieSemantic) Query(context.Context, string, int, search.Filter) ([]search.SemanticHit, error) {
	return t.hits, nil
}

func TestFindTool_AmbiguousCarriesNextAction(t *testing.T) {
	t.Parallel()
	store := catalog.NewMemory()
	tools := []catalog.Tool{
		{ToolRef: "atlassian.search_wiki", ServerID: "atlassian", DownstreamToolName: "search_wiki",
			Title: "Search wiki pages", Description: "Search wiki pages for internal documentation"},
		{ToolRef: "github.search_wiki", ServerID: "github", DownstreamToolName: "search_wiki",
			Title: "Search wiki pages", Description: "Search wiki pages for internal documentation"},
	}
	for _, tl := range tools {
		if err := store.PutTool(context.Background(), tl); err != nil {
			t.Fatalf("PutTool: %v", err)
		}
	}
	// Both tools have the same lexical evidence and cosine score.
	sem := tieSemantic{hits: []search.SemanticHit{
		{ToolRef: "github.search_wiki", Score: 0.90},
		{ToolRef: "atlassian.search_wiki", Score: 0.90},
	}}
	b := NewLive(store, &config.Config{}, fakeConnector{}, search.New(store, sem))

	res, err := b.FindTool(context.Background(), "search wiki pages")
	if err != nil {
		t.Fatalf("FindTool() error = %v", err)
	}
	if res.Decision != contract.DecisionAmbiguous {
		t.Fatalf("Decision = %q, want ambiguous", res.Decision)
	}
	if res.NextAction == nil {
		t.Fatal("ambiguous decision must carry a structured nextAction")
	}
	// The candidates already inline their schemas, so the guidance is
	// compare-and-call — never a describeTool re-fetch of delivered bytes.
	if res.NextAction.Tool != "callTool" {
		t.Errorf("NextAction.Tool = %q, want callTool (compare-and-call)", res.NextAction.Tool)
	}
	if res.NextAction.ToolRef != "" {
		t.Errorf("NextAction.ToolRef = %q, want empty — the choice belongs to the agent", res.NextAction.ToolRef)
	}
	if strings.Contains(res.AgentInstruction, "describeTool") {
		t.Errorf("ambiguous instruction must not prescribe describeTool for inlined schemas, got %q", res.AgentInstruction)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("candidates = %d, want both close matches surfaced", len(res.Candidates))
	}
}

func TestFindTool_NoGoodMatchCarriesNextAction(t *testing.T) {
	t.Parallel()
	b := newBrokerWithTools(t, []catalog.Tool{
		{ToolRef: "slack.send_message", ServerID: "slack", DownstreamToolName: "send_message",
			Title: "Send Slack Message", Description: "Send a message to a Slack channel"},
	})

	res, err := b.FindTool(context.Background(), "xyzzy flarble glorph")
	if err != nil {
		t.Fatalf("FindTool() error = %v", err)
	}
	if res.Decision != contract.DecisionNoGoodMatch {
		t.Fatalf("Decision = %q, want no_good_match", res.Decision)
	}
	if res.NextAction == nil || res.NextAction.Tool != "findTool" {
		t.Errorf("no_good_match should carry a nextAction directing to findTool, got %+v", res.NextAction)
	}
}
