package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"agentfeedback/pkg/sdk"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schemaSQL string

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

func (postgres *Postgres) Close() { postgres.pool.Close() }

func (postgres *Postgres) Migrate(ctx context.Context) error {
	_, err := postgres.pool.Exec(ctx, schemaSQL)
	return err
}

func encode(value any) ([]byte, error) { return json.Marshal(value) }

func decode[T any](data []byte) (T, error) {
	var value T
	err := json.Unmarshal(data, &value)
	return value, err
}

func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && postgresError.Code == "23505" {
		return ErrConflict
	}
	return err
}

func (postgres *Postgres) CreateDecision(ctx context.Context, decision sdk.Decision) error {
	payload, err := encode(decision)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `
		INSERT INTO decisions (tenant_id, id, decision_time, decision_type, content_hash, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		decision.TenantID, decision.ID, decision.DecisionTime, decision.DecisionType, decision.ContentHash, payload, decision.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetDecision(ctx context.Context, tenantID, id string) (sdk.Decision, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM decisions WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.Decision{}, mapError(err)
	}
	return decode[sdk.Decision](payload)
}

func (postgres *Postgres) ListDecisions(ctx context.Context, tenantID string, from, to time.Time, decisionType string) ([]sdk.Decision, error) {
	rows, err := postgres.pool.Query(ctx, `
		SELECT payload FROM decisions
		WHERE tenant_id=$1 AND decision_time >= $2 AND decision_time < $3
		AND ($4 = '' OR decision_type = $4)
		ORDER BY id`, tenantID, from, to, decisionType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]sdk.Decision, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		decision, err := decode[sdk.Decision](payload)
		if err != nil {
			return nil, err
		}
		result = append(result, decision)
	}
	return result, rows.Err()
}

func (postgres *Postgres) AppendOutcome(ctx context.Context, outcome sdk.Outcome) error {
	payload, err := encode(outcome)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `
		INSERT INTO outcomes (tenant_id, id, decision_id, version, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		outcome.TenantID, outcome.ID, outcome.DecisionID, outcome.Version, payload, outcome.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) LatestOutcome(ctx context.Context, tenantID, decisionID string) (sdk.Outcome, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `
		SELECT payload FROM outcomes WHERE tenant_id=$1 AND decision_id=$2 ORDER BY version DESC LIMIT 1`,
		tenantID, decisionID).Scan(&payload)
	if err != nil {
		return sdk.Outcome{}, mapError(err)
	}
	return decode[sdk.Outcome](payload)
}

func (postgres *Postgres) CreateJudgeDefinition(ctx context.Context, definition sdk.JudgeDefinition) error {
	payload, err := encode(definition)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO judge_definitions (tenant_id,id,payload,created_at) VALUES ($1,$2,$3,$4)`, definition.TenantID, definition.ID, payload, definition.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetJudgeDefinition(ctx context.Context, tenantID, id string) (sdk.JudgeDefinition, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM judge_definitions WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.JudgeDefinition{}, mapError(err)
	}
	return decode[sdk.JudgeDefinition](payload)
}

func (postgres *Postgres) CreateJudgePolicy(ctx context.Context, policy sdk.JudgePolicy) error {
	payload, err := encode(policy)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO judge_policies (tenant_id,id,enabled,payload,created_at) VALUES ($1,$2,$3,$4,$5)`, policy.TenantID, policy.ID, policy.Enabled, payload, policy.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetJudgePolicy(ctx context.Context, tenantID, id string) (sdk.JudgePolicy, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM judge_policies WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.JudgePolicy{}, mapError(err)
	}
	return decode[sdk.JudgePolicy](payload)
}

