package search

import (
	"context"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
)

func TestDocumentOperationsWithCustomServerIDs(t *testing.T) {
	t.Parallel()
	store := storeWithTools(t, []catalog.Tool{
		{ToolRef: "knowledge.find_pages", ServerID: "knowledge", DownstreamToolName: "find_pages",
			Title: "Find Notion Pages", Description: "Search Notion pages by keyword."},
		{ToolRef: "knowledge.fetch_page", ServerID: "knowledge", DownstreamToolName: "fetch_page",
			Title: "Fetch Notion Page", Description: "Read a Notion document by ID."},
		{ToolRef: "knowledge.search_comments", ServerID: "knowledge", DownstreamToolName: "search_comments",
			Title: "Search Notion Comments", Description: "Search comments on Notion pages."},
		{ToolRef: "workspace.open_text_file", ServerID: "workspace", DownstreamToolName: "open_text_file",
			Title: "Open Text File", Description: "Open a text file from local disk."},
		{ToolRef: "workspace.find_files", ServerID: "workspace", DownstreamToolName: "find_files",
			Title: "Find Files", Description: "Find files by name on the local filesystem."},
		{ToolRef: "github.read_file", ServerID: "github", DownstreamToolName: "read_file",
			Title: "Read GitHub File", Description: "Read a file in a GitHub repository."},
	})
	sem := &fakeSemantic{available: true, hits: []SemanticHit{
		{ToolRef: "knowledge.search_comments", Score: .99},
		{ToolRef: "knowledge.fetch_page", Score: .98},
		{ToolRef: "github.read_file", Score: .98},
		{ToolRef: "workspace.find_files", Score: .96},
		{ToolRef: "knowledge.find_pages", Score: .87},
		{ToolRef: "workspace.open_text_file", Score: .83},
	}}
	engine := New(store, sem)
	for _, tc := range []struct{ query, want string }{
		{"Is there an article about the maintenance window in Notion?", "knowledge.find_pages"},
		{"Could you fetch the Notion document with ID DOC-24?", "knowledge.fetch_page"},
		{"Where can I find the README under /srv/docs?", "workspace.find_files"},
		{"What does C:\\workspace\\service\\settings.yaml say?", "workspace.open_text_file"},
		{"Read the contents of README.md in GitHub", "github.read_file"},
		{"Read the contents of ./README.md in GitHub", "github.read_file"},
		{"Publish a Notion article about the maintenance window", ""},
		{"Find the deployment handbook in SharePoint", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			ranking, err := engine.Find(context.Background(), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			d := Decide(ranking)
			if tc.want == "" {
				if d.Verdict != DecisionNoGoodMatch || len(d.Matches) != 0 {
					t.Fatalf("decision = %+v, want no_good_match", d)
				}
			} else if d.Selected == nil || d.Selected.Tool.ToolRef != tc.want || len(d.Matches) != 1 {
				t.Fatalf("decision = %+v, want only %q", d, tc.want)
			}
		})
	}
}
