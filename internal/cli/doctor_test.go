package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rokasklive/ozy/internal/contract"
)

func TestEmbeddingCheckReportsMissingCoverage(t *testing.T) {
	t.Setenv("OZY_CATALOG", filepath.Join(t.TempDir(), "catalog.json"))
	check := embeddingCheck(context.Background(), true, 1)
	if check.Status != contract.CheckWarn || !strings.Contains(check.Detail, "0/1 tools cached") {
		t.Fatalf("embedding check = %+v, want warning with coverage", check)
	}
}

func TestEmbeddingCheckDisabled(t *testing.T) {
	check := embeddingCheck(context.Background(), false, 0)
	if check.Status != contract.CheckOK || !strings.Contains(check.Detail, "disabled") {
		t.Fatalf("embedding check = %+v, want explicitly disabled", check)
	}
}
