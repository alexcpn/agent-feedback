package sdk

import (
	"encoding/json"
	"fmt"
	"time"
)

type Duration time.Duration

func (duration Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(duration).String())
}

func (duration *Duration) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err == nil {
		parsed, parseErr := time.ParseDuration(value)
		if parseErr != nil {
			return fmt.Errorf("parse duration: %w", parseErr)
		}
		*duration = Duration(parsed)
		return nil
	}
	var nanoseconds int64
	if err := json.Unmarshal(data, &nanoseconds); err != nil {
		return fmt.Errorf("duration must be a Go duration string: %w", err)
	}
	*duration = Duration(time.Duration(nanoseconds))
	return nil
}

type Recommendation struct {
	Action                 string    `json:"action"`
	Summary                string    `json:"summary"`
	Direction              string    `json:"direction,omitempty"`
	Probability            *float64  `json:"probability,omitempty"`
	Confidence             float64   `json:"confidence"`
	Claims                 []Claim   `json:"claims"`
	CounterEvidence        []string  `json:"counter_evidence,omitempty"`
	InvalidationConditions []string  `json:"invalidation_conditions,omitempty"`
	Limitations            []string  `json:"limitations,omitempty"`
	Abstained              bool      `json:"abstained"`
	ValidUntil             time.Time `json:"valid_until,omitempty"`
}

type Claim struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type EvidenceItem struct {
	ID          string          `json:"id"`
	SourceURI   string          `json:"source_uri,omitempty"`
	SourceType  string          `json:"source_type"`
	PublishedAt *time.Time      `json:"published_at,omitempty"`
	RetrievedAt time.Time       `json:"retrieved_at"`
	ContentHash string          `json:"content_hash"`
	Content     json.RawMessage `json:"content"`
}

type EvidenceManifest struct {
	ID          string         `json:"id"`
	ContentHash string         `json:"content_hash"`
	Items       []EvidenceItem `json:"items"`
}

type Decision struct {
	ID                 string            `json:"id"`
	TenantID           string            `json:"tenant_id"`
	PipelineID         string            `json:"pipeline_id"`
	PipelineVersion    string            `json:"pipeline_version"`
	RunID              string            `json:"run_id"`
	SubjectID          string            `json:"subject_id"`
	DecisionType       string            `json:"decision_type"`
	DecisionTime       time.Time         `json:"decision_time"`
	InformationCutoff  time.Time         `json:"information_cutoff"`
	OutcomeHorizon     string            `json:"outcome_horizon"`
	Recommendation     Recommendation    `json:"recommendation"`
	Evidence           EvidenceManifest  `json:"evidence"`
	PromptVersions     map[string]string `json:"prompt_versions"`
	ModelConfigID      string            `json:"model_config_id"`
	ToolConfigIDs      []string          `json:"tool_config_ids,omitempty"`
	OutputSchemaID     string            `json:"output_schema_id"`
	EvaluationPolicyID string            `json:"evaluation_policy_id,omitempty"`
	ContentHash        string            `json:"content_hash"`
	CreatedAt          time.Time         `json:"created_at"`
}

type Outcome struct {
	ID          string          `json:"id"`
	TenantID    string          `json:"tenant_id"`
	DecisionID  string          `json:"decision_id"`
	Version     int             `json:"version"`
	ObservedAt  time.Time       `json:"observed_at"`
	AvailableAt time.Time       `json:"available_at"`
	Source      string          `json:"source"`
	Value       json.RawMessage `json:"value"`
	CreatedAt   time.Time       `json:"created_at"`
}

type JudgeMode string

const (
	JudgeAlways         JudgeMode = "always"
	JudgePeriodicSample JudgeMode = "periodic_sample"
	JudgeRiskTriggered  JudgeMode = "risk_triggered"
	JudgeOnDemand       JudgeMode = "on_demand"
	JudgeDisabled       JudgeMode = "disabled"
)

type JudgeCriterion struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Weight      float64 `json:"weight"`
}

