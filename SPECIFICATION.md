# Agent Feedback Framework Specification

Status: Draft v0.1  
Date: 2026-08-12

## 1. Purpose

This document specifies an open-source framework for running agentic pipelines whose quality can be measured using delayed real-world outcomes. The framework executes versioned pipelines, records immutable decisions and evidence, resolves outcomes later, evaluates predictions, creates prompt candidates, replays candidates against point-in-time datasets, and promotes or rejects candidates through explicit policies.

The stock-news recommender is the reference use case:

1. Every morning, search and analyze current news for each portfolio ticker.
2. Produce a cited summary and a measurable forecast.
3. After market close, collect the realized market outcome.
4. Evaluate forecast and analysis quality.
5. Periodically produce and test prompt candidates.
6. Promote a candidate only after offline replay and online shadow or canary gates pass.

The framework is domain-neutral. Applications provide pipeline nodes, outcome resolvers, labelers, metrics, candidate generators, and promotion policies.

## 2. Normative Language

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** describe requirement strength.

## 3. Goals

The framework MUST:

- Execute bounded, versioned agentic pipelines concurrently.
- Persist enough state to recover safely from process and node failures.
- Record every externally visible decision before its outcome becomes available.
- Preserve the evidence and configuration visible at decision time.
- Support delayed, revised, or unavailable outcomes.
- Evaluate deterministic and model-based quality metrics separately.
- Keep every recommendation evaluation-ready and support periodic, risk-triggered, and on-demand LLM judging.
- Reproduce historical inputs without future-data leakage.
- Compare champion and challenger prompt versions on identical samples.
- Gate prompt deployment using explicit, auditable policies.
- Support shadow, canary, promotion, rollback, and manual approval.
- Remain deployable with open-source infrastructure and portable interfaces.
- Expose operational, cost, latency, and quality telemetry.

## 4. Non-goals

Version 1 does not attempt to:

- Provide a visual no-code pipeline designer.
- Implement an unrestricted autonomous agent.
- Guarantee that a forecast is financially profitable.
- Perform automatic trading or portfolio execution.
- Replace a feature store, data warehouse, or full experiment-tracking platform.
- Train or fine-tune foundation models.
- Automatically promote self-generated prompts without configured safety gates.
- Provide exactly-once execution across arbitrary external systems.

The framework provides effectively-once persisted effects through idempotency, leases, transactions, and deduplication while accepting at-least-once message delivery.

## 5. Design Principles

### 5.1 Deterministic shell, probabilistic core

Scheduling, limits, retries, state transitions, validation, storage, and promotion are deterministic. Models perform bounded tasks such as extraction, classification, summarization, reasoning, and candidate generation.

### 5.2 Immutable lineage

A production decision MUST reference immutable versions of its pipeline, prompts, model configuration, tools, output schema, and evidence snapshot.

### 5.3 Point-in-time correctness

Replay inputs MUST contain only information that was available at the original decision cutoff. Live retrieval MUST NOT be used as a substitute for a missing historical evidence snapshot.

### 5.4 Explicit uncertainty

Applications SHOULD produce calibrated probabilities, confidence, abstention reasons, and structured limitations rather than only narrative recommendations.

### 5.5 Safe optimization

Candidate generation MAY be automatic. Production promotion MUST be controlled by minimum sample sizes, statistical and operational gates, rollout stages, and rollback rules.

### 5.6 Replaceable infrastructure

Core contracts MUST NOT depend on a proprietary workflow, model, search, vector, object-storage, or observability provider.

## 6. Core Concepts

