package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"agentfeedback/internal/store"
	"agentfeedback/internal/workflow"
	"agentfeedback/pkg/sdk"
)

type Server struct {
	decisions *workflow.DecisionService
	outcomes  *workflow.OutcomeService
	judges    *workflow.JudgeService
	prompts   *workflow.PromotionService
	replays   *workflow.ReplayService
	store     store.Store
	logger    *slog.Logger
	mux       *http.ServeMux
}

func New(
	repository store.Store,
	decisions *workflow.DecisionService,
	outcomes *workflow.OutcomeService,
	judges *workflow.JudgeService,
	prompts *workflow.PromotionService,
	replays *workflow.ReplayService,
	logger *slog.Logger,
) *Server {
	server := &Server{
		store: repository, decisions: decisions, outcomes: outcomes, judges: judges, prompts: prompts, replays: replays,
		logger: logger, mux: http.NewServeMux(),
	}
	server.routes()
	return server
}

func (server *Server) Handler() http.Handler {
	return server.recoverer(server.requestLog(server.mux))
}

func (server *Server) routes() {
	server.mux.HandleFunc("GET /healthz", server.health)
	server.mux.HandleFunc("POST /v1/decisions", server.createDecision)
	server.mux.HandleFunc("GET /v1/decisions/{id}", server.getDecision)
	server.mux.HandleFunc("POST /v1/decisions/{id}/outcomes", server.appendOutcome)
	server.mux.HandleFunc("POST /v1/decisions/{id}/judge", server.judgeOnDemand)
	server.mux.HandleFunc("GET /v1/decisions/{id}/judge-results", server.listJudgeResults)
	server.mux.HandleFunc("POST /v1/judge-definitions", server.createJudgeDefinition)
	server.mux.HandleFunc("POST /v1/judge-policies", server.createJudgePolicy)
	server.mux.HandleFunc("POST /v1/judge-policies/{id}/run", server.runJudgePolicy)
	server.mux.HandleFunc("POST /v1/datasets/freeze", server.freezeDataset)
	server.mux.HandleFunc("GET /v1/datasets/{id}", server.getDataset)
	server.mux.HandleFunc("POST /v1/evaluations", server.startEvaluation)
	server.mux.HandleFunc("GET /v1/evaluations/{id}", server.getEvaluation)
	server.mux.HandleFunc("GET /v1/evaluations/{id}/samples", server.listEvaluationSamples)
	server.mux.HandleFunc("POST /v1/prompts", server.createPrompt)
	server.mux.HandleFunc("POST /v1/deployments", server.createDeployment)
	server.mux.HandleFunc("GET /v1/deployments/{id}", server.getDeployment)
	server.mux.HandleFunc("POST /v1/deployments/{id}/promote", server.promote)
	server.mux.HandleFunc("POST /v1/deployments/{id}/rollback", server.rollback)
}

func (server *Server) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (server *Server) createDecision(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var decision sdk.Decision
	if !decodeJSON(writer, request, &decision) {
		return
	}
	decision.TenantID = tenantID
	created, err := server.decisions.Record(request.Context(), decision)
	server.respond(writer, created, err, http.StatusCreated)
}

func (server *Server) getDecision(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	decision, err := server.decisions.Get(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, decision, err, http.StatusOK)
}

func (server *Server) appendOutcome(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var outcome sdk.Outcome
	if !decodeJSON(writer, request, &outcome) {
		return
	}
	created, err := server.outcomes.Append(request.Context(), tenantID, request.PathValue("id"), outcome)
	server.respond(writer, created, err, http.StatusCreated)
}

type onDemandRequest struct {
	JudgeDefinitionID string `json:"judge_definition_id"`
	Trial             int    `json:"trial"`
}

func (server *Server) judgeOnDemand(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var body onDemandRequest
	if !decodeJSON(writer, request, &body) {
		return
	}
	created, err := server.judges.ScheduleOnDemand(request.Context(), tenantID, request.PathValue("id"), body.JudgeDefinitionID, body.Trial)
	server.respond(writer, map[string]bool{"created": created}, err, http.StatusAccepted)
}

func (server *Server) listJudgeResults(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	results, err := server.store.ListJudgeResults(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, results, err, http.StatusOK)
}

func (server *Server) createJudgeDefinition(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var definition sdk.JudgeDefinition
	if !decodeJSON(writer, request, &definition) {
		return
	}
	definition.TenantID = tenantID
	created, err := server.judges.CreateDefinition(request.Context(), definition)
	server.respond(writer, created, err, http.StatusCreated)
}

func (server *Server) createJudgePolicy(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var policy sdk.JudgePolicy
	if !decodeJSON(writer, request, &policy) {
		return
	}
	policy.TenantID = tenantID
	created, err := server.judges.CreatePolicy(request.Context(), policy)
	server.respond(writer, created, err, http.StatusCreated)
}

