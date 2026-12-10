package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func (s *Server) registerPhase3AIRoutes() {
	s.apiMux.HandleFunc("GET /api/v1/ai/config", s.handleGetAIConfig)
	s.apiMux.HandleFunc("PUT /api/v1/ai/config", s.handleUpdateAIConfig)
	s.apiMux.HandleFunc("POST /api/v1/ai/generate-case", s.handleAIGenerateCase)
	s.apiMux.HandleFunc("POST /api/v1/test-runs/{id}/ai-analyze", s.handleAIAnalyzeTestRun)
	s.apiMux.HandleFunc("POST /api/v1/ai/diagnose-logs", s.handleAIDiagnoseLogs)
}

func isWorkspaceOrSystemAdminRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", string(protocol.RoleSuperAdmin), string(protocol.RoleWorkspaceAdmin):
		return true
	default:
		return false
	}
}

func (s *Server) handleGetAIConfig(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI service is not configured")
		return
	}
	cfg, err := s.ai.GetConfig(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load AI configuration")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateAIConfig(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	// In ModeServer, require admin role; in ModeLocal, allow any authenticated user.
	if s.auth.Mode() != auth.ModeLocal && !isWorkspaceOrSystemAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: administrator role required to modify AI gateway settings")
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI service is not configured")
		return
	}

	var req protocol.AIConfigUpdateRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	cfg, err := s.ai.UpdateConfig(r.Context(), principal.WorkspaceID, req)
	if err != nil {
		if errors.Is(err, ai.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update AI configuration")
		return
	}
	s.recordAudit(r, principal, "ai.config.update", "ai_config", principal.WorkspaceID, fmt.Sprintf("provider=%s model=%s", cfg.Provider, cfg.Model))
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleAIGenerateCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI service is not configured")
		return
	}

	var req protocol.AIGenerateCaseRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	resp, err := s.ai.GenerateTestCase(ctx, principal.WorkspaceID, req)
	if err != nil {
		s.writeAIServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAIAnalyzeTestRun(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI service is not configured")
		return
	}

	runID := strings.TrimSpace(r.PathValue("id"))
	if runID == "" {
		writeError(w, http.StatusBadRequest, "test run id is required")
		return
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	resp, err := s.ai.AnalyzeTestRun(ctx, principal.WorkspaceID, runID)
	if err != nil {
		s.writeAIServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAIDiagnoseLogs(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI service is not configured")
		return
	}

	var req protocol.AILogDiagnosisRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	resp, err := s.ai.DiagnoseLogs(ctx, principal.WorkspaceID, req)
	if err != nil {
		s.writeAIServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) writeAIServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ee.ErrApprovalRequired):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": err.Error(),
			"code":  "APPROVAL_REQUIRED",
		})
	case errors.Is(err, ai.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrNotFound), errors.Is(err, hub.ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ai.ErrRunStillRunning):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  "RUN_STILL_RUNNING",
		})
	case errors.Is(err, hub.ErrDeviceBusy):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  "DEVICE_BUSY",
		})
	case errors.Is(err, ee.ErrAIQuotaExceeded) || strings.Contains(strings.ToLower(err.Error()), "quota") || strings.Contains(strings.ToLower(err.Error()), "credit"):
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": err.Error(),
			"code":  "AI_QUOTA_EXCEEDED",
		})
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
