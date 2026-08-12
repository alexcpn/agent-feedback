# Agent Feedback Framework Architecture

Status: Draft v0.1  
Derived from: `SPECIFICATION.md`  
Date: 2026-08-12

## 1. Architectural Outcome

The framework is a Go-based distributed system built from open-source components. PostgreSQL is the source of truth, NATS JetStream distributes durable work, and an S3-compatible store holds large immutable artifacts. A small control plane manages definitions and deployments; horizontally scaled workers execute pipelines, collect delayed outcomes, evaluate datasets, and run prompt experiments.

The architecture deliberately separates two forms of state:

- **Authoritative state:** versions, jobs, decisions, outcomes, evaluations, and promotions in PostgreSQL and immutable artifacts in object storage.
- **Delivery state:** notifications and work messages in NATS JetStream.

If NATS is rebuilt, unpublished work can be reconstructed from PostgreSQL. No business record exists only in the queue.

## 2. System Context

```mermaid
flowchart LR
    User[Operator / Evaluator / Approver]
    Portfolio[Portfolio Source]
    Search[Search MCP]
    Model[Model Providers]
    Market[Market Data Provider]
    Framework[Agent Feedback Framework]
    Reports[Report Consumers]

    User --> Framework
    Portfolio --> Framework
    Framework --> Search
    Framework --> Model
    Framework --> Market
    Framework --> Reports
```

All external providers are behind adapters. The reference stock application supplies portfolio, MCP search, model, market-data, benchmark, label, and metric implementations.

## 3. Technology Baseline

| Concern | Default | Reason |
|---|---|---|
| Runtime | Go 1.24+ | Native concurrency, static deployment, no Python/GIL runtime. |
| Authoritative state | PostgreSQL 16+ | Transactions, constraints, leases, JSONB, mature HA and tooling. |
| Work distribution | NATS JetStream 2.10+ | Open source, durable streams, pull consumers, low operational weight. |
| Artifact storage | S3 API; MinIO locally | Portable immutable storage for evidence and replay artifacts. |
| Telemetry | OpenTelemetry | Vendor-neutral traces, metrics, and logs. |
| Metrics | Prometheus | Standard open-source metric collection and alerting. |
| Dashboards | Grafana | Open-source visualization. |
| Logs | Loki or another OTel sink | Replaceable centralized structured logging. |
| Deployment | Kubernetes; Compose locally | HA and autoscaling in production, low-friction development. |
| Migrations | Embedded SQL migrations | Reviewable schema evolution packaged with releases. |

Kafka, RabbitMQ, managed object storage, or another OTel backend can be added through adapters. The domain packages do not import their SDKs.

## 4. Deployable Units

The initial architecture uses three binaries rather than one service per pipeline stage.

### 4.1 `af-control`

Replicated control-plane service containing:

- HTTP API and authentication middleware.
- Pipeline, prompt, schema, metric, and policy registry.
- Run scheduling and portfolio fan-out coordination.
- Dataset freezing and experiment coordination.
- Periodic and risk-triggered judge scheduling.
- Candidate lifecycle, approval, promotion, and rollback.
- Transactional-outbox publisher.
- Lightweight webhooks for report completion and operational events.

Only one replica performs a particular scheduled action. PostgreSQL advisory locks provide leader election per schedule or coordination task; all API replicas remain active.

### 4.2 `af-worker`

Stateless worker binary with selectable roles:

```text
af-worker --roles=pipeline
af-worker --roles=outcome,label
af-worker --roles=judge
af-worker --roles=replay,evaluation
af-worker --roles=artifact-gc
```

Deployments use the same image but separate worker pools, queue consumers, concurrency, resources, and autoscaling policies. Domain extensions compile into the worker image through a registry package.

### 4.3 `afctl`

CLI for registration, validation, run control, inspection, dataset freezing, replay, promotion, and rollback. It calls the control API and never writes PostgreSQL directly.

## 5. Logical Components

