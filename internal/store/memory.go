package store

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"agentfeedback/pkg/sdk"
)

type Memory struct {
	mu                 sync.RWMutex
	decisions          map[string]sdk.Decision
	outcomes           map[string][]sdk.Outcome
	judgeDefinitions   map[string]sdk.JudgeDefinition
	judgePolicies      map[string]sdk.JudgePolicy
	judgeWindows       map[string]struct{}
	judgeResults       map[string]sdk.JudgeResult
	jobs               map[string]sdk.Job
	jobKeys            map[string]string
	prompts            map[string]sdk.PromptArtifact
	deployments        map[string]sdk.Deployment
	promotionDecisions map[string]sdk.PromotionDecision
	datasets           map[string]sdk.Dataset
	evaluationRuns     map[string]sdk.EvaluationRun
	evaluationSamples  map[string]sdk.EvaluationSample
}

func NewMemory() *Memory {
	return &Memory{
		decisions:          map[string]sdk.Decision{},
		outcomes:           map[string][]sdk.Outcome{},
		judgeDefinitions:   map[string]sdk.JudgeDefinition{},
		judgePolicies:      map[string]sdk.JudgePolicy{},
		judgeWindows:       map[string]struct{}{},
		judgeResults:       map[string]sdk.JudgeResult{},
		jobs:               map[string]sdk.Job{},
		jobKeys:            map[string]string{},
		prompts:            map[string]sdk.PromptArtifact{},
		deployments:        map[string]sdk.Deployment{},
		promotionDecisions: map[string]sdk.PromotionDecision{},
		datasets:           map[string]sdk.Dataset{},
		evaluationRuns:     map[string]sdk.EvaluationRun{},
		evaluationSamples:  map[string]sdk.EvaluationSample{},
	}
}

func scoped(tenantID, id string) string { return tenantID + ":" + id }

func clone[T any](value T) T {
	data, _ := json.Marshal(value)
	var result T
	_ = json.Unmarshal(data, &result)
	return result
}

func (memory *Memory) CreateDecision(_ context.Context, decision sdk.Decision) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(decision.TenantID, decision.ID)
	if _, exists := memory.decisions[key]; exists {
		return ErrConflict
	}
	memory.decisions[key] = clone(decision)
	return nil
}

func (memory *Memory) GetDecision(_ context.Context, tenantID, id string) (sdk.Decision, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	decision, exists := memory.decisions[scoped(tenantID, id)]
	if !exists {
		return sdk.Decision{}, ErrNotFound
	}
	return clone(decision), nil
}

func (memory *Memory) ListDecisions(_ context.Context, tenantID string, from, to time.Time, decisionType string) ([]sdk.Decision, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]sdk.Decision, 0)
	for _, decision := range memory.decisions {
		if decision.TenantID != tenantID || decision.DecisionTime.Before(from) || !decision.DecisionTime.Before(to) {
			continue
		}
		if decisionType != "" && decision.DecisionType != decisionType {
			continue
		}
		result = append(result, clone(decision))
	}
	sort.Slice(result, func(left, right int) bool { return result[left].ID < result[right].ID })
	return result, nil
}

func (memory *Memory) AppendOutcome(_ context.Context, outcome sdk.Outcome) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(outcome.TenantID, outcome.DecisionID)
	for _, existing := range memory.outcomes[key] {
		if existing.Version == outcome.Version || existing.ID == outcome.ID {
			return ErrConflict
		}
	}
	memory.outcomes[key] = append(memory.outcomes[key], clone(outcome))
	return nil
}

func (memory *Memory) LatestOutcome(_ context.Context, tenantID, decisionID string) (sdk.Outcome, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	outcomes := memory.outcomes[scoped(tenantID, decisionID)]
	if len(outcomes) == 0 {
		return sdk.Outcome{}, ErrNotFound
	}
	latest := outcomes[0]
	for _, outcome := range outcomes[1:] {
		if outcome.Version > latest.Version {
			latest = outcome
		}
	}
	return clone(latest), nil
}