func (server *Server) runJudgePolicy(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	created, err := server.judges.SchedulePolicy(request.Context(), tenantID, request.PathValue("id"), time.Now().UTC())
	server.respond(writer, map[string]int{"jobs_created": created}, err, http.StatusAccepted)
}

func (server *Server) freezeDataset(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var body workflow.FreezeDatasetRequest
	if !decodeJSON(writer, request, &body) {
		return
	}
	dataset, err := server.replays.Freeze(request.Context(), tenantID, body)
	server.respond(writer, dataset, err, http.StatusCreated)
}

func (server *Server) getDataset(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	dataset, err := server.store.GetDataset(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, dataset, err, http.StatusOK)
}

func (server *Server) startEvaluation(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var body workflow.StartEvaluationRequest
	if !decodeJSON(writer, request, &body) {
		return
	}
	run, err := server.replays.Start(request.Context(), tenantID, body)
	server.respond(writer, run, err, http.StatusAccepted)
}

func (server *Server) getEvaluation(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	run, err := server.store.GetEvaluationRun(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, run, err, http.StatusOK)
}

func (server *Server) listEvaluationSamples(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	samples, err := server.store.ListEvaluationSamples(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, samples, err, http.StatusOK)
}

func (server *Server) createPrompt(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var prompt sdk.PromptArtifact
	if !decodeJSON(writer, request, &prompt) {
		return
	}
	prompt.TenantID = tenantID
	created, err := server.prompts.CreatePrompt(request.Context(), prompt)
	server.respond(writer, created, err, http.StatusCreated)
}

func (server *Server) createDeployment(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var deployment sdk.Deployment
	if !decodeJSON(writer, request, &deployment) {
		return
	}
	deployment.TenantID = tenantID
	created, err := server.prompts.CreateDeployment(request.Context(), deployment, actor(request))
	server.respond(writer, created, err, http.StatusCreated)
}

func (server *Server) getDeployment(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	deployment, err := server.store.GetDeployment(request.Context(), tenantID, request.PathValue("id"))
	server.respond(writer, deployment, err, http.StatusOK)
}

type promotionRequest struct {
	Policy   sdk.PromotionPolicy   `json:"policy"`
	Evidence sdk.PromotionEvidence `json:"evidence"`
}

func (server *Server) promote(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var body promotionRequest
	if !decodeJSON(writer, request, &body) {
		return
	}
	decision, err := server.prompts.Promote(request.Context(), tenantID, request.PathValue("id"), actor(request), body.Policy, body.Evidence)
	server.respond(writer, decision, err, http.StatusOK)
}

type rollbackRequest struct {
	Reason string `json:"reason"`
}

func (server *Server) rollback(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := requireTenant(writer, request)
	if !ok {
		return
	}
	var body rollbackRequest
	if !decodeJSON(writer, request, &body) {
		return
	}
	deployment, err := server.prompts.Rollback(request.Context(), tenantID, request.PathValue("id"), actor(request), body.Reason)
	server.respond(writer, deployment, err, http.StatusOK)
}

func (server *Server) respond(writer http.ResponseWriter, value any, err error, successStatus int) {
	if err == nil {
		writeJSON(writer, successStatus, value)
		return
	}
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, store.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, store.ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, workflow.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	}
	if status == http.StatusInternalServerError {
		server.logger.Error("request failed", "error", err)
	}
	writeJSON(writer, status, map[string]string{"code": code, "message": err.Error()})
}

func requireTenant(writer http.ResponseWriter, request *http.Request) (string, bool) {
	tenantID := strings.TrimSpace(request.Header.Get("X-Tenant-ID"))
	if tenantID == "" {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"code": "tenant_required", "message": "X-Tenant-ID header is required"})
		return "", false
	}
	return tenantID, true
}

func actor(request *http.Request) string {
	value := strings.TrimSpace(request.Header.Get("X-Actor-ID"))
	if value == "" {
		return "api"
	}
	return value
}

func decodeJSON(writer http.ResponseWriter, request *http.Request, target any) bool {
	defer request.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(request.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"code": "invalid_json", "message": err.Error()})
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"code": "invalid_json", "message": "request must contain one JSON value"})
		return false
	}
	return true
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func (server *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				server.logger.Error("panic", "value", recovered)
				writeJSON(writer, http.StatusInternalServerError, map[string]string{"code": "internal_error", "message": "internal server error"})
			}
		}()
		next.ServeHTTP(writer, request)
	})
}

func (server *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := time.Now()
		next.ServeHTTP(writer, request)
		server.logger.Info("http request", "method", request.Method, "path", request.URL.Path, "duration", time.Since(started))
	})
}