```mermaid
flowchart TB
    subgraph Control[Control Plane]
        API[Versioned HTTP API]
        Registry[Artifact Registry]
        Scheduler[Scheduler / Coordinator]
        Promotion[Promotion Controller]
        Outbox[Outbox Publisher]
    end

    subgraph Data[State and Artifacts]
        PG[(PostgreSQL)]
        OBJ[(S3 / MinIO)]
        NATS[(NATS JetStream)]
    end

    subgraph Workers[Worker Pools]
        Pipeline[Pipeline Workers]
        Outcome[Outcome + Label Workers]
        Judge[LLM Judge Workers]
        Eval[Replay + Evaluation Workers]
    end

    subgraph Adapters[Application Adapters]
        MCP[MCP Tool Adapter]
        LLM[Model Adapter]
        OutcomeSource[Outcome Source]
        Extensions[Nodes / Labelers / Metrics / Policies]
    end

    API --> PG
    Registry --> PG
    Registry --> OBJ
    Scheduler --> PG
    Promotion --> PG
    Outbox --> PG
    Outbox --> NATS

    NATS --> Pipeline
    NATS --> Outcome
    NATS --> Judge
    NATS --> Eval
    Pipeline --> PG
    Outcome --> PG
    Judge --> PG
    Eval --> PG
    Pipeline --> OBJ
    Eval --> OBJ

    Pipeline --> MCP
    Pipeline --> LLM
    Outcome --> OutcomeSource
    Pipeline --> Extensions
    Outcome --> Extensions
    Judge --> LLM
    Judge --> Extensions
    Eval --> Extensions
```

## 6. Go Package Boundaries

The intended repository structure is:

```text
cmd/
  af-control/
  af-worker/
  afctl/
internal/
  controlapi/
  scheduler/
  workflow/
  jobs/
  decisions/
  evidence/
  feedback/
  evaluation/
  prompts/
  promotion/
  outbox/
  postgres/
  jetstream/
  objectstore/
  telemetry/
pkg/
  sdk/
  schema/
  events/
  mcp/
profiles/
  stocks/
deploy/
  compose/
  kubernetes/
migrations/
```

Rules:

- Domain packages depend on interfaces, not PostgreSQL, NATS, or provider clients.
- Adapter packages implement domain ports.
- `pkg/sdk` is the supported application extension surface.
- `internal` packages can evolve without compatibility guarantees until v1.0.
- Stock-specific schemas and metrics stay under `profiles/stocks`.

## 7. Durable Job Model

NATS provides at-least-once delivery. PostgreSQL enforces idempotent effects.

Each unit of work has a durable `jobs` row with:

```text
id
tenant_id
kind
aggregate_id
stage
idempotency_key
status
priority
available_at
attempt_count
max_attempts
lease_owner
lease_expires_at
heartbeat_at
input_ref
output_ref
last_error_code
last_error_detail
created_at
updated_at
```

A unique constraint on `(tenant_id, idempotency_key)` prevents duplicate logical jobs.

### 7.1 Processing transaction

1. A worker pull-consumes a NATS message.
2. It attempts to lease the referenced job using an atomic PostgreSQL update.
3. If already complete, it acknowledges the duplicate message.
4. It loads immutable inputs and executes with a deadline.
5. It stores outputs, updates domain state, completes the job, and inserts outbox events in one transaction.
6. It acknowledges the NATS message only after commit.
7. If the worker dies, the NATS acknowledgement expires and the database lease eventually expires.

External tool and model calls cannot participate in the transaction. Their outputs are content-addressed and deduplicated; retries use stable invocation IDs where providers support them.

### 7.2 Retry classification

- `retryable`: timeout, transient provider error, temporary rate limit, lost lease.
- `terminal`: invalid schema, unsupported configuration, authorization denial, deterministic input error.
- `review`: policy-defined ambiguity or safety condition.

Exponential backoff includes jitter and honors provider retry hints. Jobs exceeding attempts enter a database dead-letter state and a corresponding JetStream dead-letter subject.

