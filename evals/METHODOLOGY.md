# Ozy eval methodology

This is the rigorous companion to [BENCHMARKS.md](BENCHMARKS.md). The scoreboard is
the at-a-glance summary; this document holds the metric definitions, the
calibration procedures, the gold-set hygiene rules, and the known weaknesses the
suite has surfaced. If you want to know *exactly* what a number means or how a
gate was chosen, it is here.

The suite implements the eval framework in [`SPEC.md`](../SPEC.md) §14. It is
**definitive**: every change to Ozy is expected to measure against it, and the
committed [baseline snapshot](snapshots/baseline.json) is the reference the next
run is diffed against.

---

## Discovery metrics

For each labeled intent the harness asks the real search engine to rank the whole
corpus catalog, then scores the candidates that pass the relevance check against the intent's `acceptable`
toolRef set. Definitions, over the set of *matchable* cases (those with a
non-empty `acceptable` list):

| Metric | Definition |
| --- | --- |
| **Top-1** | fraction where rank 1 is an acceptable tool |
| **Top-3** | fraction where an acceptable tool appears in ranks 1–3 |
| **MRR** | mean of `1/rank` of the first acceptable tool (0 if none appear) |
| **Wrong-server rate** | among `wrong_server` cases, fraction where rank 1 is the *right capability on the wrong server* — i.e. not acceptable, different server, same leading operation token (e.g. another `search_*`). Lower is better. |
| **No-match correctness** | among `no_match` cases (empty `acceptable`), fraction where the broker returns `no_good_match` with a populated catalog. |

Metrics are reported **per category** and as an **overall** roll-up (matchable
metrics over all matchable cases; no-match correctness over all no-match cases;
wrong-server rate over all wrong-server cases). The `core_valid` scope keeps
the original 25 matchable cases comparable across revisions. The `natural`
scope adds 25 realistic capability requests. The `transfer` scope contains 24
additional requests fixed before the query-normalization changes. The
`documents` scope covers wiki and file requests. The `calendar` scope covers
schedule and availability lookup along with event booking. The `no_match` scope includes
same-provider action mismatches, unavailable providers, and unrelated tasks.

Because retrieval is deterministic, these are exact point metrics — there is no
sampling. Reliability sampling (Pass@k / Pass^k) is intentionally *not* used here;
it is reserved for any future agent-in-the-loop scenario.

## Hybrid ranking and the calibrated constants

Lexical ranking uses field-weighted BM25. Evaluation and live discovery
share a catalog builder. The bundled BGE model embeds concise tool metadata.
The weighted blend combines saturated BM25 with cosine similarity normalized
to the observed score range:

```text
lexical = BM25 / (BM25 + 6)
semantic = clamp((cosine - 0.45) / 0.35, 0, 1)
score = 0.20 * lexical + 0.80 * semantic
```

Recognized actions and provider requirements determine which tools can
qualify. Both rankers use the capability text after extracting recognized
provider qualifiers. Grounded normalization fills gaps such as `PR` and
`pull request`, while preserving the original capability wording.
Compatible tools still need normalized BM25 of at least 0.35 or
BGE cosine of at least 0.57. The score gap between qualifying candidates
determines `use` versus `ambiguous`. Only qualifying candidates count toward
the discovery metrics.

[The A/B test](../internal/eval/retrieval_ab_test.go) runs real BGE inference
over the committed corpus, holds metadata, action checks, provider checks, and
relevance floors fixed, and compares score blending with reciprocal rank
fusion (k = 60). The production constants live in
[fusion.go](../internal/search/fusion.go).

| Ranking in the score-blending comparison | Top-1 | Top-3 | False matches |
| --- | ---: | ---: | ---: |
| Previous hybrid search | 29/50 | 36/50 | 24/34 |
| Updated metadata and checks with RRF | 41/50 | 43/50 | 0/34 |
| Updated metadata and checks with score blending | 43/50 | 43/50 | 0/34 |

The original 25 matchable cases improved from 20 to 25 at rank one and
from 22 to 25 in the top three. On the additional natural-language cases,
18 of 25 landed in the top three.

## Query normalization and phrasing

| Matched cohort | Hybrid top-1 before → after | Hybrid top-3 before → after |
| --- | ---: | ---: |
| Original natural-language requests | 18/25 → 25/25 | 18/25 → 25/25 |
| Fresh natural-language requests | 15/24 → 21/24 | 16/24 → 22/24 |

False matches stayed at 0/34 on the existing absence probes and fell from 7/22
to 0/22 on fresh negatives. Both hybrid and lexical-only search refused all
56 negatives after the change.