func (memory *Memory) CreateJudgeDefinition(_ context.Context, definition sdk.JudgeDefinition) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(definition.TenantID, definition.ID)
	if _, exists := memory.judgeDefinitions[key]; exists {
		return ErrConflict
	}
	memory.judgeDefinitions[key] = clone(definition)
	return nil
}

func (memory *Memory) GetJudgeDefinition(_ context.Context, tenantID, id string) (sdk.JudgeDefinition, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	definition, exists := memory.judgeDefinitions[scoped(tenantID, id)]
	if !exists {
		return sdk.JudgeDefinition{}, ErrNotFound
	}
	return clone(definition), nil
}

func (memory *Memory) CreateJudgePolicy(_ context.Context, policy sdk.JudgePolicy) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(policy.TenantID, policy.ID)
	if _, exists := memory.judgePolicies[key]; exists {
		return ErrConflict
	}
	memory.judgePolicies[key] = clone(policy)
	return nil
}

func (memory *Memory) GetJudgePolicy(_ context.Context, tenantID, id string) (sdk.JudgePolicy, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	policy, exists := memory.judgePolicies[scoped(tenantID, id)]
	if !exists {
		return sdk.JudgePolicy{}, ErrNotFound
	}
	return clone(policy), nil
}

func (memory *Memory) ListJudgePolicies(_ context.Context, tenantID string) ([]sdk.JudgePolicy, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]sdk.JudgePolicy, 0)
	for _, policy := range memory.judgePolicies {
		if policy.TenantID == tenantID {
			result = append(result, clone(policy))
		}
	}
	sort.Slice(result, func(left, right int) bool { return result[left].ID < result[right].ID })
	return result, nil
}

func (memory *Memory) ListActiveJudgePolicies(_ context.Context) ([]sdk.JudgePolicy, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]sdk.JudgePolicy, 0)
	for _, policy := range memory.judgePolicies {
		if policy.Enabled {
			result = append(result, clone(policy))
		}
	}
	sort.Slice(result, func(left, right int) bool {
		if result[left].TenantID == result[right].TenantID {
			return result[left].ID < result[right].ID
		}
		return result[left].TenantID < result[right].TenantID
	})
	return result, nil
}

func (memory *Memory) CreateJudgeWindow(_ context.Context, tenantID, windowID string) (bool, error) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(tenantID, windowID)
	if _, exists := memory.judgeWindows[key]; exists {
		return false, nil
	}
	memory.judgeWindows[key] = struct{}{}
	return true, nil
}

func (memory *Memory) CreateJudgeResult(_ context.Context, result sdk.JudgeResult) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(result.TenantID, result.ID)
	if _, exists := memory.judgeResults[key]; exists {
		return ErrConflict
	}
	for _, existing := range memory.judgeResults {
		if existing.TenantID == result.TenantID && existing.DecisionID == result.DecisionID && existing.JudgeDefinitionID == result.JudgeDefinitionID && existing.EvaluationWindow == result.EvaluationWindow && existing.Trial == result.Trial {
			return ErrConflict
		}
	}
	memory.judgeResults[key] = clone(result)
	return nil
}

func (memory *Memory) GetJudgeResult(_ context.Context, tenantID, id string) (sdk.JudgeResult, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result, exists := memory.judgeResults[scoped(tenantID, id)]
	if !exists {
		return sdk.JudgeResult{}, ErrNotFound
	}
	return clone(result), nil
}

func (memory *Memory) ListJudgeResults(_ context.Context, tenantID, decisionID string) ([]sdk.JudgeResult, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]sdk.JudgeResult, 0)
	for _, judgeResult := range memory.judgeResults {
		if judgeResult.TenantID == tenantID && (decisionID == "" || judgeResult.DecisionID == decisionID) {
			result = append(result, clone(judgeResult))
		}
	}
	sort.Slice(result, func(left, right int) bool { return result[left].CreatedAt.Before(result[right].CreatedAt) })
	return result, nil
}