## 8. Pipeline Runtime

Pipeline versions are validated and compiled to an execution plan before activation. The plan includes a topological order, schemas, node budgets, and dependency fan-in counts.

For each run:

1. The coordinator creates a run and subject records transactionally.
2. Root jobs and `run.requested` outbox events are inserted.
3. Pipeline workers complete nodes and atomically release newly eligible child jobs.
4. Map nodes create bounded batches rather than enqueuing an unbounded collection at once.
5. Reduce nodes become eligible when the configured dependency threshold is met.
6. The coordinator derives terminal run state from authoritative subject state.

No worker holds an entire pipeline in memory. Durable node outputs allow continuation on another pod.

### 8.1 Concurrency control

Three layers enforce limits:

- Worker-local semaphores protect CPU, memory, and connections.
- Queue consumers bound in-flight messages per worker pool.
- Distributed permits enforce tenant and provider quotas.

Distributed permits are leased rows in PostgreSQL for v1. This avoids a second consistency mechanism. If very high permit throughput becomes a bottleneck, a NATS-based rate-limit adapter can replace it without changing node contracts.

## 9. Stock Reference Execution

```mermaid
sequenceDiagram
    participant C as Coordinator
    participant Q as JetStream
    participant W as Pipeline Worker
    participant S as Search MCP
    participant M as Model Adapter
    participant D as PostgreSQL
    participant O as Object Store

    C->>D: Create daily run and ticker jobs
    C->>Q: Publish outbox messages
    Q->>W: Deliver ticker job
    W->>S: Bounded search queries
    S-->>W: Search results
    W->>O: Store normalized evidence objects
    W->>M: Classify and summarize relevant evidence
    M-->>W: Structured outputs
    W->>M: Produce structured forecast
    M-->>W: Prediction and rationale
    W->>D: Commit immutable decision + evidence manifest
    W->>Q: Acknowledge after commit
```

Search results are normalized and deduplicated deterministically before model classification. Article content, publication time, retrieval time, source, query, and tool configuration are retained in the evidence manifest.

The final portfolio report is a derived artifact. Individual ticker decisions remain independently evaluable even if report aggregation partially fails.

## 10. Delayed Feedback Architecture

```mermaid
sequenceDiagram
    participant S as Scheduler
    participant Q as JetStream
    participant W as Outcome Worker
    participant P as Market Data Adapter
    participant D as PostgreSQL

    S->>D: Find decisions whose outcomes are eligible
    S->>D: Insert resolution jobs + outbox events
    S->>Q: Publish resolution work
    Q->>W: Deliver resolution job
    W->>P: Fetch point-in-time outcome
    P-->>W: Price and benchmark observations
    W->>D: Store append-only outcome version
    W->>D: Run deterministic labeler
    W->>D: Store labels + evaluation-ready event
    W->>Q: Acknowledge after commit
```

Eligibility uses a configured exchange calendar rather than a fixed wall-clock delay for the stock profile. Market holidays, early closes, unavailable data, splits, dividends, and provider corrections are explicit cases.

Outcome revisions append new rows. Evaluations select an outcome according to their pinned revision policy.

## 11. Evaluation and Replay Architecture

### 11.1 Frozen dataset

Freezing a dataset creates:

- A metadata row with selection and partition policy.
- An object-store manifest of ordered sample IDs and checksums.
- References to immutable decisions, evidence manifests, selected outcomes, and labels.
- Chronological development, validation, and holdout partitions.

Candidate generation may use development failures and aggregate validation feedback. It cannot inspect final holdout labels.

### 11.2 Distributed replay

```mermaid
flowchart LR
    Request[Replay Request]
    Shards[Deterministic Dataset Shards]
    Workers[Replay Worker Pool]
    Samples[(Per-sample Outputs)]
    Reducer[Metric Reducer]
    Result[(Evaluation Result)]

    Request --> Shards
    Shards --> Workers
    Workers --> Samples
    Samples --> Reducer
    Reducer --> Result
```