func (postgres *Postgres) ListJudgePolicies(ctx context.Context, tenantID string) ([]sdk.JudgePolicy, error) {
	rows, err := postgres.pool.Query(ctx, `SELECT payload FROM judge_policies WHERE tenant_id=$1 ORDER BY id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]sdk.JudgePolicy, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		policy, err := decode[sdk.JudgePolicy](payload)
		if err != nil {
			return nil, err
		}
		result = append(result, policy)
	}
	return result, rows.Err()
}

func (postgres *Postgres) ListActiveJudgePolicies(ctx context.Context) ([]sdk.JudgePolicy, error) {
	rows, err := postgres.pool.Query(ctx, `SELECT payload FROM judge_policies WHERE enabled=true ORDER BY tenant_id,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]sdk.JudgePolicy, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		policy, err := decode[sdk.JudgePolicy](payload)
		if err != nil {
			return nil, err
		}
		result = append(result, policy)
	}
	return result, rows.Err()
}

func (postgres *Postgres) CreateJudgeWindow(ctx context.Context, tenantID, windowID string) (bool, error) {
	command, err := postgres.pool.Exec(ctx, `INSERT INTO judge_windows (tenant_id,id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tenantID, windowID)
	return command.RowsAffected() == 1, err
}

func (postgres *Postgres) CreateJudgeResult(ctx context.Context, result sdk.JudgeResult) error {
	payload, err := encode(result)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `
		INSERT INTO judge_results (tenant_id,id,decision_id,judge_definition_id,evaluation_window,trial,payload,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		result.TenantID, result.ID, result.DecisionID, result.JudgeDefinitionID, result.EvaluationWindow, result.Trial, payload, result.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetJudgeResult(ctx context.Context, tenantID, id string) (sdk.JudgeResult, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM judge_results WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.JudgeResult{}, mapError(err)
	}
	return decode[sdk.JudgeResult](payload)
}

func (postgres *Postgres) ListJudgeResults(ctx context.Context, tenantID, decisionID string) ([]sdk.JudgeResult, error) {
	rows, err := postgres.pool.Query(ctx, `
		SELECT payload FROM judge_results
		WHERE tenant_id=$1 AND ($2 = '' OR decision_id=$2) ORDER BY created_at`, tenantID, decisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]sdk.JudgeResult, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		judgeResult, err := decode[sdk.JudgeResult](payload)
		if err != nil {
			return nil, err
		}
		result = append(result, judgeResult)
	}
	return result, rows.Err()
}

func (postgres *Postgres) Enqueue(ctx context.Context, job sdk.Job) (bool, error) {
	command, err := postgres.pool.Exec(ctx, `
		INSERT INTO jobs (tenant_id,id,kind,idempotency_key,payload,status,available_at,attempt_count,max_attempts,lease_owner,lease_expires_at,last_error,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
		job.TenantID, job.ID, job.Kind, job.IdempotencyKey, job.Payload, job.Status, job.AvailableAt,
		job.AttemptCount, job.MaxAttempts, job.LeaseOwner, nullableTime(job.LeaseExpiresAt), job.LastError, job.CreatedAt, job.UpdatedAt)
	return command.RowsAffected() == 1, err
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func (postgres *Postgres) Lease(ctx context.Context, kind, owner string, now time.Time, duration time.Duration) (sdk.Job, error) {
	row := postgres.pool.QueryRow(ctx, `
		WITH candidate AS (
			SELECT tenant_id,id FROM jobs
			WHERE kind=$1 AND available_at <= $2 AND attempt_count < max_attempts
			AND (status='pending' OR (status='leased' AND lease_expires_at <= $2))
			ORDER BY available_at,id
			FOR UPDATE SKIP LOCKED LIMIT 1
		)
		UPDATE jobs j SET status='leased', lease_owner=$3, lease_expires_at=$4,
			attempt_count=j.attempt_count+1, updated_at=$2
		FROM candidate c WHERE j.tenant_id=c.tenant_id AND j.id=c.id
		RETURNING j.tenant_id,j.id,j.kind,j.idempotency_key,j.payload,j.status,j.available_at,
			j.attempt_count,j.max_attempts,j.lease_owner,j.lease_expires_at,j.last_error,j.created_at,j.updated_at`,
		kind, now, owner, now.Add(duration))
	job, err := scanJob(row)
	return job, mapError(err)
}

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (sdk.Job, error) {
	var job sdk.Job
	err := row.Scan(&job.TenantID, &job.ID, &job.Kind, &job.IdempotencyKey, &job.Payload, &job.Status,
		&job.AvailableAt, &job.AttemptCount, &job.MaxAttempts, &job.LeaseOwner, &job.LeaseExpiresAt,
		&job.LastError, &job.CreatedAt, &job.UpdatedAt)
	return job, err
}

func (postgres *Postgres) Complete(ctx context.Context, tenantID, jobID, owner string, now time.Time) error {
	command, err := postgres.pool.Exec(ctx, `
		UPDATE jobs SET status='completed',lease_owner='',lease_expires_at=NULL,updated_at=$4
		WHERE tenant_id=$1 AND id=$2 AND status='leased' AND lease_owner=$3`, tenantID, jobID, owner, now)
	if err == nil && command.RowsAffected() == 0 {
		return ErrConflict
	}
	return err
}

func (postgres *Postgres) Fail(ctx context.Context, tenantID, jobID, owner string, now time.Time, message string, retryAfter time.Duration) error {
	command, err := postgres.pool.Exec(ctx, `
		UPDATE jobs SET status=CASE WHEN attempt_count >= max_attempts THEN 'failed' ELSE 'pending' END,
			available_at=CASE WHEN attempt_count >= max_attempts THEN available_at ELSE $5 END,
			lease_owner='',lease_expires_at=NULL,last_error=$4,updated_at=$6
		WHERE tenant_id=$1 AND id=$2 AND status='leased' AND lease_owner=$3`, tenantID, jobID, owner, message, now.Add(retryAfter), now)
	if err == nil && command.RowsAffected() == 0 {
		return ErrConflict
	}
	return err
}

func (postgres *Postgres) CreatePrompt(ctx context.Context, prompt sdk.PromptArtifact) error {
	payload, err := encode(prompt)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO prompt_artifacts (tenant_id,id,content_hash,payload,created_at) VALUES ($1,$2,$3,$4,$5)`, prompt.TenantID, prompt.ID, prompt.ContentHash, payload, prompt.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetPrompt(ctx context.Context, tenantID, id string) (sdk.PromptArtifact, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM prompt_artifacts WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.PromptArtifact{}, mapError(err)
	}
	return decode[sdk.PromptArtifact](payload)
}

func (postgres *Postgres) CreateDeployment(ctx context.Context, deployment sdk.Deployment) error {
	payload, err := encode(deployment)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO deployments (tenant_id,id,revision,payload,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6)`, deployment.TenantID, deployment.ID, deployment.Revision, payload, deployment.CreatedAt, deployment.UpdatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetDeployment(ctx context.Context, tenantID, id string) (sdk.Deployment, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM deployments WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.Deployment{}, mapError(err)
	}
	return decode[sdk.Deployment](payload)
}

func (postgres *Postgres) UpdateDeployment(ctx context.Context, deployment sdk.Deployment, expectedRevision int) error {
	payload, err := encode(deployment)
	if err != nil {
		return err
	}
	command, err := postgres.pool.Exec(ctx, `
		UPDATE deployments SET revision=$4,payload=$5,updated_at=$6
		WHERE tenant_id=$1 AND id=$2 AND revision=$3`,
		deployment.TenantID, deployment.ID, expectedRevision, deployment.Revision, payload, deployment.UpdatedAt)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

func (postgres *Postgres) CreatePromotionDecision(ctx context.Context, decision sdk.PromotionDecision) error {
	payload, err := encode(decision)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `
		INSERT INTO promotion_decisions (tenant_id,id,deployment_id,accepted,payload,created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, decision.TenantID, decision.ID, decision.DeploymentID, decision.Accepted, payload, decision.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) CommitPromotion(ctx context.Context, decision sdk.PromotionDecision, deployment sdk.Deployment, expectedRevision int) error {
	decisionPayload, err := encode(decision)
	if err != nil {
		return err
	}
	deploymentPayload, err := encode(deployment)
	if err != nil {
		return err
	}
	transaction, err := postgres.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = transaction.Rollback(ctx) }()
	command, err := transaction.Exec(ctx, `
		UPDATE deployments SET revision=$4,payload=$5,updated_at=$6
		WHERE tenant_id=$1 AND id=$2 AND revision=$3`,
		deployment.TenantID, deployment.ID, expectedRevision, deployment.Revision, deploymentPayload, deployment.UpdatedAt)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = transaction.Exec(ctx, `
		INSERT INTO promotion_decisions (tenant_id,id,deployment_id,accepted,payload,created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, decision.TenantID, decision.ID, decision.DeploymentID, decision.Accepted, decisionPayload, decision.CreatedAt)
	if err != nil {
		return mapError(err)
	}
	return transaction.Commit(ctx)
}

func (postgres *Postgres) CreateDataset(ctx context.Context, dataset sdk.Dataset) error {
	payload, err := encode(dataset)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO datasets (tenant_id,id,content_hash,payload,created_at) VALUES ($1,$2,$3,$4,$5)`, dataset.TenantID, dataset.ID, dataset.ContentHash, payload, dataset.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetDataset(ctx context.Context, tenantID, id string) (sdk.Dataset, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM datasets WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.Dataset{}, mapError(err)
	}
	return decode[sdk.Dataset](payload)
}

func (postgres *Postgres) CreateEvaluationRun(ctx context.Context, run sdk.EvaluationRun) error {
	payload, err := encode(run)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `INSERT INTO evaluation_runs (tenant_id,id,status,payload,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6)`, run.TenantID, run.ID, run.Status, payload, run.CreatedAt, run.UpdatedAt)
	return mapError(err)
}

func (postgres *Postgres) GetEvaluationRun(ctx context.Context, tenantID, id string) (sdk.EvaluationRun, error) {
	var payload []byte
	err := postgres.pool.QueryRow(ctx, `SELECT payload FROM evaluation_runs WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&payload)
	if err != nil {
		return sdk.EvaluationRun{}, mapError(err)
	}
	return decode[sdk.EvaluationRun](payload)
}

func (postgres *Postgres) UpdateEvaluationRun(ctx context.Context, run sdk.EvaluationRun) error {
	payload, err := encode(run)
	if err != nil {
		return err
	}
	command, err := postgres.pool.Exec(ctx, `UPDATE evaluation_runs SET status=$3,payload=$4,updated_at=$5 WHERE tenant_id=$1 AND id=$2`, run.TenantID, run.ID, run.Status, payload, run.UpdatedAt)
	if err == nil && command.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (postgres *Postgres) CreateEvaluationSample(ctx context.Context, sample sdk.EvaluationSample) error {
	payload, err := encode(sample)
	if err != nil {
		return err
	}
	_, err = postgres.pool.Exec(ctx, `
		INSERT INTO evaluation_samples (tenant_id,id,evaluation_run_id,decision_id,payload,created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, sample.TenantID, sample.ID, sample.EvaluationRunID, sample.DecisionID, payload, sample.CreatedAt)
	return mapError(err)
}

func (postgres *Postgres) ListEvaluationSamples(ctx context.Context, tenantID, runID string) ([]sdk.EvaluationSample, error) {
	rows, err := postgres.pool.Query(ctx, `SELECT payload FROM evaluation_samples WHERE tenant_id=$1 AND evaluation_run_id=$2 ORDER BY decision_id`, tenantID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]sdk.EvaluationSample, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		sample, err := decode[sdk.EvaluationSample](payload)
		if err != nil {
			return nil, err
		}
		result = append(result, sample)
	}
	return result, rows.Err()
}

func (postgres *Postgres) String() string { return fmt.Sprintf("postgres(%p)", postgres.pool) }

var _ Store = (*Postgres)(nil)
