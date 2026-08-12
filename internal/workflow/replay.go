package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"agentfeedback/internal/contenthash"
	"agentfeedback/internal/ids"
	"agentfeedback/internal/store"
	"agentfeedback/pkg/sdk"
)

const ReplayJobKind = "replay"

type FreezeDatasetRequest struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	DecisionType string    `json:"decision_type"`
	From         time.Time `json:"from"`
	To           time.Time `json:"to"`
}

type StartEvaluationRequest struct {
	ID                string `json:"id"`
	DatasetID         string `json:"dataset_id"`
	CandidatePromptID string `json:"candidate_prompt_id"`
	Provider          string `json:"provider"`
	Model             string `json:"model"`
}

type ReplayJobPayload struct {
	EvaluationRunID string `json:"evaluation_run_id"`
	DecisionID      string `json:"decision_id"`
	ContentHash     string `json:"content_hash"`
}

type ReplayRegistry struct{ providers map[string]sdk.ReplayProvider }

func NewReplayRegistry() *ReplayRegistry {
	return &ReplayRegistry{providers: map[string]sdk.ReplayProvider{}}
}

func (registry *ReplayRegistry) Register(name string, provider sdk.ReplayProvider) {
	registry.providers[name] = provider
}

func (registry *ReplayRegistry) Get(name string) (sdk.ReplayProvider, bool) {
	provider, exists := registry.providers[name]
	return provider, exists
}

type ReplayService struct {
	store store.Store
	now   Clock
}

func NewReplayService(repository store.Store, now Clock) *ReplayService {
	return &ReplayService{store: repository, now: now}
}

func (service *ReplayService) Freeze(ctx context.Context, tenantID string, request FreezeDatasetRequest) (sdk.Dataset, error) {
	if request.Name == "" || request.DecisionType == "" || request.From.IsZero() || request.To.IsZero() || !request.From.Before(request.To) {
		return sdk.Dataset{}, fmt.Errorf("%w: invalid dataset window", ErrInvalid)
	}
	decisions, err := service.store.ListDecisions(ctx, tenantID, request.From, request.To, request.DecisionType)
	if err != nil {
		return sdk.Dataset{}, err
	}
	if len(decisions) == 0 {
		return sdk.Dataset{}, fmt.Errorf("%w: dataset contains no decisions", ErrInvalid)
	}
	dataset := sdk.Dataset{ID: request.ID, TenantID: tenantID, Name: request.Name, DecisionType: request.DecisionType, From: request.From, To: request.To, CreatedAt: service.now()}
	if dataset.ID == "" {
		dataset.ID = ids.New("dataset")
	}
	for _, decision := range decisions {
		dataset.Samples = append(dataset.Samples, sdk.DatasetSample{DecisionID: decision.ID, ContentHash: decision.ContentHash})
	}
	dataset.ContentHash = ""
	digest, err := contenthash.JSON(dataset)
	if err != nil {
		return sdk.Dataset{}, err
	}
	dataset.ContentHash = digest
	if err := service.store.CreateDataset(ctx, dataset); err != nil {
		return sdk.Dataset{}, err
	}
	return dataset, nil
}

func (service *ReplayService) Start(ctx context.Context, tenantID string, request StartEvaluationRequest) (sdk.EvaluationRun, error) {
	dataset, err := service.store.GetDataset(ctx, tenantID, request.DatasetID)
	if err != nil {
		return sdk.EvaluationRun{}, err
	}
	if _, err := service.store.GetPrompt(ctx, tenantID, request.CandidatePromptID); err != nil {
		return sdk.EvaluationRun{}, err
	}
	if request.Provider == "" || request.Model == "" {
		return sdk.EvaluationRun{}, fmt.Errorf("%w: replay provider and model are required", ErrInvalid)
	}
	now := service.now()
	run := sdk.EvaluationRun{ID: request.ID, TenantID: tenantID, DatasetID: dataset.ID, CandidatePromptID: request.CandidatePromptID, Provider: request.Provider, Model: request.Model, Status: sdk.EvaluationRunning, SampleCount: len(dataset.Samples), CreatedAt: now, UpdatedAt: now}
	if run.ID == "" {
		run.ID = ids.New("eval")
	}
	if err := service.store.CreateEvaluationRun(ctx, run); err != nil {
		return sdk.EvaluationRun{}, err
	}
	for _, sample := range dataset.Samples {
		payload, _ := json.Marshal(ReplayJobPayload{EvaluationRunID: run.ID, DecisionID: sample.DecisionID, ContentHash: sample.ContentHash})
		job := sdk.Job{ID: ids.New("job"), TenantID: tenantID, Kind: ReplayJobKind, IdempotencyKey: fmt.Sprintf("replay:%s:%s", run.ID, sample.DecisionID), Payload: payload, Status: sdk.JobPending, AvailableAt: now, MaxAttempts: 5, CreatedAt: now, UpdatedAt: now}
		if _, err := service.store.Enqueue(ctx, job); err != nil {
			return sdk.EvaluationRun{}, err
		}
	}
	return run, nil
}

