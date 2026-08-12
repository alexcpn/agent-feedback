package workflow

import (
	"context"
	"fmt"

	"agentfeedback/internal/contenthash"
	"agentfeedback/internal/ids"
	"agentfeedback/internal/store"
	"agentfeedback/pkg/sdk"
)

type PromotionService struct {
	store store.Store
	now   Clock
}

func NewPromotionService(repository store.Store, now Clock) *PromotionService {
	return &PromotionService{store: repository, now: now}
}

func (service *PromotionService) CreatePrompt(ctx context.Context, prompt sdk.PromptArtifact) (sdk.PromptArtifact, error) {
	if prompt.ID == "" {
		prompt.ID = ids.New("prompt")
	}
	if prompt.CreatedAt.IsZero() {
		prompt.CreatedAt = service.now()
	}
	if prompt.TenantID == "" || prompt.Name == "" || prompt.Version == "" || prompt.Content == "" || prompt.OutputSchemaID == "" {
		return sdk.PromptArtifact{}, fmt.Errorf("%w: incomplete prompt artifact", ErrInvalid)
	}
	prompt.ContentHash = ""
	digest, err := contenthash.JSON(prompt)
	if err != nil {
		return sdk.PromptArtifact{}, err
	}
	prompt.ContentHash = digest
	if err := service.store.CreatePrompt(ctx, prompt); err != nil {
		return sdk.PromptArtifact{}, err
	}
	return prompt, nil
}

func (service *PromotionService) CreateDeployment(ctx context.Context, deployment sdk.Deployment, actor string) (sdk.Deployment, error) {
	if deployment.ID == "" {
		deployment.ID = ids.New("deploy")
	}
	if deployment.TenantID == "" || deployment.Name == "" || deployment.ActivePromptID == "" {
		return sdk.Deployment{}, fmt.Errorf("%w: incomplete deployment", ErrInvalid)
	}
	if _, err := service.store.GetPrompt(ctx, deployment.TenantID, deployment.ActivePromptID); err != nil {
		return sdk.Deployment{}, err
	}
	now := service.now()
	deployment.Revision = 1
	deployment.CreatedAt = now
	deployment.UpdatedAt = now
	deployment.History = []sdk.DeploymentRevision{{Revision: 1, PromptID: deployment.ActivePromptID, Reason: "initial", Actor: actor, CreatedAt: now}}
	if err := service.store.CreateDeployment(ctx, deployment); err != nil {
		return sdk.Deployment{}, err
	}
	return deployment, nil
}

func (service *PromotionService) Promote(ctx context.Context, tenantID, deploymentID, actor string, policy sdk.PromotionPolicy, evidence sdk.PromotionEvidence) (sdk.PromotionDecision, error) {
	deployment, err := service.store.GetDeployment(ctx, tenantID, deploymentID)
	if err != nil {
		return sdk.PromotionDecision{}, err
	}
	if _, err := service.store.GetPrompt(ctx, tenantID, evidence.CandidatePromptID); err != nil {
		return sdk.PromotionDecision{}, err
	}
	if policy.MinSamples > 0 {
		if evidence.EvaluationRunID == "" {
			return sdk.PromotionDecision{}, fmt.Errorf("%w: evaluation run is required", ErrInvalid)
		}
		evaluationRun, err := service.store.GetEvaluationRun(ctx, tenantID, evidence.EvaluationRunID)
		if err != nil {
			return sdk.PromotionDecision{}, err
		}
		if evaluationRun.CandidatePromptID != evidence.CandidatePromptID {
			return sdk.PromotionDecision{}, fmt.Errorf("%w: evaluation candidate does not match promotion candidate", ErrInvalid)
		}
		if evaluationRun.Status != sdk.EvaluationCompleted {
			return sdk.PromotionDecision{}, fmt.Errorf("%w: evaluation run is not complete", ErrInvalid)
		}
		evidence.SampleCount = evaluationRun.CompletedCount
	}
	reasons := evaluatePromotion(policy, evidence)
	accepted := len(reasons) == 0
	decision := sdk.PromotionDecision{
		ID: ids.New("promotion"), TenantID: tenantID, DeploymentID: deploymentID,
		Accepted: accepted, Reasons: reasons, Evidence: evidence, Actor: actor, CreatedAt: service.now(),
	}
	if !accepted {
		if err := service.store.CreatePromotionDecision(ctx, decision); err != nil {
			return sdk.PromotionDecision{}, err
		}
		return decision, nil
	}
	expectedRevision := deployment.Revision
	previous := deployment.ActivePromptID
	deployment.Revision++
	deployment.ActivePromptID = evidence.CandidatePromptID
	deployment.UpdatedAt = service.now()
	deployment.History = append(deployment.History, sdk.DeploymentRevision{
		Revision: deployment.Revision, PromptID: deployment.ActivePromptID, PreviousID: previous,
		Reason: "promotion:" + decision.ID, Actor: actor, CreatedAt: deployment.UpdatedAt,
	})
	if err := service.store.CommitPromotion(ctx, decision, deployment, expectedRevision); err != nil {
		return sdk.PromotionDecision{}, err
	}
	return decision, nil
}

func (service *PromotionService) Rollback(ctx context.Context, tenantID, deploymentID, actor, reason string) (sdk.Deployment, error) {
	deployment, err := service.store.GetDeployment(ctx, tenantID, deploymentID)
	if err != nil {
		return sdk.Deployment{}, err
	}
	if len(deployment.History) < 2 {
		return sdk.Deployment{}, fmt.Errorf("%w: deployment has no prior prompt", ErrInvalid)
	}
	previous := deployment.History[len(deployment.History)-2].PromptID
	expectedRevision := deployment.Revision
	current := deployment.ActivePromptID
	deployment.Revision++
	deployment.ActivePromptID = previous
	deployment.UpdatedAt = service.now()
	deployment.History = append(deployment.History, sdk.DeploymentRevision{
		Revision: deployment.Revision, PromptID: previous, PreviousID: current,
		Reason: "rollback:" + reason, Actor: actor, CreatedAt: deployment.UpdatedAt,
	})
	if err := service.store.UpdateDeployment(ctx, deployment, expectedRevision); err != nil {
		return sdk.Deployment{}, err
	}
	return deployment, nil
}

func evaluatePromotion(policy sdk.PromotionPolicy, evidence sdk.PromotionEvidence) []string {
	reasons := make([]string, 0)
	if evidence.SampleCount < policy.MinSamples {
		reasons = append(reasons, fmt.Sprintf("sample count %d is below %d", evidence.SampleCount, policy.MinSamples))
	}
	if evidence.ObjectiveDelta < policy.MinObjectiveDelta {
		reasons = append(reasons, "objective metric gate failed")
	}
	if evidence.JudgeDelta < policy.MinJudgeDelta {
		reasons = append(reasons, "judge metric gate failed")
	}
	if evidence.JudgeCalibration < policy.MinJudgeCalibration {
		reasons = append(reasons, "judge calibration gate failed")
	}
	if evidence.SchemaSuccessRate < policy.MinSchemaSuccessRate {
		reasons = append(reasons, "schema success gate failed")
	}
	if evidence.CostIncreaseRatio > policy.MaxCostIncreaseRatio {
		reasons = append(reasons, "cost gate failed")
	}
	if evidence.LatencyIncreaseRatio > policy.MaxLatencyIncreaseRatio {
		reasons = append(reasons, "latency gate failed")
	}
	if policy.RequireManualApproval && !evidence.ManualApproval {
		reasons = append(reasons, "manual approval is required")
	}
	return reasons
}