| Concept | Definition |
|---|---|
| Pipeline | A versioned directed workflow of deterministic, tool, model, and control nodes. |
| Run | One execution of a pipeline version for a set of subjects. |
| Subject | The entity being analyzed, such as a ticker, support ticket, transaction, or user. |
| Decision | An immutable, measurable output produced for a subject at a defined cutoff and horizon. |
| Evidence snapshot | Content-addressed inputs visible to the pipeline at decision time. |
| Outcome | Real-world data observed after a decision, potentially revised or unavailable. |
| Label | A domain interpretation derived from a decision and outcome. |
| Evaluation sample | Decision, evidence, outcome, labels, and lineage assembled for scoring. |
| Judge definition | A versioned rubric, model configuration, input projection, and structured output contract for LLM-as-Judge. |
| Dataset | An immutable manifest selecting evaluation samples and time partitions. |
| Prompt artifact | Immutable prompt content, schema, metadata, and lineage. |
| Candidate | A prompt artifact proposed to replace or supplement a deployed prompt. |
| Champion | The prompt version currently serving production output. |
| Challenger | A candidate under replay, shadow, or canary evaluation. |
| Promotion policy | Versioned rules that accept, reject, hold, or roll back a candidate. |

## 7. Roles

- **Application developer:** defines pipelines and domain extensions.
- **Operator:** deploys services, manages infrastructure, and responds to failures.
- **Evaluator:** defines datasets, labels, metrics, baselines, and acceptance thresholds.
- **Approver:** authorizes production prompt promotion when manual approval is required.
- **Auditor:** inspects decision provenance, evaluation evidence, and promotion history.

One person may hold multiple roles. Authorization MUST be evaluated per tenant and action.

## 8. Resource Model

All durable resources MUST have a globally unique ID, tenant ID, creation timestamp, schema version, and immutable or mutable classification.

### 8.1 Versioned immutable resources

- Pipeline versions
- Node configurations
- Prompt versions
- Model configurations
- Tool configurations excluding secrets
- Output schemas
- Evidence objects and manifests
- Decisions
- Dataset manifests and partitions
- Evaluation definitions
- Promotion policies
- Deployment revisions

An immutable resource MUST be content-addressed or have a content checksum. Modification creates a new version.

### 8.2 Mutable operational resources

- Runs and stage status
- Jobs, attempts, leases, and heartbeats
- Outcome-resolution status
- Evaluation-run status
- Candidate lifecycle status
- Deployment pointers such as current champion
- Approval requests

Mutations MUST create an audit record and use optimistic concurrency or transactional locking.

## 9. Pipeline Specification

A pipeline definition MUST include:

- Stable pipeline ID and immutable version.
- Input and output JSON Schemas.
- Node definitions and dependencies.
- Per-node timeout, retry, and concurrency policy.
- Resource and cost budgets.
- Idempotency-key expression.
- Terminal success, partial-success, and failure conditions.
- Decision-producing nodes and their evaluation contracts.

Supported node classes in v1:

- `function`: deterministic application code.
- `tool`: an external tool call, including MCP.
- `model`: a structured model invocation.
- `map`: bounded fan-out over a collection.
- `reduce`: deterministic or model-assisted fan-in.
- `branch`: schema-based conditional routing.
- `approval`: asynchronous human gate.

Cycles are excluded from the declarative v1 graph. A node MAY internally implement bounded iterative behavior, but it MUST declare maximum iterations, time, calls, and tokens.

### 9.1 Node execution contract

Each node MUST:

- Accept and return schema-validated values.
- Receive a cancellation-aware context and deadline.
- Declare whether it is deterministic.
- Declare its external side-effect class.
- Derive or accept an idempotency key.
- Produce structured usage, latency, and error metadata.
- Avoid acknowledging work until durable output is committed.

### 9.2 Run completion

A run may finish as:

- `succeeded`: all required subjects completed.
- `partially_succeeded`: configured completion threshold was met and failures are reported.
- `failed`: threshold was not met or a critical stage failed.
- `cancelled`: an authorized actor cancelled the run.

## 10. Decision Contract

A decision MUST be stored before an outcome resolver is permitted to fetch post-cutoff data.

Minimum fields:

```json
{
  "id": "dec_01J...",
  "tenant_id": "tenant_42",
  "pipeline_id": "stock-news",
  "pipeline_version": "sha256:...",
  "run_id": "run_01J...",
  "subject_id": "AAPL",
  "decision_type": "same_day_price_pressure",
  "decision_time": "2026-08-12T03:30:00Z",
  "information_cutoff": "2026-08-12T03:25:00Z",
  "outcome_horizon": "market_close",
  "prediction": {
    "direction": "positive",
    "probability_up": 0.68,
    "expected_excess_return_bps": 35,
    "abstained": false
  },
  "evidence_manifest_id": "evm_01J...",
  "prompt_versions": {"signal": "sha256:..."},
  "model_config_id": "mdlcfg_01J...",
  "tool_config_ids": ["toolcfg_search_v3"],
  "output_schema_id": "schema_signal_v2",
  "evaluation_policy_id": "evalpolicy_stock_recommendation_v3"
}
```

The decision payload MUST NOT be overwritten. Corrections create a superseding decision linked to the original.

Every decision classified as a recommendation MUST be evaluation-ready. Its output schema MUST expose the recommendation, cited claims, evidence references, rationale, uncertainty, abstention state, and declared limitations as distinct fields. A recommendation MAY be evaluated immediately, periodically, by sample, after an outcome arrives, after a risk trigger, or through an authorized on-demand request. Deferring evaluation MUST NOT reduce the lineage retained with the decision.

## 11. Evidence and Provenance

Evidence storage MUST support:

- SHA-256 content hashes.
- Original source URI and source type.
- Retrieval and publication timestamps when available.
- Raw payload and normalized representation.
- Tool name and immutable tool configuration.
- Query or invocation parameters with secrets redacted.
- A manifest defining exactly which objects informed a decision.
- Retention and legal-hold metadata.

Applications handling mutable web sources SHOULD store the retrieved content, subject to licensing and retention policy. Storing only a URL is insufficient for reproducible replay.

## 12. Delayed Feedback

An evaluated decision MUST define an outcome contract:

- Resolver type and immutable configuration.
- Earliest resolution time.
- Resolution deadline.
- Retry schedule.
- Outcome schema.
- Revision policy.
- Missing-outcome policy.

Outcome states:

```text
pending -> eligible -> resolving -> observed
                          |             |
                          v             v
                    retry_scheduled   revised
                          |
                          v
                 unavailable | expired
```

Every observed outcome version MUST be retained. Evaluation definitions MUST state whether they use first-observed, latest, or a fixed revision cutoff.

## 13. Labeling and Evaluation

### 13.1 Labelers

A labeler is deterministic where practicable. It consumes a decision and a selected outcome version and emits typed labels plus provenance.

Stock examples:

- Direction of adjusted return.
- Excess return relative to a pinned market or sector benchmark.
- Whether the absolute move exceeded a materiality threshold.
- Whether the forecast abstained.

### 13.2 Metrics

Metrics MUST declare:

- Input label schema.
- Aggregation level.
- Direction of improvement.
- Minimum sample count.
- Handling of missing values and abstentions.
- Confidence-interval method when applicable.

Metric families SHOULD remain separate:

- Retrieval: coverage, freshness, duplication, source distribution.
- Grounding: citation validity, unsupported-claim rate, evidence consistency.
- Forecast: accuracy, balanced accuracy, Brier score, calibration error, return error.
- Decision utility: top-K lift, benchmark-relative performance, coverage, turnover, drawdown.
- Operations: schema success, latency, tokens, tool calls, cost, failure rate.

Model-based judges MAY assess subjective quality, but MUST be versioned and MUST NOT replace objective outcome metrics.

### 13.3 LLM-as-Judge Evaluations

The framework MUST support LLM-as-Judge as a first-class evaluation type. A judge definition MUST include:

- Immutable rubric and judge prompt versions.
- Judge model configuration and provider adapter.
- Input projection defining which decision, evidence, outcome, and metadata fields are visible.
- Structured output schema.
- Sampling and scheduling policy.
- Retry, timeout, token, and cost limits.
- Calibration dataset and accepted agreement thresholds when configured.
- Whether the evaluation is pre-outcome, post-outcome, or both.

Supported execution policies:

- `always`: judge every eligible recommendation.
- `periodic_sample`: judge a deterministic or stratified sample on a schedule.
- `risk_triggered`: judge recommendations matching configured confidence, exposure, novelty, disagreement, or policy conditions.
- `on_demand`: retain evaluation readiness and run only when requested.
- `disabled`: no judge jobs are created, while decision lineage remains available for future evaluation subject to retention policy.

```mermaid
flowchart TB
    Pipeline[Recommendation Pipeline] --> Decision[Immutable Evaluation-ready Decision]
    Decision --> Evidence[Evidence and Version Lineage]
    Decision --> Policy{Judge Policy}

    Policy -->|Always| JudgeJob[LLM Judge Job]
    Policy -->|Periodic sample| Sampler[Reproducible Stratified Sampler]
    Policy -->|Risk trigger| Risk[Risk Rule Match]
    Policy -->|On demand| Request[Authorized Evaluation Request]
    Policy -->|Disabled| Retained[Retained for Future Evaluation]

    Sampler --> JudgeJob
    Risk --> JudgeJob
    Request --> JudgeJob
    Retained -. retention permits .-> Request

    Evidence --> JudgeJob
    JudgeJob --> JudgeResult[Structured Judge Result]
    JudgeResult --> Quality[Grounding and Recommendation-quality Metrics]
    JudgeResult --> Calibration[Judge Calibration and Drift Monitoring]

    Decision --> Outcome[Delayed Real-world Outcome]
    Outcome --> Objective[Objective Forecast Metrics]

    Quality --> Evaluation[Periodic Evaluation Run]
    Objective --> Evaluation
    Calibration --> Gate{Promotion Gates}
    Evaluation --> Gate
    Gate -->|Pass| Shadow[Shadow and Canary]
    Gate -->|Fail| Reject[Reject or Revise Candidate]
    Shadow -->|Pass and approved| Promote[Promote Prompt Version]
    Shadow -->|Regression| Rollback[Rollback]
```

A periodic policy MUST define its schedule, lookback window, sample size or percentage, stratification dimensions, and maximum evaluation budget. Sampling MUST be reproducible from the policy version and window identifier.

Judge output MUST be structured and include:

```json
{
  "overall_score": 0.82,
  "verdict": "pass",
  "criteria": {
    "evidence_grounding": {"score": 0.9, "reason": "..."},
    "recommendation_consistency": {"score": 0.8, "reason": "..."},
    "uncertainty_quality": {"score": 0.7, "reason": "..."}
  },
  "unsupported_claim_ids": [],
  "critique": "...",
  "judge_confidence": 0.78,
  "abstained": false
}
```

Each result MUST retain the recommendation decision ID, evidence manifest ID, rubric version, judge prompt version, judge model configuration, invocation metadata, raw structured response reference, evaluation time, and trigger reason.

The framework SHOULD support multiple judges and deterministic aggregation for high-impact decisions. Candidate identity and champion/challenger status SHOULD be hidden from comparative judges, and pairwise answer order SHOULD be randomized deterministically to reduce position bias.

Judge quality MUST itself be evaluable against a human-reviewed calibration set where the judge materially affects promotion. The framework MUST report judge-human agreement, judge drift by version and slice, schema failures, abstention rate, and judge cost. A judge version that fails its calibration gate MUST NOT authorize prompt promotion.

Prompt optimization MUST NOT rely exclusively on the same judge and samples used to generate candidates. Objective outcomes, held-out judge evaluations, deterministic checks, operational metrics, or human review MUST provide an independent promotion signal. This requirement limits reward hacking and Goodhart's law effects.

### 13.4 Slices

Evaluation MUST support slices such as sector, market capitalization, event class, confidence band, source count, volatility regime, model version, and prompt version. Promotion policies MAY impose worst-slice constraints.

## 14. Dataset and Replay Specification

A dataset is an immutable manifest of sample IDs and partition assignments. It MUST include:

- Selection query or explicit sample list.
- Creation time and creator.
- Information-cutoff policy.
- Outcome revision cutoff.
- Exclusions and missing-data policy.
- Train, development, validation, and holdout partitions.
- Content checksum.

For time-dependent domains, partitions MUST be chronological. Random splitting MUST NOT be the default.