type ReplayWorker struct {
	store    store.Store
	registry *ReplayRegistry
	now      Clock
	owner    string
	lease    time.Duration
}

func NewReplayWorker(repository store.Store, registry *ReplayRegistry, owner string, now Clock) *ReplayWorker {
	return &ReplayWorker{store: repository, registry: registry, owner: owner, now: now, lease: 2 * time.Minute}
}

func (worker *ReplayWorker) RunOne(ctx context.Context) (bool, error) {
	job, err := worker.store.Lease(ctx, ReplayJobKind, worker.owner, worker.now(), worker.lease)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := worker.process(ctx, job); err != nil {
		retry := time.Duration(1<<min(job.AttemptCount, 6)) * time.Second
		if job.AttemptCount >= job.MaxAttempts {
			if recordErr := worker.recordTerminalFailure(ctx, job, err); recordErr != nil {
				return true, fmt.Errorf("process: %v; record terminal failure: %w", err, recordErr)
			}
		}
		if failErr := worker.store.Fail(ctx, job.TenantID, job.ID, worker.owner, worker.now(), err.Error(), retry); failErr != nil {
			return true, fmt.Errorf("process: %v; record failure: %w", err, failErr)
		}
		return true, err
	}
	return true, worker.store.Complete(ctx, job.TenantID, job.ID, worker.owner, worker.now())
}

func (worker *ReplayWorker) process(ctx context.Context, job sdk.Job) error {
	var payload ReplayJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return err
	}
	existing, err := worker.store.ListEvaluationSamples(ctx, job.TenantID, payload.EvaluationRunID)
	if err != nil {
		return err
	}
	for _, sample := range existing {
		if sample.DecisionID == payload.DecisionID {
			return worker.reconcile(ctx, job.TenantID, payload.EvaluationRunID)
		}
	}
	run, err := worker.store.GetEvaluationRun(ctx, job.TenantID, payload.EvaluationRunID)
	if err != nil {
		return err
	}
	decision, err := worker.store.GetDecision(ctx, job.TenantID, payload.DecisionID)
	if err != nil {
		return err
	}
	if decision.ContentHash != payload.ContentHash {
		return fmt.Errorf("frozen decision hash mismatch")
	}
	prompt, err := worker.store.GetPrompt(ctx, job.TenantID, run.CandidatePromptID)
	if err != nil {
		return err
	}
	provider, exists := worker.registry.Get(run.Provider)
	if !exists {
		return fmt.Errorf("replay provider %q is not registered", run.Provider)
	}
	started := worker.now()
	result, err := provider.Generate(ctx, sdk.ReplayRequest{Decision: decision, Prompt: prompt, Model: run.Model})
	if err != nil {
		return err
	}
	sample := sdk.EvaluationSample{ID: ids.New("esample"), TenantID: job.TenantID, EvaluationRunID: run.ID, DecisionID: decision.ID, SourceContentHash: decision.ContentHash, Recommendation: result.Recommendation, Latency: worker.now().Sub(started), InputTokens: result.InputTokens, OutputTokens: result.OutputTokens, EstimatedCostUSD: result.EstimatedCostUSD, CreatedAt: worker.now()}
	if err := validateReplayRecommendation(sample.Recommendation, decision); err != nil {
		return err
	}
	if err := worker.store.CreateEvaluationSample(ctx, sample); err != nil && !errors.Is(err, store.ErrConflict) {
		return err
	}
	return worker.reconcile(ctx, job.TenantID, run.ID)
}

func (worker *ReplayWorker) recordTerminalFailure(ctx context.Context, job sdk.Job, cause error) error {
	var payload ReplayJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return err
	}
	sample := sdk.EvaluationSample{
		ID: ids.New("esample"), TenantID: job.TenantID, EvaluationRunID: payload.EvaluationRunID,
		DecisionID: payload.DecisionID, SourceContentHash: payload.ContentHash, Error: cause.Error(), CreatedAt: worker.now(),
	}
	if err := worker.store.CreateEvaluationSample(ctx, sample); err != nil && !errors.Is(err, store.ErrConflict) {
		return err
	}
	return worker.reconcile(ctx, job.TenantID, payload.EvaluationRunID)
}

func (worker *ReplayWorker) reconcile(ctx context.Context, tenantID, runID string) error {
	run, err := worker.store.GetEvaluationRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	samples, err := worker.store.ListEvaluationSamples(ctx, tenantID, run.ID)
	if err != nil {
		return err
	}
	run.CompletedCount = 0
	run.FailedCount = 0
	for _, sample := range samples {
		if sample.Error == "" {
			run.CompletedCount++
		} else {
			run.FailedCount++
		}
	}
	run.UpdatedAt = worker.now()
	if run.CompletedCount+run.FailedCount >= run.SampleCount {
		if run.FailedCount > 0 {
			run.Status = sdk.EvaluationFailed
		} else {
			run.Status = sdk.EvaluationCompleted
		}
	}
	return worker.store.UpdateEvaluationRun(ctx, run)
}

func validateReplayRecommendation(recommendation sdk.Recommendation, source sdk.Decision) error {
	copy := source
	copy.Recommendation = recommendation
	return validateDecision(copy)
}