Sharding uses a stable hash of sample ID. Each `(evaluation_run, candidate, sample, trial)` has a unique key. Workers can be retried or added without changing sample assignment or duplicating stored output.

Metrics are calculated from persisted per-sample outputs. Reducers use stable ordering and numerically stable aggregation where required. This keeps aggregate results reproducible despite distributed completion order.

### 11.3 Model nondeterminism

An evaluation definition chooses one of:

- Fixed deterministic model settings where supported.
- Multiple trials with mean, variance, and worst-case reporting.
- Cached model responses for infrastructure tests only.

Replay always records the actual provider response metadata. A provider model alias is insufficient; the most specific available model revision is retained.

### 11.4 Periodic LLM-as-Judge

Judge execution is asynchronous and never blocks production recommendation delivery.

```mermaid
sequenceDiagram
    participant S as Judge Scheduler
    participant D as PostgreSQL
    participant Q as JetStream
    participant J as Judge Worker
    participant M as Judge Model Adapter

    S->>D: Select eligible recommendations by policy and window
    S->>D: Persist sample manifest and judge jobs
    S->>Q: Publish jobs through outbox
    Q->>J: Deliver judge job
    J->>D: Load decision, evidence, rubric, and pinned lineage
    J->>M: Request structured rubric evaluation
    M-->>J: Scores, verdict, critique, confidence
    J->>D: Store immutable judge result and metric contributions
    J->>Q: Acknowledge after commit
```

The scheduler creates a stable evaluation window ID such as `(judge_policy, schedule_time, lookback)`. Sampling uses a deterministic hash and optional stratification by sector, confidence, event class, prompt version, and risk tier. Re-running the same policy window selects the same recommendations.

On-demand requests use the same job path and result schema. A unique key on `(decision_id, judge_definition_id, evaluation_window_id, trial)` prevents duplicates. An authorized caller can request a new trial or a newer judge version without overwriting prior results.

Judge workers receive a projection assembled from immutable decision and evidence records. Pre-outcome judges do not receive future market outcomes. Post-outcome judges receive only the outcome version pinned by the evaluation definition.

For pairwise champion/challenger evaluation, the worker removes deployment identity and deterministically randomizes answer order. An aggregator reverses the order mapping before storing the winner. High-impact policies can require agreement from multiple judge definitions or human review.

Judge calibration runs are ordinary frozen-dataset evaluations with human labels. Promotion controllers verify the judge's current calibration status before accepting judge-based gates. Judge drift is tracked across model, rubric, prompt, and market-regime slices.

## 12. Prompt Optimization and Promotion

The prompt loop is a controlled experiment system.

```mermaid
flowchart LR
    Champion[Champion]
    Failures[Development Failures]
    Generator[Candidate Generator]
    Candidates[Draft Candidates]
    Replay[Validation Replay]
    Shadow[Shadow]
    Canary[Canary]
    Promote[Promote]
    Reject[Reject]
    Rollback[Rollback]

    Champion --> Generator
    Failures --> Generator
    Generator --> Candidates
    Candidates --> Replay
    Replay -->|pass| Shadow
    Replay -->|fail| Reject
    Shadow -->|pass| Canary
    Shadow -->|fail| Reject
    Canary -->|pass + approval| Promote
    Canary -->|regression| Rollback
    Promote -->|regression| Rollback
```

### 12.1 Traffic assignment

Prompt resolution happens once per decision-producing node. The resolver reads an immutable deployment revision and uses a stable hash of `(tenant, deployment, subject)` for canary assignment. The assignment is stored with the decision.

Modes:

- `production`: champion output is user-visible.
- `shadow`: challenger runs on identical evidence; output is stored but never served.
- `canary`: challenger is user-visible only for its assigned subjects.

Shadow execution is a separate job so a challenger failure cannot delay champion output.

### 12.2 Atomic promotion

Promotion occurs in one PostgreSQL transaction:

1. Lock deployment row.
2. Verify expected current revision.
3. Re-evaluate required policy inputs and approvals.
4. Insert new immutable deployment revision.
5. Advance the active pointer.
6. Store audit record and outbox event.

Rollback creates another revision pointing to a prior prompt. It never mutates historical decisions.

## 13. Primary Data Model

Tables are grouped by concern.

### Registry

```text
pipelines
pipeline_versions
schemas
prompt_artifacts
model_configs
tool_configs
evaluation_definitions
judge_rubrics
judge_definitions
judge_policies
promotion_policies
deployments
deployment_revisions
```

### Execution

```text
runs
run_subjects
node_executions
jobs
job_attempts
distributed_permits
decisions
decision_prompt_assignments
```

### Evidence and feedback

```text
evidence_objects
evidence_manifests
evidence_manifest_items
outcome_contracts
outcome_versions
labels
```

### Evaluation and lifecycle

```text
datasets
dataset_partitions
evaluation_runs
evaluation_samples
metric_results
judge_windows
judge_results
judge_calibration_results
human_annotations
prompt_candidates
promotion_decisions
approvals
```

### Operations

```text
outbox_events
audit_log
webhook_deliveries
```

Tenant-scoped unique indexes include `tenant_id`. Large append-only tables such as node executions, decisions, outcome versions, and evaluation samples are partitioned by time when volume requires it.

## 14. Artifact Layout

Object keys are implementation details, but the reference adapter uses immutable content paths:

```text
tenants/{tenant}/evidence/sha256/{prefix}/{hash}
tenants/{tenant}/manifests/{manifest-id}.json
tenants/{tenant}/datasets/{dataset-id}/manifest.json
tenants/{tenant}/evaluations/{evaluation-id}/outputs/{shard}.jsonl.zst
tenants/{tenant}/reports/{run-id}/portfolio-report.json
```

Database rows retain checksums, media types, sizes, encryption metadata, and retention policy. Mutable aliases are not used as decision evidence.

## 15. Event and Stream Topology

Reference streams:

```text
AF_WORK
  af.work.pipeline.*
  af.work.outcome.*
  af.work.label.*
  af.work.judge.*
  af.work.replay.*
  af.work.evaluation.*

AF_EVENTS
  af.event.run.*
  af.event.decision.*
  af.event.outcome.*
  af.event.evaluation.*
  af.event.judge.*
  af.event.candidate.*
  af.event.deployment.*

AF_DLQ
  af.dlq.*
```

Work consumers use explicit acknowledgements, bounded pending messages, delivery-attempt limits, and role-specific durable consumers. Domain events have longer retention and support independent consumers.

Payloads larger than the configured threshold are placed in object storage and referenced by ID and checksum.

## 16. API Shape

Representative endpoints:

```text
POST /v1/pipeline-versions
POST /v1/runs
GET  /v1/runs/{id}
GET  /v1/decisions/{id}
GET  /v1/decisions/{id}/lineage
POST /v1/decisions/{id}:judge
POST /v1/judge-definitions
POST /v1/judge-policies
GET  /v1/judge-results/{id}
POST /v1/datasets:freeze
POST /v1/evaluations
GET  /v1/evaluations/{id}
POST /v1/prompt-candidates
POST /v1/candidates/{id}:start-shadow
POST /v1/candidates/{id}:start-canary
POST /v1/candidates/{id}:approve
POST /v1/candidates/{id}:promote
POST /v1/deployments/{id}:rollback
```

The first API is JSON/HTTP for operational accessibility. Internal workers use Go interfaces and NATS messages. A gRPC or Connect transport can be added later if profiling demonstrates a need.

## 17. High Availability

### 17.1 Application services

- Run at least two control replicas across failure domains.
- Run at least two replicas in each active worker pool.
- Use readiness probes that verify local health without making every dependency mandatory.
- Use graceful shutdown to stop pulls, finish or release leases, and drain HTTP requests.
- Use PodDisruptionBudgets and topology spread constraints.

### 17.2 PostgreSQL