A replay run MUST:

- Pin pipeline, prompt, model, tool-simulation, schema, and dataset versions.
- Read frozen evidence rather than live search results.
- Preserve sample isolation and cutoff constraints.
- Be resumable and idempotent.
- Record per-sample outputs before aggregate metrics.
- Measure latency, token usage, tool simulation, and cost.
- Compare candidates against the same champion outputs and baselines.
- Support repeated model trials when nondeterminism is material.

## 15. Prompt Registry and Candidate Generation

A prompt artifact MUST include:

- Name and immutable version.
- Template content and declared variables.
- Input and output schema references.
- Author or generator identity.
- Parent versions and change rationale.
- Compatible model and pipeline constraints.
- Safety metadata and review status.
- Content checksum.

A candidate generator receives selected failure samples, aggregate metrics, slice metrics, and the current champion. It MUST NOT receive holdout outcomes used for final promotion decisions.

Candidate sources MAY include:

- Human-authored edits.
- Rule-based mutations.
- Model-generated proposals.
- Imported prompt versions.

Generated candidates begin in `draft` and cannot serve user-visible traffic.

## 16. Candidate Lifecycle and Promotion

```text
draft -> offline_evaluation -> rejected
                   |
                   v
             shadow_ready -> shadowing -> rejected
                                      |
                                      v
                               canary_ready -> canarying
                                                   |
                                                   v
                                          approved -> champion
                                                        |
                                                        v
                                                   rolled_back
```

A promotion policy MUST support:

- Required metrics and maximum regressions.
- Minimum total and per-slice samples.
- Confidence or uncertainty thresholds.
- Operational limits for cost, latency, and schema failures.
- Shadow duration and sample count.
- Canary population and duration.
- Manual approval requirements.
- Automatic rollback thresholds.
- A named rollback target.

A promotion decision MUST store all inputs, policy version, evaluator version, rationale, actor, and timestamp.

## 17. Event Contract

The framework uses asynchronous domain events. Events MUST contain:

- Unique event ID.
- Event type and schema version.
- Tenant ID.
- Aggregate type and ID.
- Correlation and causation IDs.
- Occurrence and publication timestamps.
- Idempotency key.
- Payload or durable payload reference.

Initial event types:

```text
run.requested
run.completed
decision.recorded
outcome.eligible
outcome.observed
outcome.unavailable
labels.created
dataset.frozen
evaluation.requested
evaluation.completed
judge.requested
judge.completed
judge.calibration_completed
candidate.created
candidate.rejected
candidate.shadow_started
candidate.canary_started
candidate.approved
candidate.promoted
candidate.rolled_back
```

Event publication MUST use a transactional outbox. Consumers MUST be idempotent. Events are notifications; PostgreSQL remains the authoritative state store.

## 18. Extension Contracts

The Go SDK MUST expose stable interfaces equivalent to:

```go
type Node interface {
    Execute(context.Context, NodeRequest) (NodeResult, error)
}

type OutcomeResolver interface {
    Resolve(context.Context, Decision) (OutcomeResult, error)
}

type Labeler interface {
    Label(context.Context, Decision, Outcome) ([]Label, error)
}

type Metric interface {
    Name() string
    Evaluate(context.Context, []Sample) (MetricResult, error)
}

type Judge interface {
    Evaluate(context.Context, JudgeRequest) (JudgeResult, error)
}

type CandidateGenerator interface {
    Generate(context.Context, CandidateRequest) ([]PromptArtifact, error)
}

type PromotionPolicy interface {
    Decide(context.Context, PromotionInput) (PromotionDecision, error)
}
```

Extensions SHOULD compile into worker binaries for the initial release. A future remote-extension protocol MAY allow language-neutral services, but core workers remain Go-based.

## 19. API Requirements

The control API MUST provide versioned HTTP endpoints for:

