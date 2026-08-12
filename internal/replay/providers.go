package replay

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

type SnapshotProvider struct{}

func (SnapshotProvider) Generate(_ context.Context, request sdk.ReplayRequest) (sdk.ReplayResult, error) {
	return sdk.ReplayResult{Recommendation: request.Decision.Recommendation}, nil
}

type WebhookProvider struct {
	URL    string
	Token  string
	Client *http.Client
}

func NewWebhookProvider(url, token string) *WebhookProvider {
	return &WebhookProvider{URL: url, Token: token, Client: &http.Client{Timeout: 60 * time.Second}}
}

func (provider *WebhookProvider) Generate(ctx context.Context, request sdk.ReplayRequest) (sdk.ReplayResult, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return sdk.ReplayResult{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.URL, bytes.NewReader(body))
	if err != nil {
		return sdk.ReplayResult{}, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if provider.Token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+provider.Token)
	}
	response, err := provider.Client.Do(httpRequest)
	if err != nil {
		return sdk.ReplayResult{}, fmt.Errorf("replay webhook: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return sdk.ReplayResult{}, fmt.Errorf("replay webhook returned %d: %s", response.StatusCode, string(message))
	}
	var result sdk.ReplayResult
	decoder := json.NewDecoder(io.LimitReader(response.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return sdk.ReplayResult{}, fmt.Errorf("decode replay response: %w", err)
	}
	return result, nil
}
