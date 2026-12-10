// Package embedding implements local CPU embeddings and a derived vector index.
package embedding

import (
	"context"
	"embed"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/backends"
	"github.com/knights-analytics/hugot/pipelines"
)

// Model identifies the bundled embedding model.
const Model = "BAAI/bge-small-en-v1.5"
const dimension = 384

// Change with the weights, tokenizer, pooling, or document representation.
const modelVersion = "bge-small-en-v1.5-6c9c6101-cls-v2"

const queryPrefix = "Represent this sentence for searching relevant passages: "

//go:embed model/*
var modelFiles embed.FS

type encoder struct {
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
	dir      string
}

func openEncoder() (*encoder, error) {
	// GoMLX reads the ONNX file from a native path. Use a private directory
	// owned by this session so a binary works from any directory offline.
	dir, err := os.MkdirTemp("", "ozy-model-")
	if err != nil {
		return nil, err
	}
	e := &encoder{dir: dir}
	if err := e.load(); err != nil {
		e.close()
		return nil, err
	}
	return e, nil
}

func (e *encoder) load() error {
	files, err := modelFiles.ReadDir("model")
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := modelFiles.ReadFile("model/" + file.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(e.dir, file.Name()), data, 0o600); err != nil {
			return err
		}
	}
	e.session, err = hugot.NewGoSession(context.Background())
	if err != nil {
		return err
	}
	e.pipeline, err = e.session.NewPipeline(hugot.FeatureExtractionConfig{
		ModelPath:    e.dir,
		OnnxFilename: "model.onnx",
		Name:         "bge",
		Options: []backends.PipelineOption[*pipelines.FeatureExtractionPipeline]{
			pipelines.WithOutputName("last_hidden_state"),
		},
	})
	return err
}

func (e *encoder) close() {
	if e.session != nil {
		_ = e.session.Destroy()
	}
	_ = os.RemoveAll(e.dir)
}

func (e *encoder) encode(ctx context.Context, texts []string) ([][]float32, error) {
	output, err := e.pipeline.RunRaw(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(output.HiddenStates) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(output.HiddenStates))
	}
	vectors := make([][]float32, len(texts))
	for i, tokens := range output.HiddenStates {
		if len(tokens) == 0 || len(tokens[0]) != dimension {
			return nil, fmt.Errorf("unexpected BGE output at batch position %d", i)
		}
		// BGE uses the first token, followed by L2 normalization.
		v := tokens[0]
		var squares float64
		for _, x := range v {
			squares += float64(x) * float64(x)
		}
		if squares == 0 || math.IsNaN(squares) || math.IsInf(squares, 0) {
			return nil, fmt.Errorf("invalid BGE embedding at batch position %d", i)
		}
		norm := float32(math.Sqrt(squares))
		vectors[i] = make([]float32, dimension)
		for j, x := range v {
			vectors[i][j] = x / norm
		}
	}
	return vectors, nil
}
