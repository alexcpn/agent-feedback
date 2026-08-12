CREATE TABLE IF NOT EXISTS decisions (
    tenant_id text NOT NULL,
    id text NOT NULL,
    decision_time timestamptz NOT NULL,
    decision_type text NOT NULL,
    content_hash text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, content_hash)
);

CREATE INDEX IF NOT EXISTS decisions_evaluation_scan
    ON decisions (tenant_id, decision_type, decision_time);

CREATE TABLE IF NOT EXISTS outcomes (
    tenant_id text NOT NULL,
    id text NOT NULL,
    decision_id text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, decision_id, version),
    FOREIGN KEY (tenant_id, decision_id) REFERENCES decisions (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS judge_definitions (
    tenant_id text NOT NULL,
    id text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS judge_policies (
    tenant_id text NOT NULL,
    id text NOT NULL,
    enabled boolean NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS judge_windows (
    tenant_id text NOT NULL,
    id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS judge_results (
    tenant_id text NOT NULL,
    id text NOT NULL,
    decision_id text NOT NULL,
    judge_definition_id text NOT NULL,
    evaluation_window text NOT NULL,
    trial integer NOT NULL CHECK (trial > 0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, decision_id, judge_definition_id, evaluation_window, trial),
    FOREIGN KEY (tenant_id, decision_id) REFERENCES decisions (tenant_id, id),
    FOREIGN KEY (tenant_id, judge_definition_id) REFERENCES judge_definitions (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS jobs (
    tenant_id text NOT NULL,
    id text NOT NULL,
    kind text NOT NULL,
    idempotency_key text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL,
    available_at timestamptz NOT NULL,
    attempt_count integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL CHECK (max_attempts > 0),
    lease_owner text NOT NULL DEFAULT '',
    lease_expires_at timestamptz,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS jobs_lease_scan
    ON jobs (kind, status, available_at, lease_expires_at);

CREATE TABLE IF NOT EXISTS prompt_artifacts (
    tenant_id text NOT NULL,
    id text NOT NULL,
    content_hash text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, content_hash)
);

CREATE TABLE IF NOT EXISTS deployments (
    tenant_id text NOT NULL,
    id text NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS promotion_decisions (
    tenant_id text NOT NULL,
    id text NOT NULL,
    deployment_id text NOT NULL,
    accepted boolean NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, deployment_id) REFERENCES deployments (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS outbox_events (
    id bigserial PRIMARY KEY,
    tenant_id text NOT NULL,
    event_type text NOT NULL,
    aggregate_id text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX IF NOT EXISTS outbox_unpublished
    ON outbox_events (id) WHERE published_at IS NULL;

CREATE TABLE IF NOT EXISTS datasets (
    tenant_id text NOT NULL,
    id text NOT NULL,
    content_hash text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, content_hash)
);

CREATE TABLE IF NOT EXISTS evaluation_runs (
    tenant_id text NOT NULL,
    id text NOT NULL,
    status text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS evaluation_samples (
    tenant_id text NOT NULL,
    id text NOT NULL,
    evaluation_run_id text NOT NULL,
    decision_id text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, evaluation_run_id, decision_id),
    FOREIGN KEY (tenant_id, evaluation_run_id) REFERENCES evaluation_runs (tenant_id, id),
    FOREIGN KEY (tenant_id, decision_id) REFERENCES decisions (tenant_id, id)
);
