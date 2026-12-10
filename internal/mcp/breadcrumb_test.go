package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rokasklive/ozy/internal/broker"
	"github.com/rokasklive/ozy/internal/catalog"
)

func TestBreadcrumb(t *testing.T) {
	if got := Breadcrumb(nil, nil); got != "" {
		t.Errorf("Breadcrumb(nil, nil) = %q, want empty", got)
	}
	if got := Breadcrumb([]string{"github", "atlassian"}, nil); !strings.Contains(got, "atlassian, github") {
		t.Errorf("Breadcrumb should list servers sorted, got %q", got)
	}
	many := make([]string, maxBreadcrumbServers+3)
	for i := range many {
		many[i] = fmt.Sprintf("srv%02d", i)
	}
	got := Breadcrumb(many, nil)
	if !strings.Contains(got, "+3 more") {
		t.Errorf("Breadcrumb should indicate overflow beyond the cap, got %q", got)
	}
}

func TestAdapter_FindDescriptionUpdatesAfterDiscovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	servers := []string{"github", "jira"}
	serverT, clientT := mcpsdk.NewInMemoryTransports()
	adapter := New(StaticProvider(broker.NewSkeleton(catalog.NewMemory())), "test", Breadcrumb(servers, nil))
	go func() { _ = adapter.Server().Run(ctx, serverT) }()

	changed := make(chan struct{}, 1)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, &mcpsdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *mcpsdk.ToolListChangedRequest) {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	if !strings.Contains(cs.InitializeResult().Instructions, "jira") {
		t.Fatal("initialize did not advertise Jira before initial discovery")
	}

	description := func() string {
		t.Helper()
		list, err := cs.ListTools(ctx, nil)
		if err != nil || len(list.Tools) != 2 {
			t.Fatalf("ListTools: %+v, %v; want two tools", list, err)
		}
		for _, tool := range list.Tools {
			if tool.Name == "findTool" {
				return tool.Description
			}
		}
		t.Fatal("missing findTool")
		return ""
	}
	if got := description(); !strings.Contains(got, "jira") || !strings.Contains(got, "search Jira issues with JQL") || strings.Contains(got, "search_issues") {
		t.Fatalf("initial findTool description = %q", got)
	}
	adapter.UpdateBreadcrumb(Breadcrumb(servers, []catalog.Tool{
		{ServerID: "jira", DownstreamToolName: "search_issues", Description: "Never expose this description"},
		{ServerID: "jira", DownstreamToolName: "create_issue"},
		{ServerID: "jira", DownstreamToolName: "z_extra_tool"},
		{ServerID: "jira", DownstreamToolName: "invalid\nmetadata"},
		{ServerID: "disabled", DownstreamToolName: "private_tool"},
	}))
	select {
	case <-changed:
	case <-ctx.Done():
		t.Fatal("discovery update did not notify the MCP client")
	}
	got := description()
	if !strings.Contains(got, "jira (create_issue, search_issues)") || !strings.Contains(got, "before using the browser") || !strings.Contains(got, "search Jira issues with JQL") {
		t.Fatalf("updated findTool description = %q", got)
	}
	for _, hidden := range []string{"z_extra_tool", "invalid", "Never expose", "private_tool"} {
		if strings.Contains(got, hidden) {
			t.Errorf("unexpected %q in capability hints: %q", hidden, got)
		}
	}
}

func TestAdapter_FindToolResponseCarriedOnceInContent(t *testing.T) {
	cs := connect(t)
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "findTool",
		Arguments: map[string]any{"query": "anything"},
	})
	if err != nil {
		t.Fatalf("CallTool(findTool): %v", err)
	}
	if res.StructuredContent != nil {
		t.Errorf("findTool StructuredContent = %v, want nil (single representation in content)", res.StructuredContent)
	}
	_ = textPayload(t, res) // content must still be present and valid JSON
}
