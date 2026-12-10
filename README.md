<div align="center">

<img src="assets/ozy.png" alt="Ozy" width="400" />

# Ozy

**The local agent tool broker.**

*My name is Ozy, Thing of Things. Look on my MCP setup, ye Agent, and vibe!* — Ozymandias, probably.

<br/>

[![License](https://img.shields.io/badge/License-Apache_2.0-blue?style=for-the-badge&logo=apache&logoColor=white)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)](go.mod)
[![CI](https://img.shields.io/github/actions/workflow/status/rokasklive/ozy/ci.yml?style=for-the-badge&label=CI)](.github/workflows/ci.yml)
[![Beta](https://img.shields.io/badge/Status-Beta-yellow?style=for-the-badge)](https://github.com/rokasklive/ozy/releases)
[![MCP](https://img.shields.io/badge/MCP-Server-1f6feb?style=for-the-badge)](SPEC.md)
[![Evals](https://img.shields.io/badge/Evals-Local-blue?style=for-the-badge)](evals/BENCHMARKS.md)

</div>

---

## What is Ozy?

Ozy is a local **agent tool broker**. Configure your downstream MCP servers
once; Ozy discovers and indexes their tools into a persistent, searchable
catalog. Agents connect to Ozy and use `findTool` and `callTool` to discover and invoke the right downstream tool
**without loading the entire downstream tool universe into context**.

## Why?

Connecting an agent to many MCP servers usually means stuffing every tool
description into the model's context. That does not scale, and it does not
degrade gracefully when a server is offline.

Ozy fixes that by acting as a single, brokered entry point:

- **One stable agent interface** — two MCP tools, regardless of how
  many downstream servers you wire up.
- **Persistent catalog** — tools are indexed once and queried offline; no live
  re-discovery on every agent turn.
- **Hybrid search** — normalized lexical and local BGE scores are blended.
  Ozy checks explicit actions and provider requirements before recommending tools.
  The release includes the model and tokenizer.
- **Live-gated invocation** — `callTool` connects to a single downstream
  server at call time; the catalog is served even when servers are down.

## Quick start

1. Download the [release](https://github.com/rokasklive/ozy/releases) for your
   OS and architecture. Extract `ozy` (or `ozy.exe`) to a directory on your PATH.

2. Scaffold the default config:

```bash
ozy init
```

3. Add Ozy to your opencode MCP config:

```jsonc
{
  "mcp": {
    "ozy": {
      "type": "local",
      "command": ["ozy", "mcp"]
    }
  }
}
```

4. Add your downstream MCP servers to `~/.config/ozy/ozy.jsonc`, keeping the
   same opencode-compatible `mcp` shape.

5. Start your MCP client. Ozy builds the catalog and local embeddings on first
   discovery. Use `ozy doctor` to verify your configuration and `ozy index` to
   force a refresh.

To remove Ozy, run `ozy uninstall` (or
`go run github.com/rokasklive/ozy/cmd/ozy-install@latest uninstall`). It is
plan-first and conservative — your config and downstream MCP definitions are
kept unless you pass `--purge`.

## Usage

```bash
ozy init                       # scaffold a starter config
ozy mcp                        # serve to your agent — self-provisions + indexes + embeds
ozy search "search confluence wiki"   # find a tool (provisions on demand)
ozy describe atlassian.confluence_search
ozy call  atlassian.confluence_search --json '{"query":"crm migration","limit":5}'
ozy list                       # list indexed tools
ozy index                      # (optional) force a catalog + embedding refresh
ozy doctor                     # (optional) diagnose config, env, catalog, embedding health
ozy eval run                   # run the eval suite over the committed corpus
ozy uninstall                  # remove Ozy (plan-first; keeps config unless --purge)
```

For a plan-first bootstrap installer, run
`go run github.com/rokasklive/ozy/cmd/ozy-install@latest`.

Every command accepts a global `--format` flag: `human` (default), `json`
(single machine-readable document for agents and evals), or `concise`.

## Configuration

Ozy reads a single JSONC config at one of:

1. `--config <path>` or `$OZY_CONFIG`
2. `$XDG_CONFIG_HOME/ozy/ozy.jsonc` (or `~/.config/ozy/ozy.jsonc`)
3. `%AppData%\ozy\ozy.jsonc` on Windows

Run `ozy init` to scaffold a fully commented starter at the default path. The
shape is **opencode-compatible**, so existing `mcp.json` entries can be copied
in unchanged.

```jsonc
{
  "mcp": {
    "filesystem": {
      "type": "local",
      "command": ["filesystem-mcp", "--root", "."],
      "environment": { "OZY_ROOT": "{env:OZY_ROOT}" },
      "enabled": true,
      "timeout": 5000,        // discovery/connect budget (ms) used when indexing
      "callTimeout": 60000    // per-callTool budget (ms): connect + execute
    },
    "atlassian": {
      "type": "remote",
      "url": "https://mcp.example.com/v1/mcp",
      "headers": { "Authorization": "Bearer {env:ATLASSIAN_MCP_TOKEN}" },
      "oauth": false,
      "enabled": true
    }
  },
  "search":     { "lexical": { "enabled": true }, "semantic": { "enabled": true } },
  "budgets":    { "findTool": { "maxResults": 5 }, "callTool": { "maxResultBytes": 65536 } },
  "cache":      { "enabled": true, "ttlSeconds": 300, "maxEntries": 1024 }
}
```

**Secrets** belong in `{env:NAME}` references — `ozy doctor` reports
unresolved variables by name and never prints resolved secret values. The
catalog is stored at `$XDG_STATE_HOME/ozy/catalog.json` (override with
`$OZY_CATALOG` for tests).

Hybrid search is on by default and works offline over an indexed catalog.
Set `search.semantic.enabled` to `false` for lexical-only search. Vector caches
rebuild from the catalog when a model or tool changes. Older configs can retain
their `embedding` section during an upgrade.

## MCP tools

| Tool | Purpose |
| --- | --- |
| `findTool` | Pass `query` to discover a tool, or `toolRef` to inspect one tool’s exact input schema. |
| `callTool` | Invoke a downstream tool by its `toolRef` with validated arguments. |

When no indexed tool has enough evidence to match, `findTool` returns
`no_good_match` without suggesting a tool to call. Search for one capability
at a time using a short action and object, such as `search Jira issues with JQL`.
Include the provider when it matters, or use `server:ID` to require an exact
configured server ID. Put the JQL expression and other arguments in `callTool`.

Agents see enabled server names, such as Jira, before their first search.
The `findTool` description adds a few indexed tool names as discovery
completes, so an agent knows to look for an integration before reaching for
the browser or shell. Set `surface.capabilityBreadcrumb` to `false` to hide
these hints.

The CLI mirrors these operations through the same in-process broker, so the
CLI and MCP paths cannot drift.

## Documentation

- [**SPEC.md**](SPEC.md) — the living product specification. Start here for
  the full architecture, contract, and design.
- [**evals/BENCHMARKS.md**](evals/BENCHMARKS.md) — public discovery / invocation
  scoreboard over the committed corpus.
- [**examples/ozy.jsonc**](examples/ozy.jsonc) — annotated starter config.
- [**CONTRIBUTING.md**](CONTRIBUTING.md) — build, test, lint, and how to
  contribute.

## License

[Apache License 2.0](LICENSE). The bundled model is distributed under the [MIT license](internal/embedding/model/NOTICE.txt).