- Use a primary and synchronous or asynchronous standby according to recovery objectives.
- Enable point-in-time recovery and regularly test restoration.
- Route all writes to the current primary through stable service discovery.
- Use connection pooling and enforce per-service connection budgets.

PostgreSQL is the consistency boundary. Its availability determines write availability, which is preferable to accepting decisions without durable lineage.

### 17.3 NATS JetStream

- Run a three-node cluster across failure domains.
- Use replicated streams with quorum appropriate to the deployment.
- Keep message payloads small.
- Reconstruct missing work messages by scanning eligible database jobs and republishing through the outbox reconciler.

### 17.4 Object storage

- Use distributed MinIO or another S3-compatible system with versioning and replication.
- A decision is committed only after required evidence artifacts are durably written and verified by checksum.
- Temporary object uploads use staging keys and become referenced only after completion.

## 18. Scalability and Backpressure

Worker pools scale independently using:

- Queue lag.
- Oldest unprocessed message age.
- In-flight work.
- Provider permit utilization.
- CPU and memory for local deterministic workloads.

The pipeline coordinator never enqueues all work without a limit. It emits subject batches based on queue and provider capacity. Replay shards are larger than online jobs to reduce queue overhead but small enough to retry cheaply.

Database scaling sequence:

1. Correct indexes and short transactions.
2. Connection pooling and statement tuning.
3. Time partitioning of append-only tables.
4. Read replicas for reporting and audit queries.
5. Tenant or workload isolation only after measured contention.

The architecture avoids premature database sharding. A framework targeting 10,000 daily subjects does not require distributed SQL by default.

## 19. Failure Handling

| Failure | Behavior |
|---|---|
| Worker crash | Lease expires; NATS redelivers; another worker resumes. |
| Control replica crash | Another replica serves API; advisory lock expires. |
| NATS unavailable | New state and outbox rows commit; publisher catches up later. |
| PostgreSQL unavailable | Writes stop; workers do not acknowledge uncommitted work. |
| Object store unavailable | Evidence-dependent decisions retry and are not committed. |
| Search or model rate limit | Distributed permit and retry policy apply backpressure. |
| One ticker fails | Other subjects continue; run may partially succeed. |
| Outcome unavailable | Resolver retries until deadline, then records unavailable or expired. |
| Candidate regression | Policy rejects, canary stops, or deployment rolls back. |
| Poison message | Attempt limit moves job to dead-letter state for inspection. |

An outbox reconciler and a job reconciler run continuously. The former republishes committed events; the latter identifies eligible jobs with missing or stale delivery state.

## 20. Security Architecture

- OIDC authenticates users; service accounts authenticate workloads.
- API middleware enforces tenant and role scopes.
- PostgreSQL queries always include tenant scope; optional row-level security adds defense in depth.
- Provider secrets are loaded from mounted secret stores and referenced by opaque IDs.
- Network policies limit workers to required providers and internal services.
- Egress adapters redact configured sensitive fields before model or tool calls.
- Logs contain IDs and hashes, not raw prompts, evidence, or provider credentials by default.
- Artifact retention and deletion are policy-driven and produce audit events.
- Container images run non-root, use read-only root filesystems where practical, and include SBOMs.

For financial deployments, the framework labels outputs as analytical forecasts and leaves suitability, regulated advice, and trading controls to the consuming application.

## 21. Observability Architecture

Every run, job, provider call, decision, outcome, evaluation, and promotion shares correlation identifiers.

Trace shape:

```text
scheduled run
  -> subject fan-out
    -> node execution
      -> MCP/model call
      -> decision commit
  -> outcome resolution
  -> labeling
  -> periodic or on-demand judge evaluation
  -> evaluation
  -> candidate lifecycle
```

Prometheus metrics use bounded-cardinality labels. Ticker, decision ID, and prompt hash belong in traces or logs, not metric labels. Quality metrics are persisted in PostgreSQL and selectively exported as aggregated operational gauges.