In a paired query-form run, each of the 24 fresh requests was also written as
a short action–object phrase and as a keyword query with concrete tool
vocabulary. The variants kept the same target tool and catalog. Some variants
named the provider where the original implied it, so the comparison measures
the full phrasing change. The short
action–object and keyword variants both reached 24/24 at rank one after the
change. The `findTool` description recommends the short form with any required
provider, as in `search Jira issues with JQL`. Arguments such as the JQL
expression belong in `callTool`.

## Document and file retrieval

The two remaining top-three misses in the transfer set were phrased as a wiki
write-up by topic and the contents of a local changelog. Both were below the
relevance floors. The updated search uses the requested object and location
to distinguish wiki search from a page lookup by ID, and file discovery from
opening a local file.

| Cohort | Hybrid top-1 before → after | Hybrid top-3 before → after |
| --- | ---: | ---: |
| Existing transfer requests | 21/24 → 23/24 | 22/24 → 24/24 |
| Fresh document and file requests | 10/18 → 18/18 | 10/18 → 18/18 |

Both groups ran against the same catalog and expected tools before and after the
change. False matches fell from 4/16 to 0/16 on fresh unsupported operations and
stayed at 0/56 on the previous negatives.

## Calendar availability

The final top-one miss asked about personal availability. Both candidates
matched the word `calendar`, and the embedding similarity was slightly higher
for event creation. The calendar parser now recognizes common ways of asking
about existing commitments and checks that a candidate can read the calendar.
Requests for multi-calendar or room availability require evidence that the
candidate can query that scope.

| Cohort | Hybrid top-1 before → after | Hybrid top-3 before → after |
| --- | ---: | ---: |
| Existing transfer requests | 23/24 → 24/24 | 24/24 → 24/24 |
| Fresh schedule and availability checks | 6/13 → 13/13 | 9/13 → 13/13 |
| Fresh event bookings | 7/7 → 7/7 | 7/7 → 7/7 |

The fresh queries were fixed before implementation. False matches fell from
6/16 to 0/16 on fresh unsupported operations and stayed at 0/72 on the
previous negatives.

## Invocation and repair metrics

The invocation family drives `broker.CallTool` against an in-process fixture
downstream (the same connector/session seam the broker uses in production) over
the `invocation/*.json` scenarios. Metrics, each a rate over the scenarios in its
family:

| Metric | Definition |
| --- | --- |
| **Valid-argument rate** | of calls expected to be schema-valid (success first calls + repair corrected calls), the fraction that validate against the cataloged schema |
| **First-call success** | of `success` scenarios, the fraction whose first broker call returns `ok` |
| **Repair success** | of `repair` scenarios, the fraction where the first call fails with the expected structured error **and** the corrected call then succeeds |
| **Schema-drift caught** | of `TOOL_SCHEMA_CHANGED` scenarios, the fraction correctly surfaced as drift |
| **Offline handled** | of `DOWNSTREAM_SERVER_OFFLINE` scenarios, the fraction correctly surfaced as offline |
| **Error clarity** | of all observed structured errors, the fraction that carry a type, a non-empty `agentInstruction`, and a non-retry-amplifying disposition |

**What runs through the broker vs. what is modeled.** Ozy's broker delegates
argument validation to the downstream server and does not yet detect schema drift
(retuning that is an explicit non-goal of this change). So the harness *models*
the agent-side checks an agent performs against the schema preview or exact reference lookup
output: argument validation against the cataloged schema produces
`ARGUMENT_VALIDATION_FAILED`, and arguments valid against the catalog but invalid
against the scenario's `liveSchema` produce `TOOL_SCHEMA_CHANGED`. The corrected
repair call and the offline path run through the real `broker.CallTool` seam. A
"non-amplifying" disposition means the error is non-retryable, or retryable only
behind a precondition (backoff, a health check, a refresh) rather than inviting an
immediate unbounded retry.

## Agent ergonomics and parity

The ergonomics family exercises each `ergonomics/*.json` case on **both** the CLI
`--format json` path and the in-process MCP adapter over one shared broker, then
applies structural §4.5/§9/§13 checks, organized by the agent-ergonomics domains:

| Metric | Domain | Definition |
| --- | --- | --- |
| **Decision rate** | decision clarity | every `findTool` result carries an explicit, known decision value |
| **Instruction rate** | actionable guidance | every `findTool` result has a `nextAction` or a grounded `agentInstruction` that names a concrete step — a response that merely restates the query is flagged |
| **Error disposition rate** | recoverability | every structured error carries a type and a retry disposition |
| **Within-budget rate** | response economy | each rendered response stays under the per-surface §13 byte budget (findTool returns a schema *preview*, never full schemas) |
| **Parity rate** | surface consistency | the CLI and MCP surfaces produce the same decision, selected toolRef, and error type for the same input |

Parity is measured against the **real** MCP adapter: the harness stands up
`internal/mcp` over an in-memory transport and calls `findTool` and
`callTool` through a client session, so a future divergence in either adapter is
caught, not assumed away.

