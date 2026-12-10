package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rokasklive/ozy/internal/catalog"
	"github.com/rokasklive/ozy/internal/config"
	"github.com/rokasklive/ozy/internal/contract"
	"github.com/rokasklive/ozy/internal/downstream"
	"github.com/rokasklive/ozy/internal/embedding"
)

// inlineSecretKind names the secret pattern a config value matches, or "" when
// the value is clean or uses an {env:...} reference. Matching is per
// whitespace-separated field so short prefixes like sk- cannot fire inside
// ordinary words (desk-lamp).
func inlineSecretKind(value string) string {
	if value == "" || strings.Contains(value, "{env:") {
		return ""
	}
	for _, f := range strings.Fields(value) {
		switch {
		case strings.HasPrefix(f, "ghp_"), strings.HasPrefix(f, "gho_"), strings.HasPrefix(f, "ghs_"):
			return "GitHub token"
		case strings.HasPrefix(f, "github_pat_"):
			return "GitHub fine-grained token"
		case strings.HasPrefix(f, "sk-"):
			return "secret API key (sk-…)"
		case strings.HasPrefix(f, "AKIA"):
			return "AWS access key ID"
		case strings.HasPrefix(f, "xoxb-"), strings.HasPrefix(f, "xoxp-"),
			strings.HasPrefix(f, "xoxa-"), strings.HasPrefix(f, "xoxs-"):
			return "Slack token"
		}
	}
	if strings.HasPrefix(value, "Bearer ") {
		return "bearer credential"
	}
	return ""
}

// secretHygieneChecks scans raw server headers and environment values for
// inline secret-shaped literals and returns one WARN per finding, naming the
// server, field, and key — never any part of the value.
func secretHygieneChecks(raw *config.Config) []contract.DoctorCheck {
	if raw == nil {
		return nil
	}
	var checks []contract.DoctorCheck
	serverIDs := make([]string, 0, len(raw.MCP))
	for id := range raw.MCP {
		serverIDs = append(serverIDs, id)
	}
	sort.Strings(serverIDs)
	for _, id := range serverIDs {
		server := raw.MCP[id]
		for _, field := range []struct {
			name   string
			values map[string]string
		}{{"headers", server.Headers}, {"environment", server.Environment}} {
			keys := make([]string, 0, len(field.values))
			for k := range field.values {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if kind := inlineSecretKind(field.values[k]); kind != "" {
					checks = append(checks, contract.DoctorCheck{
						Name:   "secrets",
						Status: contract.CheckWarn,
						Detail: fmt.Sprintf("server %q %s %q holds an inline %s; move it to an {env:NAME} reference and rotate the credential",
							id, field.name, k, kind),
					})
				}
			}
		}
	}
	return checks
}

func (a *app) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose configuration, environment, and adapter readiness",
		RunE: func(*cobra.Command, []string) error {
			a.emit(a.runDoctor())
			return nil
		},
	}
}