Core alerts:

- Scheduled run did not start.
- Queue oldest-message age exceeds target.
- Provider error or rate-limit ratio spikes.
- Decision lineage completeness drops below 100%.
- Eligible outcome backlog exceeds its window.
- Evaluation stalls or sample failures exceed policy.
- Judge backlog, calibration agreement, drift, or schema failures exceed policy.
- Canary quality, cost, or latency crosses rollback threshold.
- Outbox or dead-letter backlog grows.

## 22. Deployment Topology

### 22.1 Local development

Docker Compose runs:

```text
af-control
af-worker-pipeline
af-worker-judge
af-worker-evaluation
postgres
nats
minio
otel-collector
prometheus
grafana
```

Fake MCP, model, and market-data adapters provide deterministic end-to-end tests without external credentials.

### 22.2 Production Kubernetes

```mermaid
flowchart TB
    Ingress[Ingress / API Gateway]
    Control[af-control x N]
    PWorkers[Pipeline Workers x N]
    JWorkers[Judge Workers x N]
    EWorkers[Evaluation Workers x N]
    OWorkers[Outcome Workers x N]
    PG[(PostgreSQL HA)]
    NATS[(NATS 3-node)]
    S3[(S3-compatible HA)]
    OTel[OTel Collector]

    Ingress --> Control
    Control --> PG
    Control --> NATS
    NATS --> PWorkers
    NATS --> JWorkers
    NATS --> EWorkers
    NATS --> OWorkers
    PWorkers --> PG
    JWorkers --> PG
    EWorkers --> PG
    OWorkers --> PG
    PWorkers --> S3
    JWorkers --> S3
    EWorkers --> S3
    Control --> OTel
    PWorkers --> OTel
    JWorkers --> OTel
    EWorkers --> OTel
    OWorkers --> OTel
```

The project ships plain manifests or Kustomize overlays first. A Helm chart may follow, but the manifests remain understandable and usable without Helm.

## 23. Configuration and Compatibility

Configuration sources, from lowest to highest precedence:

1. Built-in safe defaults.
2. Configuration file.
3. Environment variables.
4. Explicit command-line flags.

Secrets are never accepted in pipeline definitions. Resource schemas carry versions. Event and API changes follow additive compatibility rules until a declared major version.

Pipeline activation validates:

- DAG acyclicity.
- Registered node and extension types.
- Input/output schema compatibility.
- Prompt variables and output schemas.
- Retry and timeout bounds.
- Outcome, metric, and promotion references.
- Provider and tenant budgets.

## 24. Testing Strategy

### Unit tests

- State transitions and policy decisions.
- Idempotency and lease behavior.
- Label and metric calculations.
- Reproducible judge sampling and result aggregation.
- Judge calibration gates and pairwise order randomization.
- Dataset cutoff and partition rules.
- Stable canary assignment.

### Integration tests

- PostgreSQL transaction and constraint behavior.
- JetStream redelivery and dead-letter handling.
- Outbox publication and reconciliation.
- S3 checksum and immutable artifact behavior.
- MCP JSON-RPC adapter behavior.

### End-to-end tests

- Morning decision through evening outcome and evaluation.
- Worker termination and safe recovery.
- Champion/challenger replay on frozen evidence.
- Periodic, risk-triggered, and on-demand LLM judge execution.
- Judge calibration and promotion blocking on calibration failure.
- Failed gate, manual promotion, and rollback.
- Partial ticker failure and report publication.

### Evaluation tests

Golden datasets validate labels and objective metrics. Prompt tests use frozen evidence and deterministic provider fixtures. Live-provider tests are separate, budgeted, and never required for basic CI.

## 25. Architecture Decisions and Tradeoffs

### PostgreSQL rather than building a workflow database

The workflow is medium-complexity, mostly acyclic, and dominated by external calls. PostgreSQL leases, jobs, and state transitions provide sufficient durability without introducing a proprietary orchestrator. The cost is that the project owns reconciler and state-machine correctness, which requires focused integration testing.