## Token economy

Token-economy metrics (startup schema tokens, tokens-to-success, largest payload,
broker calls; direct-MCP baseline vs Ozy) use a documented, swappable estimator.
The default is a `chars/4` heuristic (see [`internal/eval/token.go`](../internal/eval/token.go));
the run provenance records which estimator produced the numbers. The headline §13
story — Ozy exposes two tool schemas vs. the whole downstream universe at startup —
is a ratio and is robust to estimator choice (the suite asserts this by re-running
with a one-token-per-rune estimator). A real BPE tokenizer can replace the default
without touching metric code. **Startup tokens** sum each tool's name +
description + full input schema (direct-MCP: every cataloged tool; Ozy: the two
Ozy tools). **Tokens-to-success** adds the per-task exchange to startup: direct
pays the full universe up front then one call; Ozy loads two tool schemas
then `findTool` → `callTool`, with a reference lookup when needed.

## Performance (latency)

`RunLatency` samples each retrieval path `latencyIters` times (after a warmup) and
reports p50/p95 (microseconds) and throughput for the lexical ranker, the
decision step on a precomputed ranking, the end-to-end broker `findTool` path, and — when
the gated leg ran — the real semantic path. Latency is **environment-dependent**,
so it is reported with the run host in the provenance line and is **never gated**;
the `testing.B` benchmarks in [`perf_test.go`](../internal/eval/perf_test.go)
remain the tool for local A/B comparison.

## Gold-set hygiene rules

The gold sets only stay meaningful if they are honest:

1. **No lexical freebies in the `semantic` category.** A semantic-paraphrase intent
   must not echo the target tool's name or distinctive description words. The
   harness checks this: `Hygiene` runs lexical-only search over every
   `semantic` intent and **flags any the lexical ranker already qualifies at
   rank 1**. Retain the original intents for historical comparisons. When
   normalization makes a paraphrase lexically retrievable, the warning records
   that the case now also exercises lexical normalization.
2. **Every label carries a rationale.** The loader rejects any case without one.
3. **`acceptable` refs must exist** in the corpus catalog; the loader rejects
   dangling references with a file-and-field error.
4. **`no_match` means empty `acceptable`** and tests refusal, not retrieval.
5. **Adding/retiring labels** is a data-only edit under `evals/data/`; never encode
   a case in Go. Justify the change in the PR so the set does not silently drift
   into a test the system is guaranteed to pass.

## Thresholds: seed low, ratchet up

Gate thresholds in [`data/thresholds.json`](data/thresholds.json) are seeded **at
or just below the measured baseline** so the baseline run is green, then
ratcheted upward as improvements land. A gate marked `requiresSemanticLeg` is
*skipped* (not failed) when a run did not exercise the real embedding model, so
the fast lexical CI stays green while the definitive semantic numbers come from
the opt-in CLI run. The Go test suite also runs the bundled-model
relevance check. The `no_match` gate requires every absent-capability probe
to return `no_good_match` in both lexical-only and hybrid runs.

## Bundled model selection

The model comparison used the 24-tool catalog and 25 matchable discovery
intents in this repo. Both quantized ONNX models ran through the same
CGO-disabled Hugot/GoMLX backend. The comparison scored cosine similarity
without lexical fusion to isolate the model choice. BGE used first-token
pooling with its recommended retrieval query prefix. E5 used masked mean
pooling with its query and passage prefixes.

| Candidate | Top-1 | Top-3 | MRR | Paraphrases top-1 |
| --- | ---: | ---: | ---: | ---: |
| BGE-small-en-v1.5, portable quantized export | 22/25 | 24/25 | 0.917 | 5/8 |
| E5-small-v2, quantized export | 21/25 | 24/25 | 0.901 | 4/8 |

In the initial model comparison, with BM25 and Reciprocal Rank Fusion enabled,
both models reached 19/25
top-1 and 22/25 top-3. BGE had slightly higher mean reciprocal rank overall
(0.836 vs. 0.831) and on the paraphrase subset (0.550 vs. 0.535).

The portable BGE export is bundled. The old optimized export requires a
fused ONNX operator that the pure-Go backend failed to execute. The bundled
hybrid path is evaluated separately with `ozy eval run --semantic`.

## Scope of the abstention check

The absent-capability cases test a small closed catalog. The score floors
measure evidence of fit. A query similar to an indexed tool can still be
misclassified when the missing capability differs in a subtle way.

## Judgment-heavy metrics

Instruction usefulness and repair usefulness (`SPEC.md` §14) are graded by
human/review-board against a rubric, **not** an automated LLM judge — there is no
calibrated judge yet, and a miscalibrated judge is worse than none. The rubric
scaffold and scoring template live alongside the ergonomics family as it lands.
