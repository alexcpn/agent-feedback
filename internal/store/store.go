package store

import (
	"context"
	"errors"
	"time"

	"agentfeedback/pkg/sdk"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type Store interface {
	CreateDecision(context.Context, sdk.Decision) error
	GetDecision(context.Context, string, string) (sdk.Decision, error)
	ListDecisions(context.Context, string, time.Time, time.Time, string) ([]sdk.Decision, error)

	AppendOutcome(context.Context, sdk.Outcome) error
	LatestOutcome(context.Context, string, string) (sdk.Outcome, error)

	CreateJudgeDefinition(context.Context, sdk.JudgeDefinition) error
	GetJudgeDefinition(context.Context, string, string) (sdk.JudgeDefinition, error)
	CreateJudgePolicy(context.Context, sdk.JudgePolicy) error
	GetJudgePolicy(context.Context, string, string) (sdk.JudgePolicy, error)
	ListJudgePolicies(context.Context, string) ([]sdk.JudgePolicy, error)
	ListActiveJudgePolicies(context.Context) ([]sdk.JudgePolicy, error)
	CreateJudgeWindow(context.Context, string, string) (bool, error)
	CreateJudgeResult(context.Context, sdk.JudgeResult) error
	GetJudgeResult(context.Context, string, string) (sdk.JudgeResult, error)
	ListJudgeResults(context.Context, string, string) ([]sdk.JudgeResult, error)

	Enqueue(context.Context, sdk.Job) (bool, error)
	Lease(context.Context, string, string, time.Time, time.Duration) (sdk.Job, error)
	Complete(context.Context, string, string, string, time.Time) error
	Fail(context.Context, string, string, string, time.Time, string, time.Duration) error

	CreatePrompt(context.Context, sdk.PromptArtifact) error
	GetPrompt(context.Context, string, string) (sdk.PromptArtifact, error)
	CreateDeployment(context.Context, sdk.Deployment) error
	GetDeployment(context.Context, string, string) (sdk.Deployment, error)
	UpdateDeployment(context.Context, sdk.Deployment, int) error
	CreatePromotionDecision(context.Context, sdk.PromotionDecision) error
	CommitPromotion(context.Context, sdk.PromotionDecision, sdk.Deployment, int) error

	CreateDataset(context.Context, sdk.Dataset) error
	GetDataset(context.Context, string, string) (sdk.Dataset, error)
	CreateEvaluationRun(context.Context, sdk.EvaluationRun) error
	GetEvaluationRun(context.Context, string, string) (sdk.EvaluationRun, error)
	UpdateEvaluationRun(context.Context, sdk.EvaluationRun) error
	CreateEvaluationSample(context.Context, sdk.EvaluationSample) error
	ListEvaluationSamples(context.Context, string, string) ([]sdk.EvaluationSample, error)
}
