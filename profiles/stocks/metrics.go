package stocks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"agentfeedback/pkg/sdk"
)

type MarketOutcome struct {
	ReferencePrice     float64 `json:"reference_price"`
	ClosePrice         float64 `json:"close_price"`
	BenchmarkReference float64 `json:"benchmark_reference"`
	BenchmarkClose     float64 `json:"benchmark_close"`
}

type ReturnLabel struct {
	AssetReturn  float64 `json:"asset_return"`
	MarketReturn float64 `json:"market_return"`
	ExcessReturn float64 `json:"excess_return"`
	Positive     bool    `json:"positive"`
}

type ExcessReturnLabeler struct{}

func (ExcessReturnLabeler) Label(_ context.Context, _ sdk.Decision, outcome sdk.Outcome) ([]sdk.Label, error) {
	var marketOutcome MarketOutcome
	if err := json.Unmarshal(outcome.Value, &marketOutcome); err != nil {
		return nil, fmt.Errorf("decode market outcome: %w", err)
	}
	if marketOutcome.ReferencePrice <= 0 || marketOutcome.ClosePrice <= 0 || marketOutcome.BenchmarkReference <= 0 || marketOutcome.BenchmarkClose <= 0 {
		return nil, fmt.Errorf("prices must be positive")
	}
	assetReturn := marketOutcome.ClosePrice/marketOutcome.ReferencePrice - 1
	marketReturn := marketOutcome.BenchmarkClose/marketOutcome.BenchmarkReference - 1
	label := ReturnLabel{
		AssetReturn: assetReturn, MarketReturn: marketReturn,
		ExcessReturn: assetReturn - marketReturn,
	}
	label.Positive = label.ExcessReturn > 0
	value, err := json.Marshal(label)
	if err != nil {
		return nil, err
	}
	return []sdk.Label{{Name: "excess_return", Value: value}}, nil
}

type BrierScore struct{}

func (BrierScore) Name() string { return "brier_score" }

func (BrierScore) Evaluate(_ context.Context, samples []sdk.EvaluatedSample) (sdk.MetricResult, error) {
	total := 0.0
	count := 0
	for _, sample := range samples {
		if sample.Decision.Recommendation.Abstained || sample.Decision.Recommendation.Probability == nil {
			continue
		}
		label, ok, err := returnLabel(sample.Labels)
		if err != nil {
			return sdk.MetricResult{}, err
		}
		if !ok {
			continue
		}
		actual := 0.0
		if label.Positive {
			actual = 1
		}
		difference := *sample.Decision.Recommendation.Probability - actual
		total += difference * difference
		count++
	}
	if count == 0 {
		return sdk.MetricResult{}, fmt.Errorf("no eligible samples")
	}
	return sdk.MetricResult{Name: "brier_score", Value: total / float64(count), SampleCount: count}, nil
}

type DirectionalAccuracy struct{}

func (DirectionalAccuracy) Name() string { return "directional_accuracy" }

func (DirectionalAccuracy) Evaluate(_ context.Context, samples []sdk.EvaluatedSample) (sdk.MetricResult, error) {
	correct := 0
	count := 0
	for _, sample := range samples {
		if sample.Decision.Recommendation.Abstained {
			continue
		}
		label, ok, err := returnLabel(sample.Labels)
		if err != nil {
			return sdk.MetricResult{}, err
		}
		if !ok {
			continue
		}
		predictedPositive := sample.Decision.Recommendation.Direction == "positive"
		if predictedPositive == label.Positive {
			correct++
		}
		count++
	}
	if count == 0 {
		return sdk.MetricResult{}, fmt.Errorf("no eligible samples")
	}
	return sdk.MetricResult{Name: "directional_accuracy", Value: float64(correct) / float64(count), SampleCount: count}, nil
}

func returnLabel(labels []sdk.Label) (ReturnLabel, bool, error) {
	for _, label := range labels {
		if label.Name != "excess_return" {
			continue
		}
		var result ReturnLabel
		if err := json.Unmarshal(label.Value, &result); err != nil {
			return ReturnLabel{}, false, err
		}
		if math.IsNaN(result.ExcessReturn) || math.IsInf(result.ExcessReturn, 0) {
			return ReturnLabel{}, false, fmt.Errorf("invalid excess return")
		}
		return result, true, nil
	}
	return ReturnLabel{}, false, nil
}