### NATS JetStream rather than using PostgreSQL as the only queue

JetStream provides efficient fan-out, pull consumers, redelivery, and queue-lag signals. PostgreSQL remains authoritative so queue loss is recoverable. Operating both systems is justified by horizontal worker throughput and backpressure needs.

### Go state machine rather than LangGraph

The framework needs durable execution across process failures and a lifecycle spanning decisions, delayed outcomes, evaluation, and deployment. Explicit typed Go state machines make those boundaries auditable and avoid a Python runtime. A LangGraph adapter could be added as an external node later, but it is not a core dependency.

### Compiled extensions before remote plugins

Compiled Go extensions provide type safety, performance, and simple operations for the initial release. They require rebuilding the worker image. A versioned remote-extension protocol is deferred until real multi-language demand justifies its security and compatibility surface.

### Manual approval by default

Market outcomes are noisy and prompt candidates can exploit evaluation weaknesses. Automatic candidate generation is useful; automatic promotion is unsafe as a default. Installations may enable policy-only promotion after they have adequate data, stable metrics, and rollback confidence.

## 26. Implementation Sequence

### Phase 1: Durable core

- Domain types and extension interfaces.
- PostgreSQL schema, migrations, jobs, leases, and outbox.
- JetStream adapter and worker runtime.
- Immutable artifact storage.
- Pipeline registration and acyclic execution.

### Phase 2: Feedback and evaluation

- Decision and evidence lineage.
- Outcome resolver scheduling and revisions.
- Labelers and objective metrics.
- Versioned judge rubrics, periodic sampling, on-demand judging, and calibration.
- Frozen datasets and distributed replay.
- Fake stock profile for deterministic tests.

### Phase 3: Prompt lifecycle

- Prompt registry and candidate lineage.
- Champion/challenger comparison.
- Shadow and canary assignment.
- Policy gates, approval, promotion, and rollback.

### Phase 4: Production hardening

- OIDC/RBAC and tenant isolation.
- OpenTelemetry, dashboards, and alerts.
- Compose and Kubernetes deployment assets.
- Backup/restore, failure injection, load tests, and operator runbooks.

Implementation should not begin with the stock prompt optimizer. The durable decision, evidence, outcome, and replay contracts must exist first; otherwise optimization results cannot be trusted.

## 27. Requirement Traceability

| Specification concern | Architectural mechanism |
|---|---|
| Versioned pipelines and prompts | Registry tables, content hashes, compiled execution plans, deployment revisions. |
| Durable and idempotent execution | PostgreSQL jobs and leases, unique idempotency keys, JetStream redelivery, reconcilers. |
| Immutable decisions and evidence | Append-only decision rows, content-addressed objects, evidence manifests. |
| Delayed and revised outcomes | Eligibility scheduler, outcome worker pool, append-only outcome versions. |
| Point-in-time replay | Frozen dataset manifests, historical evidence snapshots, pinned revision policies. |
| Distributed evaluation | Stable dataset shards, unique sample/trial keys, persisted outputs, deterministic reducers. |
| Periodic and optional LLM judging | Versioned judge policies, reproducible sampling windows, asynchronous judge workers, on-demand API. |
| Judge trustworthiness | Human calibration datasets, agreement and drift metrics, independent promotion signals. |
| Safe prompt improvement | Separate development and holdout data, shadow jobs, stable canary assignment, policy gates. |
| Auditable promotion and rollback | Atomic deployment revisions, approvals, audit log, outbox events. |
| High availability | Replicated stateless services, PostgreSQL HA, three-node JetStream, redundant object storage. |
| Horizontal scalability | Role-specific worker pools, queue-based fan-out, distributed permits, queue-lag autoscaling. |
| OSS portability | Go, PostgreSQL, NATS JetStream, S3 API/MinIO, OpenTelemetry, Kubernetes or Compose. |
| Security and tenancy | OIDC, scoped service identities, tenant-aware queries, secret references, network policy. |