type JudgeDefinition struct {
	ID                      string           `json:"id"`
	TenantID                string           `json:"tenant_id"`
	Name                    string           `json:"name"`
	Version                 string           `json:"version"`
	Provider                string           `json:"provider"`
	Model                   string           `json:"model"`
	PromptVersion           string           `json:"prompt_version"`
	RubricVersion           string           `json:"rubric_version"`
	Instructions            string           `json:"instructions"`
	Criteria                []JudgeCriterion `json:"criteria"`
	IncludeOutcome          bool             `json:"include_outcome"`
	MinCalibrationAgreement float64          `json:"min_calibration_agreement"`
	CreatedAt               time.Time        `json:"created_at"`
}

type JudgePolicy struct {
	ID                string    `json:"id"`
	TenantID          string    `json:"tenant_id"`
	Name              string    `json:"name"`
	JudgeDefinitionID string    `json:"judge_definition_id"`
	DecisionType      string    `json:"decision_type"`
	Mode              JudgeMode `json:"mode"`
	Interval          Duration  `json:"interval"`
	Lookback          Duration  `json:"lookback"`
	SampleRate        float64   `json:"sample_rate"`
	RiskConfidenceGTE float64   `json:"risk_confidence_gte,omitempty"`
	MaxSamples        int       `json:"max_samples"`
	Enabled           bool      `json:"enabled"`
	CreatedAt         time.Time `json:"created_at"`
}

type CriterionResult struct {
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
}

type JudgeResult struct {
	ID                string                     `json:"id"`
	TenantID          string                     `json:"tenant_id"`
	DecisionID        string                     `json:"decision_id"`
	JudgeDefinitionID string                     `json:"judge_definition_id"`
	EvaluationWindow  string                     `json:"evaluation_window"`
	TriggerReason     string                     `json:"trigger_reason"`
	Trial             int                        `json:"trial"`
	OverallScore      float64                    `json:"overall_score"`
	Verdict           string                     `json:"verdict"`
	Criteria          map[string]CriterionResult `json:"criteria"`
	UnsupportedClaims []string                   `json:"unsupported_claim_ids,omitempty"`
	Critique          string                     `json:"critique"`
	JudgeConfidence   float64                    `json:"judge_confidence"`
	Abstained         bool                       `json:"abstained"`
	Model             string                     `json:"model"`
	PromptVersion     string                     `json:"prompt_version"`
	RubricVersion     string                     `json:"rubric_version"`
	Latency           time.Duration              `json:"latency"`
	InputTokens       int64                      `json:"input_tokens,omitempty"`
	OutputTokens      int64                      `json:"output_tokens,omitempty"`
	EstimatedCostUSD  float64                    `json:"estimated_cost_usd,omitempty"`
	CreatedAt         time.Time                  `json:"created_at"`
}

type PromptArtifact struct {
	ID             string            `json:"id"`
	TenantID       string            `json:"tenant_id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	Content        string            `json:"content"`
	Variables      []string          `json:"variables"`
	OutputSchemaID string            `json:"output_schema_id"`
	ParentIDs      []string          `json:"parent_ids,omitempty"`
	Rationale      string            `json:"rationale,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	ContentHash    string            `json:"content_hash"`
	CreatedAt      time.Time         `json:"created_at"`
}

type DeploymentRevision struct {
	Revision   int       `json:"revision"`
	PromptID   string    `json:"prompt_id"`
	PreviousID string    `json:"previous_prompt_id,omitempty"`
	Reason     string    `json:"reason"`
	Actor      string    `json:"actor"`
	CreatedAt  time.Time `json:"created_at"`
}

