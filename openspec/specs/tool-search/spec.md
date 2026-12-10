# tool-search

## Purpose

Define Ozy's catalog-backed hybrid search: ranking indexed tools for a
`findTool` capability query with a mandatory lexical signal and an optional
semantic signal, returning the single best tool with one runner-up, and
degrading gracefully when semantic search is unavailable (SPEC.md §10).

## Requirements

### Requirement: Hybrid ranking over the persistent catalog

Ozy SHALL rank cataloged tools for a `findTool` capability query by combining a mandatory lexical relevance signal with an optional semantic relevance signal into a single explainable ranking (`SPEC.md` §10.3). Ranking SHALL operate over the persistent catalog's indexed fields — server id, server labels, downstream tool name, title, description, input-schema field names and descriptions, annotations, examples, and capability aliases (`SPEC.md` §10.2) — and SHALL NOT require connecting to downstream servers to produce a result. When a semantic signal is available, the ranking SHALL use a weighted blend of normalized lexical and semantic scores. The bundled local model SHALL produce the semantic scores. Production and evaluation SHALL share tool normalization, and duplicate aliases SHALL contribute lexical evidence only once.

#### Scenario: The most relevant cataloged tool ranks first

- **WHEN** an agent calls `findTool` with a capability query and the catalog contains a tool whose indexed fields clearly match that intent
- **THEN** Ozy ranks that tool ahead of less relevant cataloged tools using the lexical baseline, without connecting to any downstream server

#### Scenario: Lexical and semantic scores are blended when semantic search is available

- **WHEN** semantic search is enabled and the local embedding model returns a semantic ranking for a `findTool` query
- **THEN** Ozy normalizes the lexical and semantic scores and combines them into one ranking

#### Scenario: Provider and operation requirements restrict recommendations

- **WHEN** a query specifies a provider or requests a recognizable action
- **THEN** Ozy checks candidate tool metadata for compatibility, so an unsupported action or provider yields `no_good_match` if no other candidate qualifies
- **AND** an explicit `server:ID` restricts the search to that exact configured server ID

### Requirement: findTool returns the top match and one runner-up

For a non-empty catalog where the top-ranked tool clears the confidence floor and is sufficiently separated from the next candidate, `findTool` SHALL return `decision: use` with the single best tool in `selected` (carrying its `toolRef`, a bounded schema preview, and live/freshness status), a `confidence`, a `reason` explaining the match, the next-best tool as exactly one entry in `alternatives`, and a `nextAction` directing the agent to call `findTool` with a `toolRef` for the selected `toolRef`.

#### Scenario: A confident query returns one best tool and one runner-up

- **WHEN** an agent calls `findTool` and one cataloged tool is the clear best match
- **THEN** Ozy returns `decision: use`, a `selected` best tool with a schema preview and status, a `confidence`, a `reason`, exactly one runner-up in `alternatives`, and a `nextAction` pointing at `findTool` with a `toolRef` for the selected `toolRef`

#### Scenario: The response explains why the tool matched

- **WHEN** `findTool` selects a tool
- **THEN** the `reason` names the basis for the match — for example the matched lexical term(s) and/or the matched semantic intent — rather than restating the query

#### Scenario: Response stays within the findTool budget

- **WHEN** `findTool` returns a selected tool and a runner-up
- **THEN** it returns a schema preview rather than full schemas and does not exceed the configured `budgets.findTool` result limits (`SPEC.md` §13)

### Requirement: Ambiguous, no-match, and empty-catalog decisions are explicit

`findTool` SHALL map ranking outcomes to explicit decisions: when the top two candidates are too close to separate confidently it SHALL return `ambiguous` and surface both for the agent to choose; when no candidate clears the confidence floor it SHALL return `no_good_match`; when the catalog has no indexed tools it SHALL return `catalog_empty`. The eligibility floors for `no_good_match` SHALL be evaluated against the underlying lexical relevance and semantic similarity. The blended score SHALL order qualifying candidates and determine whether their scores are close enough for ambiguity. Every such response SHALL remain instructional and SHALL NOT instruct the agent to infer that the capability is unavailable.

#### Scenario: Closely-ranked candidates yield an ambiguous decision

- **WHEN** the two best-ranked tools have scores too close to separate confidently
- **THEN** Ozy returns `decision: ambiguous`, surfaces both candidates, and instructs the agent to inspect them with `findTool` with a `toolRef` or choose between them rather than auto-selecting

#### Scenario: A query below the component-score floor yields no_good_match

- **WHEN** no cataloged tool clears the confidence floor on either the lexical or semantic component score for a query
- **THEN** Ozy returns `decision: no_good_match` with guidance to refine the query or run diagnostics, and does not fabricate a selection

#### Scenario: An empty catalog yields catalog_empty

- **WHEN** an agent calls `findTool` while the catalog has no indexed tools
- **THEN** Ozy returns `decision: catalog_empty`, instructs the agent not to infer the capability is unavailable, and directs it toward indexing or `ozy doctor` (`SPEC.md` §9.1)

### Requirement: Graceful degradation from semantic to lexical search

`findTool` SHALL produce a ranked decision using the lexical baseline alone when semantic search is disabled, when the local embedding model is unavailable, or when a semantic query fails or times out. Degradation SHALL be surfaced explicitly and SHALL NOT cause `findTool` to fail (`SPEC.md` §4.10, §10.1).

#### Scenario: Semantic disabled falls back to lexical ranking

- **WHEN** semantic search is disabled in configuration
- **THEN** `findTool` returns a ranked decision from the lexical baseline without error

#### Scenario: Embedded model unavailable is surfaced, not failed

- **WHEN** semantic search is enabled but the local embedding model is unavailable
- **THEN** `findTool` still returns a lexical-ranked decision and surfaces that semantic search was unavailable (degraded mode) rather than returning a hard failure

#### Scenario: A failed semantic query degrades for that query

- **WHEN** the local embedding model is healthy but a specific `query` request errors or times out
- **THEN** `findTool` returns the lexical-ranked decision for that query and surfaces degraded mode rather than propagating the failure

### Requirement: Catalog-backed retrieval tolerates offline downstream servers

`findTool` SHALL rank and return tools from the persistent catalog even when their downstream servers are currently unreachable, marking results with their catalog freshness, because search is stale-tolerant while invocation remains live-gated (`SPEC.md` §4.4, §4.6).

#### Scenario: A cataloged tool is still discoverable while its server is offline

- **WHEN** a tool was previously indexed and its downstream server is now unreachable
- **THEN** `findTool` can still rank and return that tool, marked with its freshness, without blocking on a live connection, while leaving live-callability to be verified at `callTool`