- Registering and reading pipelines, prompts, schemas, models, tools, metrics, and policies.
- Registering judge rubrics, judge definitions, schedules, and calibration datasets.
- Starting, cancelling, and inspecting runs.
- Reading decisions and lineage.
- Triggering outcome resolution, deterministic evaluation, and on-demand judge evaluation.
- Reading judge results, aggregate judge metrics, and calibration status.
- Freezing datasets and starting replay.
- Creating and inspecting candidates.
- Starting shadow and canary deployments.
- Approving, promoting, and rolling back a prompt.
- Reading audit records and operational health.

Mutating requests MUST accept idempotency keys. List endpoints MUST use stable cursor pagination. Errors MUST use a documented machine-readable format.

The CLI MUST expose the same operations without directly modifying the database.

## 20. Reference Stock Profile

The stock profile demonstrates framework behavior; it is not core domain logic.

### 20.1 Morning pipeline

```text
portfolio tickers
  -> bounded ticker fan-out
  -> query planning
  -> Search MCP
  -> normalize and deduplicate
  -> relevance and event classification
  -> cited event summaries
  -> aggregate ticker context
  -> structured price-pressure forecast
  -> immutable decision and evidence snapshot
  -> portfolio report
```

The forecast MUST define a precise reference price, horizon, benchmark, and market calendar. Narrative reports are derived views, not evaluation labels.

The stock recommendation schema MUST separately represent source-grounded facts, inferred market impact, recommendation, confidence, counter-evidence, invalidation conditions, and abstention. This permits a judge to evaluate reasoning quality without parsing an unconstrained report.

### 20.2 Evening outcome

The resolver records adjusted prices and benchmark values from a configured market-data source. The stock profile SHOULD evaluate benchmark-relative returns because raw direction can be dominated by broad market movement.

### 20.3 Default stock metrics

- Brier score for probability of positive excess return.
- Calibration error by confidence band.
- Directional accuracy and balanced accuracy.
- Mean absolute error of expected excess return.
- Coverage and abstention quality.
- Top-K benchmark-relative return with transaction-cost assumptions stated.
- Maximum prompt regression by sector and event class.

### 20.4 Default stock judge rubric

The reference LLM judge SHOULD evaluate:

- Whether material claims are supported by the cited evidence snapshot.
- Whether the recommendation follows from the identified events rather than generic market language.
- Whether conflicting evidence and alternative explanations are acknowledged.
- Whether confidence matches evidence strength and source agreement.
- Whether the recommendation respects the declared horizon and benchmark.
- Whether uncertainty, invalidation conditions, and abstention are used appropriately.
- Whether the report avoids unsupported precision, guaranteed-return language, and hidden investment advice.

The default schedule judges a configurable stratified sample after the morning run and MAY perform a second post-outcome evaluation after market data arrives. The pre-outcome judge assesses recommendation quality; objective metrics assess realized forecast performance. The post-outcome judge MAY critique the reasoning but MUST NOT redefine whether the numerical prediction was correct.

These are research and monitoring metrics, not a guarantee of investment performance.

## 21. Reliability Requirements

- A worker crash MUST NOT lose committed work.
- Redelivered jobs MUST NOT create duplicate durable effects.
- Every job MUST have a timeout, maximum attempts, retry classification, and dead-letter state.
- Coordinators and schedulers MUST support multiple replicas with leader election or lock-based singleton work.
- A failed subject MUST NOT block unrelated subjects unless required by policy.
- Aggregation MUST support a configurable partial-success threshold.
- Operators MUST be able to replay a run, subject, stage, outcome, or evaluation.
- Database restoration and object-store recovery procedures MUST be documented and tested.

## 22. Scalability Requirements

- Subject-level execution MUST scale horizontally.
- Search, model, outcome, replay, and aggregation workloads MUST have separate concurrency limits.
- Limits MUST support tenant, provider, model, pipeline, and global scopes.
- Queue lag and oldest-message age MUST be available for autoscaling.
- Backpressure MUST occur before provider quotas or database connection limits are exhausted.
- Large payloads MUST be stored in object storage; messages carry references.
- A single evaluation MUST be partitionable across workers while producing deterministic aggregate metrics.

Initial capacity target:

- 10,000 subjects in a daily run.
- 100 concurrently active pipeline runs.
- 1,000,000 retained evaluation samples.
- Recovery from one worker loss without operator intervention.

The deployment owner sets actual service-level objectives based on infrastructure and provider quotas.

## 23. Security and Governance

- All external and internal network traffic MUST support TLS.
- Secrets MUST be referenced, never embedded in versioned resources or events.
- Service identities and users MUST have least-privilege roles.
- Tenant IDs MUST be enforced at storage and API boundaries.
- Sensitive fields MUST support configurable redaction before logging or model invocation.
- Prompt promotion and rollback MUST be auditable.
- Evidence retention MUST be configurable by source, tenant, and legal policy.
- Model and tool egress SHOULD be restricted through explicit gateways or network policies.
- Supply-chain artifacts SHOULD include SBOMs, signed images, and vulnerability scans.

## 24. Observability

The framework MUST emit OpenTelemetry-compatible traces, metrics, and structured logs with correlation IDs.

Required metrics include:

- Run and stage throughput, latency, and failures.
- Queue depth, lag, redelivery, and dead-letter count.
- Provider latency, timeout, retry, and rate-limit count.
- Model tokens, calls, estimated cost, and schema-failure rate.
- Outcome age and unresolved-outcome backlog.
- Evaluation throughput and metric distributions.
- Judge backlog, sample coverage, rubric scores, calibration agreement, drift, abstention, and cost.
- Champion/challenger deltas by slice.
- Promotion, rollback, and approval counts.

Raw prompts, evidence, model responses, and secrets MUST NOT be included in logs by default.

## 25. Service-Level Indicators

The framework MUST expose enough telemetry to define at least:

- Control API availability and latency.
- Scheduled-run start delay.
- Decision completion latency.
- Outcome-resolution delay.
- Evaluation completion latency.
- Durable job success rate.
- Audit and lineage completeness.

Suggested initial objectives for a production installation:

- 99.9% monthly control API availability.
- 99% of scheduled runs start within five minutes.
- 99.9% of persisted decisions have complete lineage.
- 99% of eligible outcomes resolve within the configured provider window.
- No acknowledged job loses its committed output.

## 26. Portability Requirements

The reference distribution MUST run with:

- Go application binaries.
- PostgreSQL as authoritative storage.
- NATS JetStream as the default durable message system.
- Any S3-compatible object store, with MinIO as the local reference.
- OpenTelemetry-compatible observability.
- Containers on Kubernetes, or Docker Compose for development.

Adapters MAY support other queues or object stores. Business logic MUST depend on interfaces rather than vendor SDKs outside adapter packages.

## 27. MVP Acceptance Criteria

The first usable release is complete when it can demonstrate all of the following:

1. Register two immutable prompt versions and one versioned pipeline.
2. Run a bounded fan-out stock pipeline for multiple tickers using a fake or real MCP adapter.
3. Persist immutable decisions and content-addressed evidence.
4. Resume safely after terminating a worker mid-run.
5. Resolve delayed synthetic market outcomes and retain revisions.
6. Build labels and calculate at least accuracy, Brier score, coverage, and latency metrics.
7. Periodically select a reproducible recommendation sample and evaluate it with a versioned structured LLM judge.
8. Trigger an on-demand judge evaluation for any retained evaluation-ready recommendation.
9. Calibrate a judge against a human-reviewed fixture and prevent an uncalibrated judge from authorizing promotion.
10. Freeze a chronological dataset and replay champion and challenger prompts without live retrieval.
11. Reject a challenger that violates a quality, judge, or cost gate.
12. Shadow and promote an eligible challenger with an auditable manual approval.
13. Roll back to the prior champion without changing historical decisions.
14. Show correlated traces and operational metrics for the full lifecycle.
15. Deploy locally using only open-source components.

## 28. Deferred Capabilities

- Language-neutral remote extension protocol.
- Visual pipeline editor.
- Automated statistical test selection.
- Integrated annotation UI.
- Multi-region active-active execution.
- Model fine-tuning workflows.
- General cyclic agent graphs with durable checkpoints per iteration.
