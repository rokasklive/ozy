package embedding

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/search"
)

const batchSize = 8

type vectorRecord struct {
	ServerID string
	Hash     [32]byte
	Vector   []float32
}

type vectorCache struct {
	Version string
	Tools   map[string]vectorRecord
}

// Index scores normalized embeddings with exact cosine similarity. Its on-disk
// cache is disposable; the catalog is the source of truth.
type Index struct {
	store   catalog.Store
	path    string
	mu      sync.Mutex
	encoder *encoder
	cache   map[string]vectorRecord
	closed  bool
}

// New prepares a derived index over store. An empty path keeps vectors in memory.
func New(store catalog.Store, path string) *Index {
	return &Index{store: store, path: path}
}

// Available reports that an embedded provider is configured. Runtime errors are returned by Query.
func (i *Index) Available() bool { return true }

// Close frees the inference session and its extracted model files.
func (i *Index) Close() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.closed = true
	if i.encoder != nil {
		i.encoder.close()
		i.encoder = nil
	}
}

// Probe exercises bundled inference without changing the catalog or vector cache.
func (i *Index) Probe(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	_, err := i.encode(ctx, []string{queryPrefix + "find a tool"})
	return err
}

// Refresh reconciles the cache with the current catalog.
func (i *Index) Refresh(ctx context.Context) (added, total int, err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.refresh(ctx)
}

// Query ranks matching catalog tools by cosine similarity to the query embedding.
func (i *Index) Query(ctx context.Context, query string, k int, filter search.Filter) ([]search.SemanticHit, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	_, total, err := i.refresh(ctx)
	if err != nil {
		return nil, err
	}
	hits := make([]search.SemanticHit, 0, total)
	if total == 0 || k <= 0 {
		return hits, nil
	}
	vectors, err := i.encode(ctx, []string{queryPrefix + query})
	if err != nil {
		return nil, err
	}
	refs := make(map[string]bool, len(filter.ToolRefs))
	for _, ref := range filter.ToolRefs {
		refs[ref] = true
	}
	for ref, row := range i.cache {
		if (len(refs) > 0 && !refs[ref]) || (filter.ServerID != "" && row.ServerID != filter.ServerID) {
			continue
		}
		var score float64
		for j, value := range vectors[0] {
			score += float64(value) * float64(row.Vector[j])
		}
		hits = append(hits, search.SemanticHit{ToolRef: ref, Score: score})
	}
	sort.Slice(hits, func(a, b int) bool {
		if hits[a].Score == hits[b].Score {
			return hits[a].ToolRef < hits[b].ToolRef
		}
		return hits[a].Score > hits[b].Score
	})
	return hits[:min(k, len(hits))], nil
}

func (i *Index) encode(ctx context.Context, texts []string) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if i.closed {
		return nil, fmt.Errorf("embedding index is closed")
	}
	if i.encoder == nil {
		enc, err := openEncoder()
		if err != nil {
			return nil, err
		}
		i.encoder = enc
	}
	return i.encoder.encode(ctx, texts)
}

func (i *Index) refresh(ctx context.Context) (int, int, error) {
	tools, err := i.store.Tools(ctx)
	if err != nil {
		return 0, 0, err
	}
	if i.cache == nil {
		i.cache = i.load()
	}
	next := make(map[string]vectorRecord, len(tools))
	var pending []catalog.Tool
	for _, tool := range tools {
		hash := sha256.Sum256([]byte(tool.EmbeddingText()))
		row := i.cache[tool.ToolRef]
		if row.Hash == hash && row.ServerID == tool.ServerID && len(row.Vector) == dimension {
			next[tool.ToolRef] = row
		} else {
			pending = append(pending, tool)
		}
	}
	if len(pending) == 0 && len(next) == len(i.cache) {
		return 0, len(next), nil
	}
	for start := 0; start < len(pending); start += batchSize {
		batch := pending[start:min(start+batchSize, len(pending))]
		texts := make([]string, len(batch))
		for j, tool := range batch {
			texts[j] = tool.EmbeddingText()
		}
		vectors, err := i.encode(ctx, texts)
		if err != nil {
			return 0, 0, err
		}
		for j, tool := range batch {
			next[tool.ToolRef] = vectorRecord{ServerID: tool.ServerID, Hash: sha256.Sum256([]byte(texts[j])), Vector: vectors[j]}
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if err := i.save(next); err != nil {
		return 0, 0, err
	}
	i.cache = next
	return len(pending), len(next), nil
}

func (i *Index) load() map[string]vectorRecord {
	if i.path != "" {
		// #nosec G304 -- this is a derived path beside the configured catalog.
		f, err := os.Open(i.path)
		if err == nil {
			defer func() { _ = f.Close() }()
			var cache vectorCache
			if json.NewDecoder(f).Decode(&cache) == nil && cache.Version == modelVersion {
				return cache.Tools
			}
		}
	}
	return make(map[string]vectorRecord)
}

func (i *Index) save(tools map[string]vectorRecord) error {
	if i.path == "" {
		return nil
	}
	dir := filepath.Dir(i.path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".vectors-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	err = json.NewEncoder(f).Encode(vectorCache{Version: modelVersion, Tools: tools})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), i.path)
}

// CachePath isolates derived embeddings when OZY_CATALOG selects another catalog.
func CachePath(catalogPath string) string { return catalogPath + ".vectors" }

// Coverage counts embeddings whose cached text still matches the catalog.
func (i *Index) Coverage(ctx context.Context) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	tools, err := i.store.Tools(ctx)
	if err != nil {
		return 0, err
	}
	if i.cache == nil {
		i.cache = i.load()
	}
	count := 0
	for _, tool := range tools {
		row := i.cache[tool.ToolRef]
		if len(row.Vector) == dimension && row.Hash == sha256.Sum256([]byte(tool.EmbeddingText())) {
			count++
		}
	}
	return count, nil
}
