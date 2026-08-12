# Agent Feedback Framework

Agent Feedback Framework (`af`) is an open-source, headless control plane for AI decisions whose ground truth arrives later. It records immutable recommendations and evidence, attaches delayed outcomes, runs periodic or on-demand LLM judges, and applies explicit gates before a prompt can be promoted.

It is intentionally not another tracing dashboard. Existing OpenTelemetry-compatible systems can own trace visualization; `af` owns the durable feedback lifecycle.

## Current capabilities

- Immutable, content-hashed decisions and evidence manifests.
- Information-cutoff validation to reject future evidence.
- Append-only, revisioned delayed outcomes.
- Versioned judge definitions and policies.
- Always, periodic-sample, risk-triggered, on-demand, and disabled judge modes.
- Reproducible sampling windows and idempotent judge jobs.
- Provider-neutral judge webhook with structured output.
- Content-hashed frozen datasets and provider-neutral candidate replay.
- PostgreSQL job leases using `FOR UPDATE SKIP LOCKED`.
- Protection against stale workers and duplicate model calls after redelivery.
- Immutable prompts, optimistic deployment revisions, completed-replay verification, promotion gates, and rollback.
- Reference stock labeler, Brier score, and benchmark-relative directional accuracy.
- In-memory backend for tests and PostgreSQL backend for durable deployments.

The design contracts are in [SPECIFICATION.md](SPECIFICATION.md) and [ARCHITECTURE.md](ARCHITECTURE.md).

## Run locally

Requirements: Docker with Compose.

```bash
docker compose -f deploy/compose/docker-compose.yml up --build
```

Then run the stock recommendation and judge example:

```bash
sh examples/stocks/demo.sh
```

The API listens on `http://localhost:8080`. Every tenant-scoped request currently requires `X-Tenant-ID`. `X-Actor-ID` is recorded for deployment operations.

For a process-local development run without PostgreSQL:

```bash
go run ./cmd/af-control
```

## LLM judge integration

The built-in `rule` judge is deterministic and intended for smoke tests. A real LLM judge is connected through the generic webhook provider:

```bash
AF_JUDGE_WEBHOOK_URL=https://judge.internal/v1/evaluate
AF_JUDGE_WEBHOOK_TOKEN=secret-reference
```

Register the judge definition with `"provider": "webhook"`. The webhook receives:

```json
{
  "decision": {},
  "outcome": null,
  "definition": {}
}
```

It must return a structured result:

```json
{
  "overall_score": 0.82,
  "verdict": "pass",
  "criteria": {
    "evidence_grounding": {"score": 0.9, "reason": "All material claims are cited."}
  },
  "unsupported_claim_ids": [],
  "critique": "The recommendation is grounded but could state stronger invalidation conditions.",
  "judge_confidence": 0.78,
  "abstained": false,
  "input_tokens": 1400,
  "output_tokens": 180,
  "estimated_cost_usd": 0.006
}
```

The framework fills result identity, decision lineage, model, prompt, rubric, trigger, trial, latency, and timestamps from immutable server-side records.

## API surface

```text
POST /v1/decisions
GET  /v1/decisions/{id}
POST /v1/decisions/{id}/outcomes
POST /v1/decisions/{id}/judge
GET  /v1/decisions/{id}/judge-results

POST /v1/judge-definitions
POST /v1/judge-policies
POST /v1/judge-policies/{id}/run

POST /v1/datasets/freeze
GET  /v1/datasets/{id}
POST /v1/evaluations
GET  /v1/evaluations/{id}
GET  /v1/evaluations/{id}/samples

POST /v1/prompts
POST /v1/deployments
GET  /v1/deployments/{id}
POST /v1/deployments/{id}/promote
POST /v1/deployments/{id}/rollback
```

Judge policy durations use Go duration strings such as `"24h"` or `"30m"`.

## Production configuration

| Variable | Purpose | Default |
|---|---|---|
| `AF_HTTP_ADDR` | API bind address | `:8080` |
| `AF_DATABASE_URL` | PostgreSQL connection URL; empty selects memory | empty |
| `AF_AUTO_MIGRATE` | Apply embedded schema on startup | `false` |
| `AF_SCHEDULER_INTERVAL` | Scan interval for enabled judge policies | `30s` |
| `AF_JUDGE_WEBHOOK_URL` | Provider-neutral LLM judge endpoint | empty |
| `AF_JUDGE_WEBHOOK_TOKEN` | Bearer token passed to judge endpoint | empty |
| `AF_REPLAY_WEBHOOK_URL` | Candidate prompt replay endpoint | empty |
| `AF_REPLAY_WEBHOOK_TOKEN` | Bearer token passed to replay endpoint | empty |

Run multiple API replicas and workers against the same PostgreSQL database. Scheduling is safe on every replica because windows and jobs use stable idempotency keys. Job completion requires the current lease owner, preventing stale workers from committing after re-leasing.

For production, run schema changes as a controlled migration step rather than setting `AF_AUTO_MIGRATE=true` on every replica.

## Development

```bash
make test
make build
```

Tests cover evidence cutoffs, deterministic sampling, redelivery deduplication, lease ownership, calibration gates, promotion, rollback, and objective stock metrics.

## Maturity

This repository is an executable v0.1 core, not a complete 1.0 platform. The next production layers are:

- Transactional outbox publication to NATS JetStream.
- Distributed replay sharding and aggregate metric reducers beyond the current durable per-sample replay.
- Judge-human calibration workflows and drift aggregation.
- OpenTelemetry traces and Prometheus metrics.
- OIDC/RBAC, stronger tenant isolation, and secret-store integration.
- S3-compatible evidence objects for large payloads.
- Kubernetes manifests and separate control/worker processes.

These are already specified in the architecture; they should be added without changing the public decision, judge, outcome, or promotion contracts.

## License

Apache-2.0. See [LICENSE](LICENSE).
