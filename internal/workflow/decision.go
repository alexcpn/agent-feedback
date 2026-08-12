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

var ErrInvalid = errors.New("invalid input")

type Clock func() time.Time

func UTCNow() time.Time { return time.Now().UTC() }

type DecisionService struct {
	store store.Store
	now   Clock
}

func NewDecisionService(repository store.Store, now Clock) *DecisionService {
	return &DecisionService{store: repository, now: now}
}

func (service *DecisionService) Record(ctx context.Context, decision sdk.Decision) (sdk.Decision, error) {
	if decision.ID == "" {
		decision.ID = ids.New("dec")
	}
	if decision.DecisionTime.IsZero() {
		decision.DecisionTime = service.now()
	}
	if decision.CreatedAt.IsZero() {
		decision.CreatedAt = service.now()
	}
	if decision.InformationCutoff.IsZero() {
		decision.InformationCutoff = decision.DecisionTime
	}
	if err := prepareEvidence(&decision); err != nil {
		return sdk.Decision{}, err
	}
	if err := validateDecision(decision); err != nil {
		return sdk.Decision{}, err
	}
	decision.ContentHash = ""
	hash, err := contenthash.JSON(decision)
	if err != nil {
		return sdk.Decision{}, fmt.Errorf("hash decision: %w", err)
	}
	decision.ContentHash = hash
	if err := service.store.CreateDecision(ctx, decision); err != nil {
		return sdk.Decision{}, err
	}
	return decision, nil
}

func (service *DecisionService) Get(ctx context.Context, tenantID, decisionID string) (sdk.Decision, error) {
	return service.store.GetDecision(ctx, tenantID, decisionID)
}

func prepareEvidence(decision *sdk.Decision) error {
	if decision.Evidence.ID == "" {
		decision.Evidence.ID = ids.New("evm")
	}
	for index := range decision.Evidence.Items {
		item := &decision.Evidence.Items[index]
		if item.ID == "" {
			item.ID = ids.New("ev")
		}
		if item.RetrievedAt.IsZero() {
			item.RetrievedAt = decision.DecisionTime
		}
		if item.ContentHash == "" {
			digest, err := contenthash.JSON(json.RawMessage(item.Content))
			if err != nil {
				return fmt.Errorf("hash evidence item: %w", err)
			}
			item.ContentHash = digest
		}
	}
	manifestForHash := decision.Evidence
	manifestForHash.ContentHash = ""
	digest, err := contenthash.JSON(manifestForHash)
	if err != nil {
		return fmt.Errorf("hash evidence manifest: %w", err)
	}
	decision.Evidence.ContentHash = digest
	return nil
}

func validateDecision(decision sdk.Decision) error {
	required := map[string]string{
		"tenant_id":        decision.TenantID,
		"pipeline_id":      decision.PipelineID,
		"pipeline_version": decision.PipelineVersion,
		"run_id":           decision.RunID,
		"subject_id":       decision.SubjectID,
		"decision_type":    decision.DecisionType,
		"outcome_horizon":  decision.OutcomeHorizon,
		"model_config_id":  decision.ModelConfigID,
		"output_schema_id": decision.OutputSchemaID,
	}
	for name, value := range required {
		if value == "" {
			return fmt.Errorf("%w: %s is required", ErrInvalid, name)
		}
	}
	if len(decision.PromptVersions) == 0 {
		return fmt.Errorf("%w: at least one prompt version is required", ErrInvalid)
	}
	if decision.InformationCutoff.After(decision.DecisionTime) {
		return fmt.Errorf("%w: information cutoff is after decision time", ErrInvalid)
	}
	if decision.Recommendation.Action == "" || decision.Recommendation.Summary == "" {
		return fmt.Errorf("%w: recommendation action and summary are required", ErrInvalid)
	}
	if decision.Recommendation.Confidence < 0 || decision.Recommendation.Confidence > 1 {
		return fmt.Errorf("%w: confidence must be between 0 and 1", ErrInvalid)
	}
	if decision.Recommendation.Probability != nil && (*decision.Recommendation.Probability < 0 || *decision.Recommendation.Probability > 1) {
		return fmt.Errorf("%w: probability must be between 0 and 1", ErrInvalid)
	}
	evidenceIDs := make(map[string]struct{}, len(decision.Evidence.Items))
	for _, item := range decision.Evidence.Items {
		if item.SourceType == "" || len(item.Content) == 0 {
			return fmt.Errorf("%w: evidence source type and content are required", ErrInvalid)
		}
		if item.PublishedAt != nil && item.PublishedAt.After(decision.InformationCutoff) {
			return fmt.Errorf("%w: evidence %s was published after the information cutoff", ErrInvalid, item.ID)
		}
		if item.RetrievedAt.After(decision.DecisionTime) {
			return fmt.Errorf("%w: evidence %s was retrieved after the decision", ErrInvalid, item.ID)
		}
		evidenceIDs[item.ID] = struct{}{}
	}
	for _, claim := range decision.Recommendation.Claims {
		if claim.ID == "" || claim.Text == "" || len(claim.EvidenceIDs) == 0 {
			return fmt.Errorf("%w: each claim requires id, text, and evidence", ErrInvalid)
		}
		for _, evidenceID := range claim.EvidenceIDs {
			if _, exists := evidenceIDs[evidenceID]; !exists {
				return fmt.Errorf("%w: claim %s references missing evidence %s", ErrInvalid, claim.ID, evidenceID)
			}
		}
	}
	return nil
}

type OutcomeService struct {
	store store.Store
	now   Clock
}

func NewOutcomeService(repository store.Store, now Clock) *OutcomeService {
	return &OutcomeService{store: repository, now: now}
}

func (service *OutcomeService) Append(ctx context.Context, tenantID, decisionID string, outcome sdk.Outcome) (sdk.Outcome, error) {
	if _, err := service.store.GetDecision(ctx, tenantID, decisionID); err != nil {
		return sdk.Outcome{}, err
	}
	outcome.TenantID = tenantID
	outcome.DecisionID = decisionID
	if outcome.ID == "" {
		outcome.ID = ids.New("out")
	}
	if outcome.CreatedAt.IsZero() {
		outcome.CreatedAt = service.now()
	}
	if outcome.AvailableAt.IsZero() {
		outcome.AvailableAt = service.now()
	}
	if outcome.ObservedAt.IsZero() || outcome.Source == "" || len(outcome.Value) == 0 {
		return sdk.Outcome{}, fmt.Errorf("%w: observed_at, source, and value are required", ErrInvalid)
	}
	latest, err := service.store.LatestOutcome(ctx, tenantID, decisionID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return sdk.Outcome{}, err
	}
	if outcome.Version == 0 {
		outcome.Version = latest.Version + 1
	}
	if outcome.Version <= latest.Version {
		return sdk.Outcome{}, fmt.Errorf("%w: outcome version must be greater than %d", ErrInvalid, latest.Version)
	}
	if err := service.store.AppendOutcome(ctx, outcome); err != nil {
		return sdk.Outcome{}, err
	}
	return outcome, nil
}
