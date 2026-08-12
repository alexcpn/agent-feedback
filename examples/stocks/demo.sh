#!/bin/sh
set -eu

AF_URL="${AF_URL:-http://localhost:8080}"
TENANT="${AF_TENANT:-demo}"

curl --connect-timeout 3 --max-time 15 -fsS -X POST "$AF_URL/v1/judge-definitions" \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: $TENANT" \
  -d '{
    "id": "stock-judge-v1",
    "name": "stock-recommendation-quality",
    "version": "v1",
    "provider": "rule",
    "model": "deterministic-rule-v1",
    "prompt_version": "judge-prompt-v1",
    "rubric_version": "stock-rubric-v1",
    "instructions": "Evaluate grounding, recommendation consistency, and uncertainty.",
    "criteria": [
      {"name": "evidence_grounding", "description": "Material claims cite retained evidence.", "weight": 0.5},
      {"name": "recommendation_consistency", "description": "The recommendation follows from the evidence.", "weight": 0.3},
      {"name": "uncertainty_quality", "description": "Uncertainty and invalidation conditions are explicit.", "weight": 0.2}
    ],
    "include_outcome": false,
    "min_calibration_agreement": 0.8
  }'

curl --connect-timeout 3 --max-time 15 -fsS -X POST "$AF_URL/v1/decisions" \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: $TENANT" \
  -d '{
    "id": "aapl-demo-decision",
    "pipeline_id": "stock-news",
    "pipeline_version": "pipeline-v1",
    "run_id": "morning-demo",
    "subject_id": "AAPL",
    "decision_type": "stock-recommendation",
    "outcome_horizon": "market-close",
    "recommendation": {
      "action": "watch",
      "summary": "Raised guidance creates positive same-day price pressure, with macro volatility as a counterweight.",
      "direction": "positive",
      "probability": 0.68,
      "confidence": 0.7,
      "claims": [{"id": "claim-1", "text": "The company raised guidance.", "evidence_ids": ["news-1"]}],
      "counter_evidence": ["The broad market remains volatile."],
      "invalidation_conditions": ["The guidance update is withdrawn or corrected."],
      "limitations": ["This is a same-day analytical forecast, not investment advice."],
      "abstained": false
    },
    "evidence": {
      "id": "aapl-demo-evidence",
      "items": [{
        "id": "news-1",
        "source_type": "news",
        "source_uri": "https://example.test/aapl-guidance",
        "content": {"headline": "Company raises guidance", "summary": "Management increased its revenue outlook."}
      }]
    },
    "prompt_versions": {"signal": "signal-prompt-v1"},
    "model_config_id": "model-config-v1",
    "tool_config_ids": ["search-mcp-v1"],
    "output_schema_id": "stock-signal-v1",
    "evaluation_policy_id": "stock-daily-v1"
  }'

curl --connect-timeout 3 --max-time 15 -fsS -X POST "$AF_URL/v1/judge-policies" \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: $TENANT" \
  -d '{
    "id": "stock-daily-v1",
    "name": "daily-stock-sample",
    "judge_definition_id": "stock-judge-v1",
    "decision_type": "stock-recommendation",
    "mode": "periodic_sample",
    "interval": "24h",
    "lookback": "24h",
    "sample_rate": 1,
    "max_samples": 100,
    "enabled": true
  }'

curl --connect-timeout 3 --max-time 15 -fsS -X POST "$AF_URL/v1/judge-policies/stock-daily-v1/run" \
  -H "X-Tenant-ID: $TENANT"

sleep 1

curl --connect-timeout 3 --max-time 15 -fsS "$AF_URL/v1/decisions/aapl-demo-decision/judge-results" \
  -H "X-Tenant-ID: $TENANT"

printf '\n'
