package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"agentfeedback/internal/judges"
	"agentfeedback/internal/store"
	"agentfeedback/pkg/sdk"
)

var fixedTime = time.Date(2026, 8, 12, 3, 30, 0, 0, time.UTC)

func fixedClock() time.Time { return fixedTime }

func validDecision(id string) sdk.Decision {
	probability := 0.7
	published := fixedTime.Add(-time.Hour)
	return sdk.Decision{
		ID: id, TenantID: "tenant-a", PipelineID: "stock-news", PipelineVersion: "pipeline-v1",
		RunID: "run-1", SubjectID: id, DecisionType: "stock-recommendation",
		DecisionTime: fixedTime, InformationCutoff: fixedTime.Add(-time.Minute), OutcomeHorizon: "market-close",
		Recommendation: sdk.Recommendation{
			Action: "watch", Summary: "Evidence indicates positive pressure.", Direction: "positive",
			Probability: &probability, Confidence: 0.7,
			Claims:                 []sdk.Claim{{ID: "claim-1", Text: "Company raised guidance.", EvidenceIDs: []string{"ev-1"}}},
			CounterEvidence:        []string{"Broad market volatility remains high."},
			InvalidationConditions: []string{"Guidance is withdrawn."},
			Limitations:            []string{"Same-day forecast only."},
		},
		Evidence: sdk.EvidenceManifest{ID: "manifest-" + id, Items: []sdk.EvidenceItem{{
			ID: "ev-1", SourceType: "news", SourceURI: "https://example.test/article", PublishedAt: &published,
			RetrievedAt: fixedTime.Add(-2 * time.Minute), Content: json.RawMessage(`{"headline":"Guidance raised"}`),
		}}},
		PromptVersions: map[string]string{"signal": "prompt-v1"}, ModelConfigID: "model-v1", OutputSchemaID: "signal-v1",
	}
}

func TestDecisionRecordIsHashedAndRejectsFutureEvidence(t *testing.T) {
	repository := store.NewMemory()
	service := NewDecisionService(repository, fixedClock)
	created, err := service.Record(context.Background(), validDecision("dec-1"))
	if err != nil {
		t.Fatalf("record decision: %v", err)
	}
	if created.ContentHash == "" || created.Evidence.ContentHash == "" || created.Evidence.Items[0].ContentHash == "" {
		t.Fatal("expected decision and evidence hashes")
	}

	invalid := validDecision("dec-2")
	future := invalid.InformationCutoff.Add(time.Minute)
	invalid.Evidence.Items[0].PublishedAt = &future
	if _, err := service.Record(context.Background(), invalid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid future evidence, got %v", err)
	}
}

