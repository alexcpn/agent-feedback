package judges

import (
	"context"
	"fmt"
	"strings"

	"agentfeedback/pkg/sdk"
)

type RuleJudge struct{}

func (RuleJudge) Evaluate(_ context.Context, request sdk.JudgeRequest) (sdk.JudgeResult, error) {
	recommendation := request.Decision.Recommendation
	evidence := make(map[string]struct{}, len(request.Decision.Evidence.Items))
	for _, item := range request.Decision.Evidence.Items {
		evidence[item.ID] = struct{}{}
	}
	unsupported := make([]string, 0)
	groundedClaims := 0
	for _, claim := range recommendation.Claims {
		grounded := len(claim.EvidenceIDs) > 0
		for _, evidenceID := range claim.EvidenceIDs {
			if _, exists := evidence[evidenceID]; !exists {
				grounded = false
			}
		}
		if grounded {
			groundedClaims++
		} else {
			unsupported = append(unsupported, claim.ID)
		}
	}
	grounding := 1.0
	if len(recommendation.Claims) > 0 {
		grounding = float64(groundedClaims) / float64(len(recommendation.Claims))
	}
	uncertainty := 0.4
	if recommendation.Abstained || len(recommendation.Limitations) > 0 {
		uncertainty += 0.3
	}
	if len(recommendation.InvalidationConditions) > 0 {
		uncertainty += 0.3
	}
	consistency := 1.0
	if !recommendation.Abstained && (recommendation.Action == "" || recommendation.Summary == "") {
		consistency = 0
	}
	if recommendation.Confidence > 0.8 && len(recommendation.CounterEvidence) == 0 {
		consistency -= 0.2
	}
	overall := 0.5*grounding + 0.3*consistency + 0.2*uncertainty
	verdict := "pass"
	if overall < 0.65 {
		verdict = "fail"
	}
	critique := "Recommendation is structured and evidence-linked."
	if len(unsupported) > 0 {
		critique = fmt.Sprintf("Unsupported claims: %s.", strings.Join(unsupported, ", "))
	}
	return sdk.JudgeResult{
		OverallScore: overall,
		Verdict:      verdict,
		Criteria: map[string]sdk.CriterionResult{
			"evidence_grounding":         {Score: grounding, Reason: "Share of claims linked to retained evidence."},
			"recommendation_consistency": {Score: consistency, Reason: "Recommendation structure and confidence checks."},
			"uncertainty_quality":        {Score: uncertainty, Reason: "Presence of limitations, abstention, and invalidation conditions."},
		},
		UnsupportedClaims: unsupported,
		Critique:          critique,
		JudgeConfidence:   0.6,
	}, nil
}
