package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
)

// captureLogger returns a logger writing structured text into buf for assertions.
func captureLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func TestNew_WiresBrokerAndStore(t *testing.T) {
	t.Parallel()
	d := NewWithStore(&config.Loaded{Resolved: &config.Config{Version: 1}}, catalog.NewMemory())
	if d.Broker() == nil {
		t.Error("Broker() is nil")
	}
	if d.Store() == nil {
		t.Error("Store() is nil")
	}
}

func TestNew_UsesPersistentCatalogStore(t *testing.T) {
	ctx := context.Background()
	t.Setenv("OZY_CATALOG", t.TempDir()+"/catalog.json")
	cfg := &config.Loaded{Resolved: &config.Config{}}

	d, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := d.Store().PutTool(ctx, catalog.Tool{
		ToolRef:   "atlassian.search",
		ServerID:  "atlassian",
		Freshness: catalog.FreshnessFresh,
	}); err != nil {
		t.Fatalf("PutTool() error = %v", err)
	}

	restarted, err := New(cfg)
	if err != nil {
		t.Fatalf("New(restart) error = %v", err)
	}
	if _, ok, err := restarted.Store().GetTool(ctx, "atlassian.search"); err != nil || !ok {
		t.Fatalf("restarted store GetTool() = ok %t, err %v; want persisted tool", ok, err)
	}
}

func TestStart_ReportsReady(t *testing.T) {
	t.Parallel()
	d := NewWithStore(&config.Loaded{Resolved: &config.Config{Version: 1}}, catalog.NewMemory())
	log, buf := captureLogger()
	d.SetLogger(log)

	// Start is synchronous: it returns once ready, with no blocking on cancel.
	d.Start(context.Background())

	if !strings.Contains(buf.String(), "ready") {
		t.Errorf("log = %q, want it to report readiness", buf.String())
	}
}

func TestStart_SemanticDisabledDoesNotLoadModel(t *testing.T) {
	t.Parallel()
	cfg := &config.Loaded{Resolved: &config.Config{Version: 1}}
	cfg.Resolved.Search.Semantic.Enabled = false
	d := NewWithStore(cfg, catalog.NewMemory())

	d.Start(context.Background())

	if d.vectors != nil {
		t.Error("Start loaded an embedding index with semantic disabled, want lexical-only")
	}
}

func TestStart_StaleCatalogTriggersReindex(t *testing.T) {
	t.Parallel()
	store := catalog.NewMemory()
	ctx := context.Background()

	oldTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.SetLastIndexedAt(ctx, oldTime); err != nil {
		t.Fatalf("SetLastIndexedAt() error = %v", err)
	}

	cfgPath := filepath.Join(t.TempDir(), "ozy.jsonc")
	if err := os.WriteFile(cfgPath, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	cfg := &config.Loaded{Path: cfgPath, Resolved: &config.Config{Version: 1}}

	d := NewWithStore(cfg, store)
	log, buf := captureLogger()
	d.SetLogger(log)
	d.Start(ctx)

	out := buf.String()
	if !strings.Contains(out, "reindex") && !strings.Contains(out, "index complete") {
		t.Errorf("log does not mention reindexing: %q", out)
	}
	if !strings.Contains(out, "ready") {
		t.Error("daemon should report ready even after indexing")
	}
}

func TestStart_FreshCatalogSkipsIndexing(t *testing.T) {
	t.Parallel()
	store := catalog.NewMemory()
	ctx := context.Background()

	cfgPath := filepath.Join(t.TempDir(), "ozy.jsonc")
	if err := os.WriteFile(cfgPath, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	cfg := &config.Loaded{Path: cfgPath, Resolved: &config.Config{Version: 1}}

	// Set last indexed to now+1s so the config file is definitely older.
	if err := store.SetLastIndexedAt(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetLastIndexedAt() error = %v", err)
	}

	d := NewWithStore(cfg, store)
	log, buf := captureLogger()
	d.SetLogger(log)
	d.Start(ctx)

	out := buf.String()
	if strings.Contains(out, "reindex") || strings.Contains(out, "index complete") {
		t.Errorf("fresh catalog should not reindex: %q", out)
	}
	if !strings.Contains(out, "ready") {
		t.Error("daemon should report ready")
	}
}

func TestStart_IndexingFailureStillReportsReady(t *testing.T) {
	t.Parallel()
	store := catalog.NewMemory()
	cfg := &config.Loaded{Resolved: &config.Config{Version: 1}}
	// No MCP servers configured — startup indexing finds no reachable servers.
	d := NewWithStore(cfg, store)
	log, buf := captureLogger()
	d.SetLogger(log)

	d.Start(context.Background())

	if !strings.Contains(buf.String(), "ready") {
		t.Errorf("daemon should report ready even on indexing failure: %q", buf.String())
	}
}

func TestIndex_SemanticDisabled_RunsLexical(t *testing.T) {
	t.Parallel()
	cfg := &config.Loaded{Resolved: &config.Config{Version: 1}}
	cfg.Resolved.Search.Semantic.Enabled = false
	d := NewWithStore(cfg, catalog.NewMemory())

	summary := d.Index(context.Background())
	if summary == nil {
		t.Fatal("Index() returned nil summary")
	}
	if d.vectors != nil {
		t.Error("Index() loaded an embedding index with semantic disabled, want lexical-only")
	}
	// No sink wired, so nothing is embedded. (Sink wiring on the available path
	// is covered by internal/index sink tests and the end-to-end check.)
	if summary.EmbeddedCount != 0 || summary.VectorCount != 0 {
		t.Errorf("embedded=%d vectors=%d, want 0/0 with semantic disabled", summary.EmbeddedCount, summary.VectorCount)
	}
}
