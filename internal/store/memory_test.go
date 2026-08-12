package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"agentfeedback/pkg/sdk"
)

func TestStaleWorkerCannotCompleteReLeasedJob(t *testing.T) {
	ctx := context.Background()
	repository := NewMemory()
	now := time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC)
	job := sdk.Job{ID: "job-1", TenantID: "tenant", Kind: "judge", IdempotencyKey: "key", Payload: json.RawMessage(`{}`), Status: sdk.JobPending, AvailableAt: now, MaxAttempts: 3, CreatedAt: now, UpdatedAt: now}
	if _, err := repository.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Lease(ctx, "judge", "worker-a", now, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Lease(ctx, "judge", "worker-b", now.Add(2*time.Second), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := repository.Complete(ctx, "tenant", "job-1", "worker-a", now.Add(2*time.Second)); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected stale lease conflict, got %v", err)
	}
	if err := repository.Complete(ctx, "tenant", "job-1", "worker-b", now.Add(2*time.Second)); err != nil {
		t.Fatalf("current worker could not complete: %v", err)
	}
}