// runDoctor produces a diagnostics report (SPEC.md §17) without leaking secrets:
// it reports config validity, missing env references by name only, and adapter
// readiness.
func (a *app) runDoctor() *contract.DoctorResult {
	res := &contract.DoctorResult{OK: true}

	loaded, cerr := config.Load(a.configPath)
	if cerr != nil {
		res.OK = false
		res.Checks = append(res.Checks, contract.DoctorCheck{
			Name:   "config",
			Status: contract.CheckError,
			Detail: cerr.Message,
		})
		res.AgentInstruction = cerr.AgentInstruction
		return res
	}

	res.Checks = append(res.Checks, contract.DoctorCheck{
		Name:   "config",
		Status: contract.CheckOK,
		Detail: fmt.Sprintf("valid; loaded from %s", loaded.Path),
	})

	res.Checks = append(res.Checks, contract.DoctorCheck{
		Name:   "servers",
		Status: contract.CheckOK,
		Detail: fmt.Sprintf("%d configured", len(loaded.Resolved.MCP)),
	})

	// Secret hygiene runs on the RAW config: resolved values have {env:...}
	// already substituted, so scanning them would flag properly-referenced
	// secrets. Findings name the location and pattern kind — never the value.
	if hygiene := secretHygieneChecks(loaded.Raw); len(hygiene) > 0 {
		res.OK = false
		res.Checks = append(res.Checks, hygiene...)
	}

	// Missing env references are reported by variable name only — never values.
	if len(loaded.Missing) == 0 {
		res.Checks = append(res.Checks, contract.DoctorCheck{
			Name:   "environment",
			Status: contract.CheckOK,
			Detail: "all referenced environment variables are set",
		})
	} else {
		res.OK = false
		for _, m := range loaded.Missing {
			res.Checks = append(res.Checks, contract.DoctorCheck{
				Name:   "environment",
				Status: contract.CheckWarn,
				Detail: fmt.Sprintf("missing env var %s (server %q, field %s)", m.Var, m.Server, m.Field),
			})
		}
		res.AgentInstruction = "Set the missing environment variables, then re-run `ozy doctor`."
	}

	catalogTotal := 0
	toolCounts, err := indexedToolCounts()
	if err != nil {
		res.OK = false
		res.Checks = append(res.Checks, contract.DoctorCheck{
			Name:   "catalog",
			Status: contract.CheckWarn,
			Detail: fmt.Sprintf("could not read catalog: %v", err),
		})
	} else {
		for _, count := range toolCounts {
			catalogTotal += count
		}
		res.Checks = append(res.Checks, contract.DoctorCheck{
			Name:   "catalog",
			Status: contract.CheckOK,
			Detail: fmt.Sprintf("%d indexed tools", catalogTotal),
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	serverHealth := downstream.New().ConnectAll(ctx, loaded.Resolved)
	for _, check := range serverHealthChecks(serverHealth, toolCounts) {
		if check.Status != contract.CheckOK {
			res.OK = false
		}
		res.Checks = append(res.Checks, check)
	}

	res.Checks = append(res.Checks, contract.DoctorCheck{
		Name:   "mcp-adapter",
		Status: contract.CheckOK,
		Detail: "ready (run `ozy mcp` to serve)",
	})

	embCtx, embCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer embCancel()
	check := embeddingCheck(embCtx, loaded.Resolved.Search.Semantic.Enabled, catalogTotal)
	res.Checks = append(res.Checks, check)
	if check.Status != contract.CheckOK && loaded.Resolved.Search.Semantic.Required {
		res.OK = false
	}

	return res
}

func embeddingCheck(ctx context.Context, enabled bool, catalogTotal int) contract.DoctorCheck {
	if !enabled {
		return contract.DoctorCheck{Name: "embedding", Status: contract.CheckOK, Detail: "disabled by configuration"}
	}
	path := catalog.DefaultPath()
	store, err := catalog.NewFile(path)
	if err != nil {
		return contract.DoctorCheck{Name: "embedding", Status: contract.CheckWarn, Detail: err.Error()}
	}
	vectors := embedding.New(store, embedding.CachePath(path))
	defer vectors.Close()
	if err := vectors.Probe(ctx); err != nil {
		return contract.DoctorCheck{Name: "embedding", Status: contract.CheckWarn, Detail: "local embedding failed: " + err.Error()}
	}
	count, err := vectors.Coverage(ctx)
	if err != nil {
		return contract.DoctorCheck{Name: "embedding", Status: contract.CheckWarn, Detail: err.Error()}
	}
	if count < catalogTotal {
		return contract.DoctorCheck{Name: "embedding", Status: contract.CheckWarn,
			Detail: fmt.Sprintf("model ready; %d/%d tools cached. The next search rebuilds missing embeddings.", count, catalogTotal)}
	}
	return contract.DoctorCheck{Name: "embedding", Status: contract.CheckOK,
		Detail: fmt.Sprintf("ready; model=%s vectors=%d", embedding.Model, count)}
}

func indexedToolCounts() (map[string]int, error) {
	store, err := catalog.NewFile(catalog.DefaultPath())
	if err != nil {
		return nil, err
	}
	tools, err := store.Tools(context.Background())
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int)
	for _, tool := range tools {
		counts[tool.ServerID]++
	}
	return counts, nil
}

func serverHealthChecks(results []downstream.Result, toolCounts map[string]int) []contract.DoctorCheck {
	if len(results) == 0 {
		return nil
	}
	out := make([]contract.DoctorCheck, 0, len(results))
	for _, result := range results {
		count := toolCounts[result.ServerID]
		check := contract.DoctorCheck{
			Name:   "server:" + result.ServerID,
			Status: contract.CheckOK,
			Detail: fmt.Sprintf("reachable; indexed tools: %d", count),
		}
		switch {
		case result.Skipped:
			check.Status = contract.CheckWarn
			check.Detail = fmt.Sprintf("disabled; indexed tools: %d", count)
		case result.Error != nil:
			check.Status = contract.CheckWarn
			check.Detail = fmt.Sprintf("unreachable: %s; indexed tools: %d", result.Error.Message, count)
		default:
			if result.Session != nil {
				_ = result.Session.Close()
			}
		}
		out = append(out, check)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