func TestPeriodicJudgeSchedulingIsReproducibleAndIdempotent(t *testing.T) {
	ctx := context.Background()
	repository := store.NewMemory()
	decisions := NewDecisionService(repository, fixedClock)
	judgesService := NewJudgeService(repository, fixedClock)

	for index := 0; index < 40; index++ {
		if _, err := decisions.Record(ctx, validDecision(fmt.Sprintf("dec-%02d", index))); err != nil {
			t.Fatalf("record decision: %v", err)
		}
	}
	definition, err := judgesService.CreateDefinition(ctx, sdk.JudgeDefinition{
		ID: "judge-1", TenantID: "tenant-a", Name: "stock-quality", Version: "v1", Provider: "rule", Model: "rule-v1",
		PromptVersion: "judge-prompt-v1", RubricVersion: "rubric-v1",
		Criteria: []sdk.JudgeCriterion{{Name: "grounding", Description: "Claims are grounded.", Weight: 1}},
	})
	if err != nil {
		t.Fatalf("create definition: %v", err)
	}
	policy, err := judgesService.CreatePolicy(ctx, sdk.JudgePolicy{
		ID: "policy-1", TenantID: "tenant-a", Name: "daily-sample", JudgeDefinitionID: definition.ID,
		DecisionType: "stock-recommendation", Mode: sdk.JudgePeriodicSample, Interval: sdk.Duration(24 * time.Hour),
		Lookback: sdk.Duration(24 * time.Hour), SampleRate: 0.5, MaxSamples: 20, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create policy: %v", err)
	}
	created, err := judgesService.SchedulePolicy(ctx, "tenant-a", policy.ID, fixedTime)
	if err != nil {
		t.Fatalf("schedule policy: %v", err)
	}
	if created == 0 || created > 20 {
		t.Fatalf("unexpected sample size %d", created)
	}
	again, err := judgesService.SchedulePolicy(ctx, "tenant-a", policy.ID, fixedTime)
	if err != nil {
		t.Fatalf("reschedule policy: %v", err)
	}
	if again != 0 {
		t.Fatalf("expected idempotent reschedule, created %d", again)
	}

	registry := NewJudgeRegistry()
	registry.Register("rule", judges.RuleJudge{})
	worker := NewJudgeWorker(repository, registry, "worker-a", fixedClock)
	processed := 0
	for {
		ok, runErr := worker.RunOne(ctx)
		if runErr != nil {
			t.Fatalf("run judge: %v", runErr)
		}
		if !ok {
			break
		}
		processed++
	}
	if processed != created {
		t.Fatalf("processed %d jobs, expected %d", processed, created)
	}
	results, err := repository.ListJudgeResults(ctx, "tenant-a", "")
	if err != nil || len(results) != created {
		t.Fatalf("got %d results, expected %d: %v", len(results), created, err)
	}
}

type countingJudge struct{ calls int }

func (judge *countingJudge) Evaluate(_ context.Context, _ sdk.JudgeRequest) (sdk.JudgeResult, error) {
	judge.calls++
	return sdk.JudgeResult{OverallScore: 0.8, Verdict: "pass", JudgeConfidence: 0.8}, nil
}

func TestJudgeRedeliveryDoesNotInvokeProviderTwice(t *testing.T) {
	ctx := context.Background()
	repository := store.NewMemory()
	decisionService := NewDecisionService(repository, fixedClock)
	judgeService := NewJudgeService(repository, fixedClock)
	decision, _ := decisionService.Record(ctx, validDecision("dec-redelivery"))
	definition, _ := judgeService.CreateDefinition(ctx, sdk.JudgeDefinition{
		ID: "judge-count", TenantID: "tenant-a", Name: "count", Version: "v1", Provider: "count", Model: "count-v1",
		PromptVersion: "p1", RubricVersion: "r1", Criteria: []sdk.JudgeCriterion{{Name: "quality", Description: "Quality", Weight: 1}},
	})
	registry := NewJudgeRegistry()
	counter := &countingJudge{}
	registry.Register("count", counter)
	worker := NewJudgeWorker(repository, registry, "worker", fixedClock)
	payload := JudgeJobPayload{DecisionID: decision.ID, JudgeDefinitionID: definition.ID, EvaluationWindow: "window-1", TriggerReason: "test", Trial: 1}
	encoded, _ := json.Marshal(payload)
	first := sdk.Job{ID: "job-1", TenantID: "tenant-a", Kind: JudgeJobKind, IdempotencyKey: "key-1", Payload: encoded, Status: sdk.JobPending, AvailableAt: fixedTime, MaxAttempts: 3, CreatedAt: fixedTime, UpdatedAt: fixedTime}
	second := first
	second.ID, second.IdempotencyKey = "job-2", "key-2"
	_, _ = repository.Enqueue(ctx, first)
	_, _ = repository.Enqueue(ctx, second)
	if ok, err := worker.RunOne(ctx); !ok || err != nil {
		t.Fatalf("first run: ok=%v err=%v", ok, err)
	}
	if ok, err := worker.RunOne(ctx); !ok || err != nil {
		t.Fatalf("second run: ok=%v err=%v", ok, err)
	}
	if counter.calls != 1 {
		t.Fatalf("judge called %d times", counter.calls)
	}
}

func TestPromotionRequiresCalibrationAndSupportsRollback(t *testing.T) {
	ctx := context.Background()
	repository := store.NewMemory()
	service := NewPromotionService(repository, fixedClock)
	champion, _ := service.CreatePrompt(ctx, sdk.PromptArtifact{ID: "prompt-1", TenantID: "tenant-a", Name: "signal", Version: "v1", Content: "old", OutputSchemaID: "signal-v1"})
	candidate, _ := service.CreatePrompt(ctx, sdk.PromptArtifact{ID: "prompt-2", TenantID: "tenant-a", Name: "signal", Version: "v2", Content: "new", OutputSchemaID: "signal-v1", ParentIDs: []string{champion.ID}})
	deployment, err := service.CreateDeployment(ctx, sdk.Deployment{ID: "deploy-1", TenantID: "tenant-a", Name: "stock-signal", ActivePromptID: champion.ID}, "tester")
	if err != nil {
		t.Fatalf("create deployment: %v", err)
	}
	if err := repository.CreateEvaluationRun(ctx, sdk.EvaluationRun{ID: "eval-promotion", TenantID: "tenant-a", CandidatePromptID: candidate.ID, Status: sdk.EvaluationCompleted, SampleCount: 200, CompletedCount: 200, CreatedAt: fixedTime, UpdatedAt: fixedTime}); err != nil {
		t.Fatal(err)
	}
	policy := sdk.PromotionPolicy{MinSamples: 100, MinObjectiveDelta: 0, MinJudgeDelta: 0, MinJudgeCalibration: 0.8, MinSchemaSuccessRate: 0.99, MaxCostIncreaseRatio: 0.1, MaxLatencyIncreaseRatio: 0.1, RequireManualApproval: true}
	evidence := sdk.PromotionEvidence{CandidatePromptID: candidate.ID, EvaluationRunID: "eval-promotion", SampleCount: 999, ObjectiveDelta: 0.01, JudgeDelta: 0.02, JudgeCalibration: 0.7, SchemaSuccessRate: 1, ManualApproval: true}
	rejected, err := service.Promote(ctx, "tenant-a", deployment.ID, "tester", policy, evidence)
	if err != nil || rejected.Accepted {
		t.Fatalf("expected rejected promotion: %+v err=%v", rejected, err)
	}
	current, _ := repository.GetDeployment(ctx, "tenant-a", deployment.ID)
	if current.ActivePromptID != champion.ID {
		t.Fatal("rejected candidate became active")
	}
	evidence.JudgeCalibration = 0.9
	accepted, err := service.Promote(ctx, "tenant-a", deployment.ID, "tester", policy, evidence)
	if err != nil || !accepted.Accepted {
		t.Fatalf("expected accepted promotion: %+v err=%v", accepted, err)
	}
	current, _ = repository.GetDeployment(ctx, "tenant-a", deployment.ID)
	if current.ActivePromptID != candidate.ID || current.Revision != 2 {
		t.Fatalf("candidate not active: %+v", current)
	}
	rolledBack, err := service.Rollback(ctx, "tenant-a", deployment.ID, "tester", "regression")
	if err != nil || rolledBack.ActivePromptID != champion.ID || rolledBack.Revision != 3 {
		t.Fatalf("rollback failed: %+v err=%v", rolledBack, err)
	}
}

func TestFrozenDatasetReplayUsesPinnedDecision(t *testing.T) {
	ctx := context.Background()
	repository := store.NewMemory()
	decisionService := NewDecisionService(repository, fixedClock)
	promotionService := NewPromotionService(repository, fixedClock)
	replayService := NewReplayService(repository, fixedClock)
	decision, err := decisionService.Record(ctx, validDecision("dec-replay"))
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := promotionService.CreatePrompt(ctx, sdk.PromptArtifact{ID: "candidate", TenantID: "tenant-a", Name: "signal", Version: "v2", Content: "candidate prompt", OutputSchemaID: "signal-v1"})
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := replayService.Freeze(ctx, "tenant-a", FreezeDatasetRequest{ID: "dataset-1", Name: "daily", DecisionType: decision.DecisionType, From: fixedTime.Add(-time.Hour), To: fixedTime.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(dataset.Samples) != 1 || dataset.Samples[0].ContentHash != decision.ContentHash {
		t.Fatalf("dataset did not pin decision: %+v", dataset)
	}
	run, err := replayService.Start(ctx, "tenant-a", StartEvaluationRequest{ID: "eval-1", DatasetID: dataset.ID, CandidatePromptID: prompt.ID, Provider: "snapshot", Model: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	registry := NewReplayRegistry()
	registry.Register("snapshot", snapshotReplayProvider{})
	worker := NewReplayWorker(repository, registry, "worker", fixedClock)
	processed, err := worker.RunOne(ctx)
	if err != nil || !processed {
		t.Fatalf("replay failed: processed=%v err=%v", processed, err)
	}
	completed, _ := repository.GetEvaluationRun(ctx, "tenant-a", run.ID)
	if completed.Status != sdk.EvaluationCompleted || completed.CompletedCount != 1 {
		t.Fatalf("evaluation not completed: %+v", completed)
	}
	samples, _ := repository.ListEvaluationSamples(ctx, "tenant-a", run.ID)
	if len(samples) != 1 || samples[0].SourceContentHash != decision.ContentHash {
		t.Fatalf("unexpected replay samples: %+v", samples)
	}
}

type snapshotReplayProvider struct{}

func (snapshotReplayProvider) Generate(_ context.Context, request sdk.ReplayRequest) (sdk.ReplayResult, error) {
	return sdk.ReplayResult{Recommendation: request.Decision.Recommendation}, nil
}
