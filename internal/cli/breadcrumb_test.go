package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
)

func TestMCPBreadcrumbRespectsConfig(t *testing.T) {
	ctx := context.Background()
	store := catalog.NewMemory()
	for _, tool := range []catalog.Tool{
		{ToolRef: "jira.search_issues", ServerID: "jira", DownstreamToolName: "search_issues"},
		{ToolRef: "disabled.private_tool", ServerID: "disabled", DownstreamToolName: "private_tool"},
	} {
		if err := store.PutTool(ctx, tool); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.Loaded{Resolved: &config.Config{
		Surface: config.SurfaceConfig{CapabilityBreadcrumb: true},
		MCP: map[string]config.ServerConfig{
			"jira":     {Enabled: true, Headers: map[string]string{"Authorization": "secret-header-value"}},
			"disabled": {},
		},
	}}
	hint := mcpBreadcrumb(ctx, cfg, store)
	if !strings.Contains(hint, "jira (search_issues)") {
		t.Errorf("enabled Jira tool missing from hints: %q", hint)
	}
	for _, excluded := range []string{"disabled", "private_tool", "secret-header-value"} {
		if strings.Contains(hint, excluded) {
			t.Errorf("unexpected %q in hints: %q", excluded, hint)
		}
	}
	cfg.Resolved.Surface.CapabilityBreadcrumb = false
	if hint := mcpBreadcrumb(ctx, cfg, store); hint != "" {
		t.Errorf("disabled breadcrumbs still returned %q", hint)
	}
}
