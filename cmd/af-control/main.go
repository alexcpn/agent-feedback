package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"agentfeedback/internal/httpapi"
	"agentfeedback/internal/ids"
	"agentfeedback/internal/judges"
	"agentfeedback/internal/replay"
	"agentfeedback/internal/store"
	"agentfeedback/internal/workflow"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	repository, closeStore := openStore(context.Background(), logger)
	defer closeStore()
	now := workflow.UTCNow

	registry := workflow.NewJudgeRegistry()
	registry.Register("rule", judges.RuleJudge{})
	if endpoint := os.Getenv("AF_JUDGE_WEBHOOK_URL"); endpoint != "" {
		registry.Register("webhook", judges.NewWebhookJudge(endpoint, os.Getenv("AF_JUDGE_WEBHOOK_TOKEN")))
	}

	decisionService := workflow.NewDecisionService(repository, now)
	outcomeService := workflow.NewOutcomeService(repository, now)
	judgeService := workflow.NewJudgeService(repository, now)
	promotionService := workflow.NewPromotionService(repository, now)
	replayService := workflow.NewReplayService(repository, now)
	judgeWorker := workflow.NewJudgeWorker(repository, registry, ids.New("worker"), now)
	replayRegistry := workflow.NewReplayRegistry()
	replayRegistry.Register("snapshot", replay.SnapshotProvider{})
	if endpoint := os.Getenv("AF_REPLAY_WEBHOOK_URL"); endpoint != "" {
		replayRegistry.Register("webhook", replay.NewWebhookProvider(endpoint, os.Getenv("AF_REPLAY_WEBHOOK_TOKEN")))
	}
	replayWorker := workflow.NewReplayWorker(repository, replayRegistry, ids.New("worker"), now)

	api := httpapi.New(repository, decisionService, outcomeService, judgeService, promotionService, replayService, logger)
	server := &http.Server{
		Addr:              envOr("AF_HTTP_ADDR", ":8080"),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go runJudgeWorker(ctx, judgeWorker, logger)
	go runReplayWorker(ctx, replayWorker, logger)
	go runJudgeScheduler(ctx, judgeService, logger)
	go func() {
		logger.Info("control API listening", "address", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("http shutdown failed", "error", err)
	}
}

func runReplayWorker(ctx context.Context, worker *workflow.ReplayWorker, logger *slog.Logger) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for {
				processed, err := worker.RunOne(ctx)
				if err != nil {
					logger.Warn("replay job failed", "error", err)
				}
				if !processed || err != nil {
					break
				}
			}
		}
	}
}

func runJudgeScheduler(ctx context.Context, service *workflow.JudgeService, logger *slog.Logger) {
	interval := 30 * time.Second
	if configured := os.Getenv("AF_SCHEDULER_INTERVAL"); configured != "" {
		parsed, err := time.ParseDuration(configured)
		if err != nil || parsed <= 0 {
			logger.Error("invalid AF_SCHEDULER_INTERVAL", "value", configured)
			return
		}
		interval = parsed
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case at := <-ticker.C:
			created, err := service.ScheduleActive(ctx, at.UTC())
			if err != nil {
				logger.Warn("judge scheduling failed", "error", err)
			} else if created > 0 {
				logger.Info("judge jobs scheduled", "count", created)
			}
		}
	}
}

func openStore(ctx context.Context, logger *slog.Logger) (store.Store, func()) {
	databaseURL := os.Getenv("AF_DATABASE_URL")
	if databaseURL == "" {
		logger.Warn("using in-memory store; state will not survive restart")
		return store.NewMemory(), func() {}
	}
	postgres, err := store.NewPostgres(ctx, databaseURL)
	if err != nil {
		logger.Error("connect to postgres", "error", err)
		os.Exit(1)
	}
	if os.Getenv("AF_AUTO_MIGRATE") == "true" {
		if err := postgres.Migrate(ctx); err != nil {
			logger.Error("migrate postgres", "error", err)
			postgres.Close()
			os.Exit(1)
		}
	}
	return postgres, postgres.Close
}

func runJudgeWorker(ctx context.Context, worker *workflow.JudgeWorker, logger *slog.Logger) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for {
				processed, err := worker.RunOne(ctx)
				if err != nil {
					logger.Warn("judge job failed", "error", err)
				}
				if !processed || err != nil {
					break
				}
			}
		}
	}
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
