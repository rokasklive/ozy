package cli

import (
	"context"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/embedding"
	"github.com/rokasklive/ozy/internal/eval"
	"github.com/rokasklive/ozy/internal/search"
)

func buildEvalEmbeddings(ctx context.Context, store catalog.Store, _ *eval.Corpus) (search.Semantic, func(), error) {
	vectors := embedding.New(store, "")
	if _, _, err := vectors.Refresh(ctx); err != nil {
		vectors.Close()
		return nil, nil, err
	}
	return vectors, vectors.Close, nil
}
