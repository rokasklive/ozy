package embedding

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/search"
)

func TestBundledModelAndDerivedCache(t *testing.T) {
	ctx := context.Background()
	store := catalog.NewMemory()
	pull := catalog.Tool{ToolRef: "git.list_prs", Title: "List pull requests", Description: "List open pull requests in a repository."}
	weather := catalog.Tool{ToolRef: "weather.forecast", Title: "Weather forecast", Description: "Check temperatures for a city."}
	for _, tool := range []catalog.Tool{pull, weather} {
		if err := store.PutTool(ctx, tool); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "vectors")
	idx := New(store, path)
	t.Cleanup(idx.Close)
	hits, err := idx.Query(ctx, "what changes are waiting for review in this repo?", 2, search.Filter{})
	if err != nil || len(hits) != 2 || hits[0].ToolRef != pull.ToolRef {
		t.Fatalf("query = %+v, %v; want %s first", hits, err, pull.ToolRef)
	}
	idx.Close()

	reopened := New(store, path)
	t.Cleanup(reopened.Close)
	if added, total, err := reopened.Refresh(ctx); err != nil || added != 0 || total != 2 || reopened.encoder != nil {
		t.Fatalf("reload = %d added, %d total, %v; want two cached vectors without loading the model", added, total, err)
	}
	pull.Description = "List version tags in a repository."
	if err := store.PutTool(ctx, pull); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTools(ctx, []string{weather.ToolRef}); err != nil {
		t.Fatal(err)
	}
	if added, total, err := reopened.Refresh(ctx); err != nil || added != 1 || total != 1 {
		t.Fatalf("refresh = %d added, %d total, %v; want one changed vector and the removed vector gone", added, total, err)
	}
}
