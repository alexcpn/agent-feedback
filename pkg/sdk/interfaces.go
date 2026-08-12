package sdk

import (
	"context"
	"encoding/json"
	"time"
)

type JudgeRequest struct {
	Decision   Decision        `json:"decision"`
	Outcome    *Outcome        `json:"outcome,omitempty"`
	Definition JudgeDefinition `json:"definition"`
}

type Judge interface {
	Evaluate(context.Context, JudgeRequest) (JudgeResult, error)
}

type ReplayRequest struct {
	Decision Decision       `json:"decision"`
	Prompt   PromptArtifact `json:"prompt"`
	Model    string         `json:"model"`
}

type ReplayResult struct {
	Recommendation   Recommendation `json:"recommendation"`
	InputTokens      int64          `json:"input_tokens,omitempty"`
	OutputTokens     int64          `json:"output_tokens,omitempty"`
	EstimatedCostUSD float64        `json:"estimated_cost_usd,omitempty"`
}

type ReplayProvider interface {
	Generate(context.Context, ReplayRequest) (ReplayResult, error)
}

type OutcomeResolver interface {
	Resolve(context.Context, Decision) (Outcome, error)
}

type Label struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

type Labeler interface {
	Label(context.Context, Decision, Outcome) ([]Label, error)
}

type MetricResult struct {
	Name        string             `json:"name"`
	Value       float64            `json:"value"`
	SampleCount int                `json:"sample_count"`
	Slices      map[string]float64 `json:"slices,omitempty"`
}

type EvaluatedSample struct {
	Decision    Decision     `json:"decision"`
	Outcome     *Outcome     `json:"outcome,omitempty"`
	Labels      []Label      `json:"labels,omitempty"`
	JudgeResult *JudgeResult `json:"judge_result,omitempty"`
	EvaluatedAt time.Time    `json:"evaluated_at"`
}

type Metric interface {
	Name() string
	Evaluate(context.Context, []EvaluatedSample) (MetricResult, error)
}