func (memory *Memory) Enqueue(_ context.Context, job sdk.Job) (bool, error) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(job.TenantID, job.IdempotencyKey)
	if _, exists := memory.jobKeys[key]; exists {
		return false, nil
	}
	memory.jobs[scoped(job.TenantID, job.ID)] = clone(job)
	memory.jobKeys[key] = job.ID
	return true, nil
}

func (memory *Memory) Lease(_ context.Context, kind, owner string, now time.Time, duration time.Duration) (sdk.Job, error) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	keys := make([]string, 0, len(memory.jobs))
	for key := range memory.jobs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		job := memory.jobs[key]
		eligible := job.Kind == kind && !job.AvailableAt.After(now) && (job.Status == sdk.JobPending || (job.Status == sdk.JobLeased && !job.LeaseExpiresAt.After(now)))
		if !eligible || job.AttemptCount >= job.MaxAttempts {
			continue
		}
		job.Status = sdk.JobLeased
		job.LeaseOwner = owner
		job.LeaseExpiresAt = now.Add(duration)
		job.AttemptCount++
		job.UpdatedAt = now
		memory.jobs[key] = job
		return clone(job), nil
	}
	return sdk.Job{}, ErrNotFound
}

func (memory *Memory) Complete(_ context.Context, tenantID, jobID, owner string, now time.Time) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(tenantID, jobID)
	job, exists := memory.jobs[key]
	if !exists {
		return ErrNotFound
	}
	if job.Status != sdk.JobLeased || job.LeaseOwner != owner {
		return ErrConflict
	}
	job.Status = sdk.JobCompleted
	job.LeaseOwner = ""
	job.LeaseExpiresAt = time.Time{}
	job.UpdatedAt = now
	memory.jobs[key] = job
	return nil
}

func (memory *Memory) Fail(_ context.Context, tenantID, jobID, owner string, now time.Time, message string, retryAfter time.Duration) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(tenantID, jobID)
	job, exists := memory.jobs[key]
	if !exists {
		return ErrNotFound
	}
	if job.Status != sdk.JobLeased || job.LeaseOwner != owner {
		return ErrConflict
	}
	job.LastError = message
	job.LeaseOwner = ""
	job.LeaseExpiresAt = time.Time{}
	job.UpdatedAt = now
	if job.AttemptCount >= job.MaxAttempts {
		job.Status = sdk.JobFailed
	} else {
		job.Status = sdk.JobPending
		job.AvailableAt = now.Add(retryAfter)
	}
	memory.jobs[key] = job
	return nil
}

func (memory *Memory) CreatePrompt(_ context.Context, prompt sdk.PromptArtifact) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(prompt.TenantID, prompt.ID)
	if _, exists := memory.prompts[key]; exists {
		return ErrConflict
	}
	memory.prompts[key] = clone(prompt)
	return nil
}

func (memory *Memory) GetPrompt(_ context.Context, tenantID, id string) (sdk.PromptArtifact, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	prompt, exists := memory.prompts[scoped(tenantID, id)]
	if !exists {
		return sdk.PromptArtifact{}, ErrNotFound
	}
	return clone(prompt), nil
}

func (memory *Memory) CreateDeployment(_ context.Context, deployment sdk.Deployment) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(deployment.TenantID, deployment.ID)
	if _, exists := memory.deployments[key]; exists {
		return ErrConflict
	}
	memory.deployments[key] = clone(deployment)
	return nil
}

func (memory *Memory) GetDeployment(_ context.Context, tenantID, id string) (sdk.Deployment, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	deployment, exists := memory.deployments[scoped(tenantID, id)]
	if !exists {
		return sdk.Deployment{}, ErrNotFound
	}
	return clone(deployment), nil
}