type Deployment struct {
	ID             string               `json:"id"`
	TenantID       string               `json:"tenant_id"`
	Name           string               `json:"name"`
	ActivePromptID string               `json:"active_prompt_id"`
	Revision       int                  `json:"revision"`
	History        []DeploymentRevision `json:"history"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
}

type PromotionEvidence struct {
	CandidatePromptID    string  `json:"candidate_prompt_id"`
	EvaluationRunID      string  `json:"evaluation_run_id"`
	SampleCount          int     `json:"sample_count"`
	ObjectiveDelta       float64 `json:"objective_delta"`
	JudgeDelta           float64 `json:"judge_delta"`
	JudgeCalibration     float64 `json:"judge_calibration"`
	SchemaSuccessRate    float64 `json:"schema_success_rate"`
	CostIncreaseRatio    float64 `json:"cost_increase_ratio"`
	LatencyIncreaseRatio float64 `json:"latency_increase_ratio"`
	ManualApproval       bool    `json:"manual_approval"`
}

type PromotionPolicy struct {
	MinSamples              int     `json:"min_samples"`
	MinObjectiveDelta       float64 `json:"min_objective_delta"`
	MinJudgeDelta           float64 `json:"min_judge_delta"`
	MinJudgeCalibration     float64 `json:"min_judge_calibration"`
	MinSchemaSuccessRate    float64 `json:"min_schema_success_rate"`
	MaxCostIncreaseRatio    float64 `json:"max_cost_increase_ratio"`
	MaxLatencyIncreaseRatio float64 `json:"max_latency_increase_ratio"`
	RequireManualApproval   bool    `json:"require_manual_approval"`
}

type PromotionDecision struct {
	ID           string            `json:"id"`
	TenantID     string            `json:"tenant_id"`
	DeploymentID string            `json:"deployment_id"`
	Accepted     bool              `json:"accepted"`
	Reasons      []string          `json:"reasons"`
	Evidence     PromotionEvidence `json:"evidence"`
	Actor        string            `json:"actor"`
	CreatedAt    time.Time         `json:"created_at"`
}

type DatasetSample struct {
	DecisionID  string `json:"decision_id"`
	ContentHash string `json:"content_hash"`
}

type Dataset struct {
	ID           string          `json:"id"`
	TenantID     string          `json:"tenant_id"`
	Name         string          `json:"name"`
	DecisionType string          `json:"decision_type"`
	From         time.Time       `json:"from"`
	To           time.Time       `json:"to"`
	Samples      []DatasetSample `json:"samples"`
	ContentHash  string          `json:"content_hash"`
	CreatedAt    time.Time       `json:"created_at"`
}

type EvaluationStatus string

const (
	EvaluationPending   EvaluationStatus = "pending"
	EvaluationRunning   EvaluationStatus = "running"
	EvaluationCompleted EvaluationStatus = "completed"
	EvaluationFailed    EvaluationStatus = "failed"
)

type EvaluationRun struct {
	ID                string           `json:"id"`
	TenantID          string           `json:"tenant_id"`
	DatasetID         string           `json:"dataset_id"`
	CandidatePromptID string           `json:"candidate_prompt_id"`
	Provider          string           `json:"provider"`
	Model             string           `json:"model"`
	Status            EvaluationStatus `json:"status"`
	SampleCount       int              `json:"sample_count"`
	CompletedCount    int              `json:"completed_count"`
	FailedCount       int              `json:"failed_count"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

type EvaluationSample struct {
	ID                string         `json:"id"`
	TenantID          string         `json:"tenant_id"`
	EvaluationRunID   string         `json:"evaluation_run_id"`
	DecisionID        string         `json:"decision_id"`
	SourceContentHash string         `json:"source_content_hash"`
	Recommendation    Recommendation `json:"recommendation"`
	Latency           time.Duration  `json:"latency"`
	InputTokens       int64          `json:"input_tokens,omitempty"`
	OutputTokens      int64          `json:"output_tokens,omitempty"`
	EstimatedCostUSD  float64        `json:"estimated_cost_usd,omitempty"`
	Error             string         `json:"error,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
}

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobLeased    JobStatus = "leased"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
)

type Job struct {
	ID             string          `json:"id"`
	TenantID       string          `json:"tenant_id"`
	Kind           string          `json:"kind"`
	IdempotencyKey string          `json:"idempotency_key"`
	Payload        json.RawMessage `json:"payload"`
	Status         JobStatus       `json:"status"`
	AvailableAt    time.Time       `json:"available_at"`
	AttemptCount   int             `json:"attempt_count"`
	MaxAttempts    int             `json:"max_attempts"`
	LeaseOwner     string          `json:"lease_owner,omitempty"`
	LeaseExpiresAt time.Time       `json:"lease_expires_at,omitempty"`
	LastError      string          `json:"last_error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}
