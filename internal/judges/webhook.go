package judges

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"agentfeedback/pkg/sdk"
)

type WebhookJudge struct {
	URL    string
	Token  string
	Client *http.Client
}

func NewWebhookJudge(url, token string) *WebhookJudge {
	return &WebhookJudge{URL: url, Token: token, Client: &http.Client{Timeout: 45 * time.Second}}
}

func (judge *WebhookJudge) Evaluate(ctx context.Context, request sdk.JudgeRequest) (sdk.JudgeResult, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return sdk.JudgeResult{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, judge.URL, bytes.NewReader(body))
	if err != nil {
		return sdk.JudgeResult{}, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if judge.Token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+judge.Token)
	}
	response, err := judge.Client.Do(httpRequest)
	if err != nil {
		return sdk.JudgeResult{}, fmt.Errorf("judge webhook: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return sdk.JudgeResult{}, fmt.Errorf("judge webhook returned %d: %s", response.StatusCode, string(message))
	}
	var result sdk.JudgeResult
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return sdk.JudgeResult{}, fmt.Errorf("decode judge response: %w", err)
	}
	return result, nil
}