func (memory *Memory) UpdateDeployment(_ context.Context, deployment sdk.Deployment, expectedRevision int) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(deployment.TenantID, deployment.ID)
	existing, exists := memory.deployments[key]
	if !exists {
		return ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return ErrConflict
	}
	memory.deployments[key] = clone(deployment)
	return nil
}

func (memory *Memory) CreatePromotionDecision(_ context.Context, decision sdk.PromotionDecision) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(decision.TenantID, decision.ID)
	if _, exists := memory.promotionDecisions[key]; exists {
		return ErrConflict
	}
	memory.promotionDecisions[key] = clone(decision)
	return nil
}

func (memory *Memory) CommitPromotion(_ context.Context, decision sdk.PromotionDecision, deployment sdk.Deployment, expectedRevision int) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	deploymentKey := scoped(deployment.TenantID, deployment.ID)
	existing, exists := memory.deployments[deploymentKey]
	if !exists {
		return ErrNotFound
	}
	if existing.Revision != expectedRevision {
		return ErrConflict
	}
	decisionKey := scoped(decision.TenantID, decision.ID)
	if _, exists := memory.promotionDecisions[decisionKey]; exists {
		return ErrConflict
	}
	memory.promotionDecisions[decisionKey] = clone(decision)
	memory.deployments[deploymentKey] = clone(deployment)
	return nil
}

func (memory *Memory) CreateDataset(_ context.Context, dataset sdk.Dataset) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(dataset.TenantID, dataset.ID)
	if _, exists := memory.datasets[key]; exists {
		return ErrConflict
	}
	memory.datasets[key] = clone(dataset)
	return nil
}

func (memory *Memory) GetDataset(_ context.Context, tenantID, id string) (sdk.Dataset, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	dataset, exists := memory.datasets[scoped(tenantID, id)]
	if !exists {
		return sdk.Dataset{}, ErrNotFound
	}
	return clone(dataset), nil
}

func (memory *Memory) CreateEvaluationRun(_ context.Context, run sdk.EvaluationRun) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(run.TenantID, run.ID)
	if _, exists := memory.evaluationRuns[key]; exists {
		return ErrConflict
	}
	memory.evaluationRuns[key] = clone(run)
	return nil
}

func (memory *Memory) GetEvaluationRun(_ context.Context, tenantID, id string) (sdk.EvaluationRun, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	run, exists := memory.evaluationRuns[scoped(tenantID, id)]
	if !exists {
		return sdk.EvaluationRun{}, ErrNotFound
	}
	return clone(run), nil
}

func (memory *Memory) UpdateEvaluationRun(_ context.Context, run sdk.EvaluationRun) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(run.TenantID, run.ID)
	if _, exists := memory.evaluationRuns[key]; !exists {
		return ErrNotFound
	}
	memory.evaluationRuns[key] = clone(run)
	return nil
}

func (memory *Memory) CreateEvaluationSample(_ context.Context, sample sdk.EvaluationSample) error {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	key := scoped(sample.TenantID, sample.ID)
	if _, exists := memory.evaluationSamples[key]; exists {
		return ErrConflict
	}
	for _, existing := range memory.evaluationSamples {
		if existing.TenantID == sample.TenantID && existing.EvaluationRunID == sample.EvaluationRunID && existing.DecisionID == sample.DecisionID {
			return ErrConflict
		}
	}
	memory.evaluationSamples[key] = clone(sample)
	return nil
}

func (memory *Memory) ListEvaluationSamples(_ context.Context, tenantID, runID string) ([]sdk.EvaluationSample, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]sdk.EvaluationSample, 0)
	for _, sample := range memory.evaluationSamples {
		if sample.TenantID == tenantID && sample.EvaluationRunID == runID {
			result = append(result, clone(sample))
		}
	}
	sort.Slice(result, func(left, right int) bool { return result[left].DecisionID < result[right].DecisionID })
	return result, nil
}
