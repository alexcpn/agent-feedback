package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"agentfeedback/internal/ids"
	"agentfeedback/internal/store"
	"agentfeedback/pkg/sdk"
)

const JudgeJobKind = "judge"

type JudgeJobPayload struct {
	DecisionID        string `json:"decision_id"`
	JudgeDefinitionID string `json:"judge_definition_id"`
	EvaluationWindow  string `json:"evaluation_window"`
	TriggerReason     string `json:"trigger_reason"`
	Trial             int    `json:"trial"`
}

type JudgeRegistry struct {
	providers map[string]sdk.Judge
}

func NewJudgeRegistry() *JudgeRegistry {
	return &JudgeRegistry{providers: map[string]sdk.Judge{}}
}

func (registry *JudgeRegistry) Register(provider string, judge sdk.Judge) {
	registry.providers[provider] = judge
}

func (registry *JudgeRegistry) Get(provider string) (sdk.Judge, bool) {
	judge, exists := registry.providers[provider]
	return judge, exists
}

type JudgeService struct {
	store store.Store
	now   Clock
}

func NewJudgeService(repository store.Store, now Clock) *JudgeService {
	return &JudgeService{store: repository, now: now}
}

func (service *JudgeService) CreateDefinition(ctx context.Context, definition sdk.JudgeDefinition) (sdk.JudgeDefinition, error) {
	if definition.ID == "" {
		definition.ID = ids.New("judge")
	}
	if definition.CreatedAt.IsZero() {
		definition.CreatedAt = service.now()
	}
	if definition.TenantID == "" || definition.Name == "" || definition.Version == "" || definition.Provider == "" || definition.Model == "" || definition.PromptVersion == "" || definition.RubricVersion == "" || len(definition.Criteria) == 0 {
		return sdk.JudgeDefinition{}, fmt.Errorf("%w: incomplete judge definition", ErrInvalid)
	}
	weight := 0.0
	for _, criterion := range definition.Criteria {
		if criterion.Name == "" || criterion.Description == "" || criterion.Weight < 0 {
			return sdk.JudgeDefinition{}, fmt.Errorf("%w: invalid judge criterion", ErrInvalid)
		}
		weight += criterion.Weight
	}
	if weight <= 0 {
		return sdk.JudgeDefinition{}, fmt.Errorf("%w: judge criterion weights must sum above zero", ErrInvalid)
	}
	if err := service.store.CreateJudgeDefinition(ctx, definition); err != nil {
		return sdk.JudgeDefinition{}, err
	}
	return definition, nil
}

func (service *JudgeService) CreatePolicy(ctx context.Context, policy sdk.JudgePolicy) (sdk.JudgePolicy, error) {
	if policy.ID == "" {
		policy.ID = ids.New("jpolicy")
	}
	if policy.CreatedAt.IsZero() {
		policy.CreatedAt = service.now()
	}
	if policy.TenantID == "" || policy.Name == "" || policy.JudgeDefinitionID == "" || policy.DecisionType == "" {
		return sdk.JudgePolicy{}, fmt.Errorf("%w: incomplete judge policy", ErrInvalid)
	}
	if _, err := service.store.GetJudgeDefinition(ctx, policy.TenantID, policy.JudgeDefinitionID); err != nil {
		return sdk.JudgePolicy{}, err
	}
	if policy.Mode != sdk.JudgeAlways && policy.Mode != sdk.JudgePeriodicSample && policy.Mode != sdk.JudgeRiskTriggered && policy.Mode != sdk.JudgeOnDemand && policy.Mode != sdk.JudgeDisabled {
		return sdk.JudgePolicy{}, fmt.Errorf("%w: unsupported judge mode", ErrInvalid)
	}
	if policy.Mode == sdk.JudgePeriodicSample && (policy.SampleRate <= 0 || policy.SampleRate > 1) {
		return sdk.JudgePolicy{}, fmt.Errorf("%w: periodic sample rate must be in (0,1]", ErrInvalid)
	}
	if policy.Lookback <= 0 {
		policy.Lookback = sdk.Duration(24 * time.Hour)
	}
	if policy.Interval <= 0 {
		policy.Interval = sdk.Duration(24 * time.Hour)
	}
	if policy.MaxSamples <= 0 {
		policy.MaxSamples = 1000
	}
	if err := service.store.CreateJudgePolicy(ctx, policy); err != nil {
		return sdk.JudgePolicy{}, err
	}
	return policy, nil
}

