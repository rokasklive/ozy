// Package daemon wires the local catalog, embedded search, and broker.
package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/rokasklive/ozy/internal/broker"
	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
	"github.com/rokasklive/ozy/internal/contract"
	"github.com/rokasklive/ozy/internal/downstream"
	"github.com/rokasklive/ozy/internal/embedding"
	"github.com/rokasklive/ozy/internal/index"
	"github.com/rokasklive/ozy/internal/search"
)

// Daemon owns the catalog and local search for one Ozy process.
type Daemon struct {
	cfg     *config.Loaded
	store   catalog.Store
	log     *slog.Logger
	broker  broker.Broker
	vectors *embedding.Index
	start   sync.Once
	ready   chan struct{}
}

// New opens the persistent catalog and prepares the shared broker.
func New(cfg *config.Loaded) (*Daemon, error) {
	path := catalog.DefaultPath()
	store, err := catalog.NewFile(path)
	if err != nil {
		return nil, fmt.Errorf("open catalog store: %w", err)
	}
	return newDaemon(cfg, store, embedding.CachePath(path)), nil
}

// NewWithStore uses an injected catalog and keeps derived vectors in memory.
func NewWithStore(cfg *config.Loaded, store catalog.Store) *Daemon {
	return newDaemon(cfg, store, "")
}

func newDaemon(cfg *config.Loaded, store catalog.Store, vectorPath string) *Daemon {
	d := &Daemon{cfg: cfg, store: store, log: slog.New(slog.DiscardHandler), ready: make(chan struct{})}
	var resolved *config.Config
	var semantic search.Semantic
	if cfg != nil {
		resolved = cfg.Resolved
	}
	if resolved != nil && resolved.Search.Semantic.Enabled {
		d.vectors = embedding.New(store, vectorPath)
		semantic = d.vectors
	}
	d.broker = wireBroker(store, resolved, search.New(store, semantic))
	return d
}

// SetLogger sets the logger used by startup and indexing.
func (d *Daemon) SetLogger(log *slog.Logger) {
	if log != nil {
		d.log = log
	}
}

func wireBroker(store catalog.Store, resolved *config.Config, engine *search.Engine) broker.Broker {
	b := broker.NewLive(store, resolved, downstream.New(), engine)
	if resolved != nil && resolved.Cache.Enabled {
		b = broker.NewCaching(b, store, resolved.Cache)
	}
	return b
}

// Broker returns the broker shared by CLI commands and the MCP adapter.
func (d *Daemon) Broker() broker.Broker { return d.broker }

// Store exposes the authoritative tool catalog.
func (d *Daemon) Store() catalog.Store { return d.store }

// Config returns the loaded configuration.
func (d *Daemon) Config() *config.Loaded { return d.cfg }

// Start refreshes an empty or stale catalog once per process.
func (d *Daemon) Start(ctx context.Context) {
	d.start.Do(func() {
		defer close(d.ready)
		d.runStartupIndex(ctx)
		d.log.Info("runtime ready", "hybrid_configured", d.vectors != nil)
	})
}

// WaitForCatalog lets the MCP handshake complete immediately, while a first
// search on an empty catalog waits for initial discovery.
func (d *Daemon) WaitForCatalog(ctx context.Context) error {
	_, indexed, err := d.store.LastIndexedAt(ctx)
	if err != nil || indexed {
		return err
	}
	select {
	case <-d.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown releases the local model if it was loaded.
func (d *Daemon) Shutdown() {
	if d.vectors != nil {
		d.vectors.Close()
	}
}

// Index refreshes the catalog and its derived vectors.
func (d *Daemon) Index(ctx context.Context) *index.Summary {
	var resolved *config.Config
	if d.cfg != nil {
		resolved = d.cfg.Resolved
	}
	summary := index.New(d.store, nil).Run(ctx, resolved)
	if d.vectors == nil {
		return summary
	}
	var err error
	summary.EmbeddedCount, summary.VectorCount, err = d.vectors.Refresh(ctx)
	if err != nil {
		summary.OK = false
		summary.Errors = append(summary.Errors, contract.Error{
			Type: contract.ErrTypeSemanticSearchUnavailable, Retryable: true,
			Message:          fmt.Sprintf("refresh local embeddings: %v", err),
			AgentInstruction: "Run `ozy doctor`, then retry `ozy index`.",
		})
		summary.AgentInstruction = "Local embeddings failed to refresh. Run `ozy doctor`, then retry `ozy index`."
	}
	return summary
}

func (d *Daemon) runStartupIndex(ctx context.Context) {
	lastIdx, ok, err := d.store.LastIndexedAt(ctx)
	if err != nil {
		d.log.Warn("could not read last-indexed time", "error", err)
		return
	}
	stale := !ok
	if !stale && d.cfg != nil && d.cfg.Path != "" {
		if info, err := os.Stat(d.cfg.Path); err == nil {
			stale = info.ModTime().After(lastIdx)
		}
	}
	if !stale {
		return
	}
	if !ok {
		d.log.Info("catalog has never been indexed; running initial index")
	} else {
		d.log.Info("catalog is stale; reindexing on startup")
	}
	summary := d.Index(ctx)
	d.log.Info("startup index complete",
		"serversReached", summary.ServersReached, "toolsIndexed", summary.ToolsIndexed,
		"vectors", summary.VectorCount, "errors", len(summary.Errors), "ok", summary.OK)
	if summary.AgentInstruction != "" {
		d.log.Info("index guidance", "action", summary.AgentInstruction)
	}
}
