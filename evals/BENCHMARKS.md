# Ozy Benchmarks

**Verdict: PASS ✅**

_Generated 2026-12-02T17:44:31Z · local checkout based on `269e88a39175` · corpus v1 · model `real-embedding (hybrid)` · semantic leg ran_

> Public scoreboard. Metric definitions, calibration, and gold-set hygiene rules live in [METHODOLOGY.md](METHODOLOGY.md).

## Discovery

| Scope | N | Top-1 | Top-3 | MRR | Wrong-server | No-match correct |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| overall | 200 | 100.0% | 100.0% | 1.000 | — | 100.0% |
| ambiguous | 3 | 100.0% | 100.0% | 1.000 | — | — |
| calendar | 20 | 100.0% | 100.0% | 1.000 | — | — |
| core_valid | 25 | 100.0% | 100.0% | 1.000 | — | — |
| documents | 18 | 100.0% | 100.0% | 1.000 | — | — |
| lexical | 10 | 100.0% | 100.0% | 1.000 | — | — |
| natural | 25 | 100.0% | 100.0% | 1.000 | — | — |
| no_match | 88 | 0.0% | 0.0% | 0.000 | — | 100.0% |
| semantic | 8 | 100.0% | 100.0% | 1.000 | — | — |
| transfer | 24 | 100.0% | 100.0% | 1.000 | — | — |
| wrong_server | 4 | 100.0% | 100.0% | 1.000 | 0.0% | — |

## Invocation & repair

| N | Valid-arg | First-call | Repair | Schema-drift caught | Offline handled | Error clarity |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 10 | 100.0% | 100.0% | 100.0% | 100.0% | 100.0% | 100.0% |

## Agent ergonomics & CLI↔MCP parity

| N | Decision | Instruction | Error disposition | Within budget | Parity |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 9 | 100.0% | 100.0% | 100.0% | 100.0% | 100.0% |

## Token economy

Direct-MCP loads **1647** tokens of tool schemas at startup; Ozy loads **276** (its two tools) — a **83%** reduction. _Estimator: chars/4 heuristic._

| Path | Startup tokens | Tokens-to-success | Largest payload | Broker calls |
| --- | ---: | ---: | ---: | ---: |
| Direct-MCP | 1647 | 1660 | — | 1 |
| Ozy | 276 | 634 | 307 | 2 |

## Performance (latency)

| Path | p50 (µs) | p95 (µs) | ops/sec |
| --- | ---: | ---: | ---: |
| lexical | 227.25 | 240.83 | 4367 |
| fusion | 0.04 | 0.25 | 8855827 |
| end-to-end | 225.29 | 269.83 | 3993 |
| semantic | 58708.83 | 135573.17 | 14 |

_Latency is environment-dependent and reported, not gated; see the run host in the provenance line._

## Result cache effectiveness

Over a fixed repeated-call workload, **50%** of cacheable broker operations were served from cache (3 of 6), avoiding **520** tokens of re-fetched downstream/search payload. _Reduction = served / cacheable; reported, write tools are never cached._

| Cacheable ops | Served from cache | Delegated | Reduction | Response tokens (executed/total) |
| ---: | ---: | ---: | ---: | ---: |
| 6 | 3 | 5 | 0.500 | 614 / 1134 |

## Gates

| Gate | Bound | Threshold | Actual | Result |
| --- | --- | ---: | ---: | --- |
| `discovery.calendar.top1` | min | 0.950 | 1.000 | ✅ pass |
| `discovery.calendar.top3` | min | 0.950 | 1.000 | ✅ pass |
| `discovery.core_valid.top1` | min | 0.450 | 1.000 | ✅ pass |
| `discovery.core_valid.top3` | min | 0.650 | 1.000 | ✅ pass |
| `discovery.core_valid.mrr` | min | 0.550 | 1.000 | ✅ pass |
| `discovery.documents.top1` | min | 0.940 | 1.000 | ✅ pass |
| `discovery.documents.top3` | min | 0.940 | 1.000 | ✅ pass |
| `discovery.lexical.top1` | min | 0.700 | 1.000 | ✅ pass |
| `discovery.lexical.top3` | min | 0.900 | 1.000 | ✅ pass |
| `discovery.lexical.mrr` | min | 0.780 | 1.000 | ✅ pass |
| `discovery.natural.top1` | min | 0.920 | 1.000 | ✅ pass |
| `discovery.natural.top3` | min | 0.920 | 1.000 | ✅ pass |
| `discovery.no_match.noMatchCorrectness` | min | 1.000 | 1.000 | ✅ pass |
| `discovery.overall.top1` | min | 0.840 | 1.000 | ✅ pass |
| `discovery.overall.top3` | min | 0.840 | 1.000 | ✅ pass |
| `discovery.semantic.top1` | min | 0.875 | 1.000 | ✅ pass |
| `discovery.semantic.top3` | min | 0.875 | 1.000 | ✅ pass |
| `discovery.semantic.mrr` | min | 0.875 | 1.000 | ✅ pass |
| `discovery.transfer.top1` | min | 1.000 | 1.000 | ✅ pass |
| `discovery.transfer.top3` | min | 1.000 | 1.000 | ✅ pass |
| `discovery.wrong_server.top1` | min | 0.500 | 1.000 | ✅ pass |
| `discovery.wrong_server.wrongServerRate` | max | 0.400 | 0.000 | ✅ pass |
| `invocation.validArgumentRate` | min | 1.000 | 1.000 | ✅ pass |
| `invocation.firstCallSuccess` | min | 1.000 | 1.000 | ✅ pass |
| `invocation.repairSuccess` | min | 1.000 | 1.000 | ✅ pass |
| `invocation.schemaErrorRate` | min | 1.000 | 1.000 | ✅ pass |
| `invocation.offlineHandledRate` | min | 1.000 | 1.000 | ✅ pass |
| `invocation.errorClarity` | min | 1.000 | 1.000 | ✅ pass |
| `ergonomics.decisionRate` | min | 1.000 | 1.000 | ✅ pass |
| `ergonomics.instructionRate` | min | 1.000 | 1.000 | ✅ pass |
| `ergonomics.errorDispositionRate` | min | 1.000 | 1.000 | ✅ pass |
| `ergonomics.withinBudgetRate` | min | 1.000 | 1.000 | ✅ pass |
| `ergonomics.parityRate` | min | 1.000 | 1.000 | ✅ pass |
| `tokens.startupReduction` | min | 0.500 | 0.832 | ✅ pass |
| `cache.redundantCallReduction` | min | 0.400 | 0.500 | ✅ pass |

## Gold-set hygiene warnings

- `give everyone a heads up that the release is out` (semantic): lexical-only search already qualifies an acceptable tool at rank one (slack.post_message)
- `what's on my schedule for tomorrow` (semantic): lexical-only search already qualifies an acceptable tool at rank one (gcalendar.list_events)
- `trace parseConfig back to its declaration` (semantic): lexical-only search already qualifies an acceptable tool at rank one (opengrok.get_definition)
- `track down the chat where we discussed pricing` (semantic): lexical-only search already qualifies an acceptable tool at rank one (slack.search_messages)
- `pull up the customer records from the warehouse` (semantic): lexical-only search already qualifies an acceptable tool at rank one (postgres.run_query)
- `file a bug for the broken checkout flow` (semantic): lexical-only search already qualifies an acceptable tool at rank one (jira.create_issue)

---
_Generated by `ozy eval`. Do not edit by hand — regenerate with `ozy eval run`._