func (service *JudgeService) SchedulePolicy(ctx context.Context, tenantID, policyID string, at time.Time) (int, error) {
	policy, err := service.store.GetJudgePolicy(ctx, tenantID, policyID)
	if err != nil {
		return 0, err
	}
	if !policy.Enabled || policy.Mode == sdk.JudgeDisabled || policy.Mode == sdk.JudgeOnDemand {
		return 0, nil
	}
	windowStart := at.UTC().Truncate(time.Duration(policy.Interval))
	windowID := fmt.Sprintf("%s:%s", policy.ID, windowStart.Format(time.RFC3339))
	if _, err := service.store.CreateJudgeWindow(ctx, tenantID, windowID); err != nil {
		return 0, err
	}
	decisions, err := service.store.ListDecisions(ctx, tenantID, at.Add(-time.Duration(policy.Lookback)), at.Add(time.Nanosecond), policy.DecisionType)
	if err != nil {
		return 0, err
	}
	selected := selectDecisions(policy, windowID, decisions)
	created := 0
	for _, decision := range selected {
		wasCreated, enqueueErr := service.enqueue(ctx, tenantID, decision.ID, policy.JudgeDefinitionID, windowID, string(policy.Mode), 1)
		if enqueueErr != nil {
			return created, enqueueErr
		}
		if wasCreated {
			created++
		}
	}
	return created, nil
}

