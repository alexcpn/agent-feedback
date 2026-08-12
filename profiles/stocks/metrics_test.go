package stocks

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"agentfeedback/pkg/sdk"
)

func TestExcessReturnAndForecastMetrics(t *testing.T) {
	value, _ := json.Marshal(MarketOutcome{ReferencePrice: 100, ClosePrice: 104, BenchmarkReference: 200, BenchmarkClose: 202})
	labels, err := (ExcessReturnLabeler{}).Label(context.Background(), sdk.Decision{}, sdk.Outcome{Value: value})
	if err != nil {
		t.Fatal(err)
	}
	probability := 0.8
	sample := sdk.EvaluatedSample{Decision: sdk.Decision{Recommendation: sdk.Recommendation{Direction: "positive", Probability: &probability}}, Labels: labels}
	brier, err := (BrierScore{}).Evaluate(context.Background(), []sdk.EvaluatedSample{sample})
	if err != nil || math.Abs(brier.Value-0.04) > 1e-9 {
		t.Fatalf("unexpected brier score %+v err=%v", brier, err)
	}
	accuracy, err := (DirectionalAccuracy{}).Evaluate(context.Background(), []sdk.EvaluatedSample{sample})
	if err != nil || accuracy.Value != 1 {
		t.Fatalf("unexpected accuracy %+v err=%v", accuracy, err)
	}
}