func (service *JudgeService) ScheduleAll(ctx context.Context, tenantID string, at time.Time) (int, error) {
	policies, err := service.store.ListJudgePolicies(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, policy := range policies {
		created, scheduleErr := service.SchedulePolicy(ctx, tenantID, policy.ID, at)
		if scheduleErr != nil {
			return total, scheduleErr
		}
		total += created
	}
	return total, nil
}

func (service *JudgeService) ScheduleActive(ctx context.Context, at time.Time) (int, error) {
	policies, err := service.store.ListActiveJudgePolicies(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, policy := range policies {
		created, scheduleErr := service.SchedulePolicy(ctx, policy.TenantID, policy.ID, at)
		if scheduleErr != nil {
			return total, scheduleErr
		}
		total += created
	}
	return total, nil
}

func (service *JudgeService) ScheduleOnDemand(ctx context.Context, tenantID, decisionID, definitionID string, trial int) (bool, error) {
	if _, err := service.store.GetDecision(ctx, tenantID, decisionID); err != nil {
		return false, err
	}
	if _, err := service.store.GetJudgeDefinition(ctx, tenantID, definitionID); err != nil {
		return false, err
	}
	if trial <= 0 {
		trial = 1
	}
	windowID := fmt.Sprintf("on-demand:%s:%s:%d", decisionID, definitionID, trial)
	return service.enqueue(ctx, tenantID, decisionID, definitionID, windowID, "on_demand", trial)
}

func (service *JudgeService) enqueue(ctx context.Context, tenantID, decisionID, definitionID, windowID, reason string, trial int) (bool, error) {
	payload := JudgeJobPayload{
		DecisionID: decisionID, JudgeDefinitionID: definitionID, EvaluationWindow: windowID, TriggerReason: reason, Trial: trial,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	now := service.now()
	job := sdk.Job{
		ID: ids.New("job"), TenantID: tenantID, Kind: JudgeJobKind,
		IdempotencyKey: fmt.Sprintf("judge:%s:%s:%s:%d", decisionID, definitionID, windowID, trial),
		Payload:        encoded, Status: sdk.JobPending, AvailableAt: now, MaxAttempts: 5, CreatedAt: now, UpdatedAt: now,
	}
	return service.store.Enqueue(ctx, job)
}

func selectDecisions(policy sdk.JudgePolicy, windowID string, decisions []sdk.Decision) []sdk.Decision {
	type ranked struct {
		decision sdk.Decision
		rank     uint64
	}
	rankedDecisions := make([]ranked, 0, len(decisions))
	for _, decision := range decisions {
		include := false
		rank := stableRank(policy.ID, windowID, decision.ID)
		switch policy.Mode {
		case sdk.JudgeAlways:
			include = true
		case sdk.JudgePeriodicSample:
			include = float64(rank)/float64(math.MaxUint64) < policy.SampleRate
		case sdk.JudgeRiskTriggered:
			include = decision.Recommendation.Confidence >= policy.RiskConfidenceGTE
		}
		if include {
			rankedDecisions = append(rankedDecisions, ranked{decision: decision, rank: rank})
		}
	}
	sort.Slice(rankedDecisions, func(left, right int) bool {
		if rankedDecisions[left].rank == rankedDecisions[right].rank {
			return rankedDecisions[left].decision.ID < rankedDecisions[right].decision.ID
		}
		return rankedDecisions[left].rank < rankedDecisions[right].rank
	})
	limit := policy.MaxSamples
	if limit <= 0 || limit > len(rankedDecisions) {
		limit = len(rankedDecisions)
	}
	result := make([]sdk.Decision, limit)
	for index := 0; index < limit; index++ {
		result[index] = rankedDecisions[index].decision
	}
	return result
}

func stableRank(parts ...string) uint64 {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return binary.BigEndian.Uint64(hash.Sum(nil)[:8])
}

type JudgeWorker struct {
	store    store.Store
	registry *JudgeRegistry
	now      Clock
	owner    string
	lease    time.Duration
}

func NewJudgeWorker(repository store.Store, registry *JudgeRegistry, owner string, now Clock) *JudgeWorker {
	return &JudgeWorker{store: repository, registry: registry, owner: owner, now: now, lease: time.Minute}
}

func (worker *JudgeWorker) RunOne(ctx context.Context) (bool, error) {
	now := worker.now()
	job, err := worker.store.Lease(ctx, JudgeJobKind, worker.owner, now, worker.lease)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := worker.process(ctx, job); err != nil {
		retry := time.Duration(1<<min(job.AttemptCount, 6)) * time.Second
		if failErr := worker.store.Fail(ctx, job.TenantID, job.ID, worker.owner, worker.now(), err.Error(), retry); failErr != nil {
			return true, fmt.Errorf("process: %v; record failure: %w", err, failErr)
		}
		return true, err
	}
	return true, worker.store.Complete(ctx, job.TenantID, job.ID, worker.owner, worker.now())
}

func (worker *JudgeWorker) process(ctx context.Context, job sdk.Job) error {
	var payload JudgeJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode judge job: %w", err)
	}
	decision, err := worker.store.GetDecision(ctx, job.TenantID, payload.DecisionID)
	if err != nil {
		return err
	}
	definition, err := worker.store.GetJudgeDefinition(ctx, job.TenantID, payload.JudgeDefinitionID)
	if err != nil {
		return err
	}
	existingResults, err := worker.store.ListJudgeResults(ctx, job.TenantID, decision.ID)
	if err != nil {
		return err
	}
	for _, existing := range existingResults {
		if existing.JudgeDefinitionID == definition.ID && existing.EvaluationWindow == payload.EvaluationWindow && existing.Trial == payload.Trial {
			return nil
		}
	}
	judge, exists := worker.registry.Get(definition.Provider)
	if !exists {
		return fmt.Errorf("judge provider %q is not registered", definition.Provider)
	}
	var outcome *sdk.Outcome
	if definition.IncludeOutcome {
		latest, outcomeErr := worker.store.LatestOutcome(ctx, job.TenantID, decision.ID)
		if outcomeErr != nil {
			return fmt.Errorf("load required outcome: %w", outcomeErr)
		}
		outcome = &latest
	}
	started := worker.now()
	result, err := judge.Evaluate(ctx, sdk.JudgeRequest{Decision: decision, Outcome: outcome, Definition: definition})
	if err != nil {
		return err
	}
	result.ID = ids.New("jresult")
	result.TenantID = job.TenantID
	result.DecisionID = decision.ID
	result.JudgeDefinitionID = definition.ID
	result.EvaluationWindow = payload.EvaluationWindow
	result.TriggerReason = payload.TriggerReason
	result.Trial = payload.Trial
	result.Model = definition.Model
	result.PromptVersion = definition.PromptVersion
	result.RubricVersion = definition.RubricVersion
	result.Latency = worker.now().Sub(started)
	result.CreatedAt = worker.now()
	if result.OverallScore < 0 || result.OverallScore > 1 || result.JudgeConfidence < 0 || result.JudgeConfidence > 1 {
		return fmt.Errorf("judge returned scores outside [0,1]")
	}
	if err := worker.store.CreateJudgeResult(ctx, result); errors.Is(err, store.ErrConflict) {
		return nil
	} else {
		return err
	}
}
