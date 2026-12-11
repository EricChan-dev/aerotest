package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/apps/server/internal/webrtcbridge"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func (s *Server) registerPhase3EEAndWebRTCRoutes() {
	// Multi-Tenant Workspaces & Fine-Grained RBAC Members
	s.apiMux.HandleFunc("GET /api/v1/ee/workspaces", s.handleEEListWorkspaces)
	s.apiMux.HandleFunc("POST /api/v1/ee/workspaces", s.handleEECreateWorkspace)
	s.apiMux.HandleFunc("PATCH /api/v1/workspaces/{id}/preferences", s.handleUpdateWorkspacePreferences)
	s.apiMux.HandleFunc("PATCH /api/v1/ee/workspaces/{id}/preferences", s.handleUpdateWorkspacePreferences)
	s.apiMux.HandleFunc("GET /api/v1/ee/workspaces/{id}/members", s.handleEEListWorkspaceMembers)
	s.apiMux.HandleFunc("POST /api/v1/ee/workspaces/{id}/members", s.handleEEUpsertWorkspaceMember)
	s.apiMux.HandleFunc("DELETE /api/v1/ee/workspaces/{id}/members/{userId}", s.handleEEDeleteWorkspaceMember)

	// Enterprise SSO (OIDC / LDAP)
	s.apiMux.HandleFunc("GET /api/v1/ee/sso/config", s.handleEEGetSSOConfig)
	s.apiMux.HandleFunc("PUT /api/v1/ee/sso/config", s.handleEEUpdateSSOConfig)
	s.apiMux.HandleFunc("POST /api/v1/ee/sso/login", s.handleEESSOLogin)

	// Device Borrowing Approval Workflow
	s.apiMux.HandleFunc("GET /api/v1/ee/approvals", s.handleEEListApprovals)
	s.apiMux.HandleFunc("POST /api/v1/ee/approvals", s.handleEECreateApproval)
	s.apiMux.HandleFunc("POST /api/v1/ee/approvals/{id}/review", s.handleEEReviewApproval)
	s.apiMux.HandleFunc("PUT /api/v1/ee/approvals/policy", s.handleEEUpdateApprovalPolicy)

	// Security Audit Logs & Dynamic Screen Watermark
	s.apiMux.HandleFunc("GET /api/v1/ee/audit-logs", s.handleEEListAuditLogs)
	s.apiMux.HandleFunc("GET /api/v1/ee/watermark", s.handleEEGetWatermark)
	s.apiMux.HandleFunc("PUT /api/v1/ee/watermark", s.handleEEUpdateWatermark)

	// Cloud Usage & AI Credit Billing
	s.apiMux.HandleFunc("GET /api/v1/ee/billing/usage", s.handleEEGetBillingUsage)
	s.apiMux.HandleFunc("PUT /api/v1/ee/billing/usage", s.handleEEUpdateBillingPlan)
	s.apiMux.HandleFunc("PUT /api/v1/ee/billing/plan", s.handleEEUpdateBillingPlan)

	// Pure-Go pion/webrtc/v4 H.264 + DataChannel Signaling
	s.apiMux.HandleFunc("POST /api/v1/sessions/{sessionId}/webrtc/offer", s.handleWebRTCOffer)
}

// requiredPermissionForHTTPRequest maps every authenticated HTTP/WS endpoint onto its required RBAC Permission.
func requiredPermissionForHTTPRequest(r *http.Request) ee.Permission {
	if r == nil {
		return ee.PermSystemAdmin
	}
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	cleanPath := path.Clean("/" + r.URL.Path)

	// Session lifecycle & MCP Streamable HTTP entry endpoints usable by every authenticated user (MCP tools/call enforces per-tool RBAC).
	if method == http.MethodPost && (cleanPath == "/api/v1/auth/logout" || cleanPath == "/api/v1/auth/ws-ticket" || cleanPath == "/api/v1/mcp") {
		return ee.PermRead
	}

	if method == http.MethodGet || method == http.MethodHead {
		switch {
		case strings.HasPrefix(cleanPath, "/api/v1/sessions/") && strings.HasSuffix(cleanPath, "/stream"):
			return ee.PermDeviceControl
		case strings.HasPrefix(cleanPath, "/api/v1/devices/") && strings.HasSuffix(cleanPath, "/shell"):
			return ee.PermShellAccess
		case strings.HasPrefix(cleanPath, "/api/v1/devices/") && strings.HasSuffix(cleanPath, "/webview/cdp"):
			return ee.PermShellAccess
		case cleanPath == "/api/v1/diagnostics/bundle.zip":
			return ee.PermSystemAdmin
		case cleanPath == "/api/v1/ee/audit-logs":
			return ee.PermWorkspaceAdmin
		default:
			return ee.PermRead
		}
	}

	// Mutating endpoints (POST / PUT / PATCH / DELETE)
	switch {
	case cleanPath == "/api/v1/ee/workspaces" && method == http.MethodPost:
		return ee.PermSystemAdmin
	case strings.HasPrefix(cleanPath, "/api/v1/system/update/"):
		return ee.PermSystemAdmin

	case strings.HasPrefix(cleanPath, "/api/v1/ee/workspaces/") && strings.Contains(cleanPath, "/members"):
		// Note: per-target-workspace admin check is also enforced inside the member handlers.
		return ee.PermRead
	case (strings.HasPrefix(cleanPath, "/api/v1/workspaces/") || strings.HasPrefix(cleanPath, "/api/v1/ee/workspaces/")) && strings.HasSuffix(cleanPath, "/preferences"):
		// Per-target-workspace admin check is enforced inside handleUpdateWorkspacePreferences.
		return ee.PermRead
	case cleanPath == "/api/v1/mcp/profile",
		strings.HasPrefix(cleanPath, "/api/v1/mcp/connectors"),
		strings.HasPrefix(cleanPath, "/api/v1/plugins"):
		return ee.PermWorkspaceAdmin
	case strings.HasPrefix(cleanPath, "/api/v1/harness/"):
		return ee.PermDeviceControl
	case cleanPath == "/api/v1/ee/sso/config":
		return ee.PermWorkspaceAdmin
	case strings.HasPrefix(cleanPath, "/api/v1/ee/approvals/") && strings.HasSuffix(cleanPath, "/review"):
		return ee.PermWorkspaceAdmin
	case cleanPath == "/api/v1/ee/approvals/policy":
		return ee.PermWorkspaceAdmin
	case cleanPath == "/api/v1/ee/watermark":
		return ee.PermWorkspaceAdmin
	case strings.HasPrefix(cleanPath, "/api/v1/ee/billing/"):
		return ee.PermWorkspaceAdmin
	case cleanPath == "/api/v1/ai/config":
		return ee.PermWorkspaceAdmin

	case cleanPath == "/api/v1/ee/approvals" && method == http.MethodPost:
		return ee.PermApprovalRequest

	case method == http.MethodDelete && (strings.HasPrefix(cleanPath, "/api/v1/test-cases/") ||
		strings.HasPrefix(cleanPath, "/api/v1/elements/") ||
		strings.HasPrefix(cleanPath, "/api/v1/projects/") ||
		strings.HasPrefix(cleanPath, "/api/v1/automation/projects/") ||
		strings.HasPrefix(cleanPath, "/api/v1/automation/suites/")):
		return ee.PermCaseDelete

	case strings.HasPrefix(cleanPath, "/api/v1/devices/") && strings.Contains(cleanPath, "/apps"):
		if strings.HasSuffix(cleanPath, "/apps") || strings.HasSuffix(cleanPath, "/install") || method == http.MethodDelete {
			return ee.PermAppManage
		}
		return ee.PermDeviceControl

	case strings.HasPrefix(cleanPath, "/api/v1/devices/") && (strings.HasSuffix(cleanPath, "/files") || strings.HasSuffix(cleanPath, "/preview")):
		return ee.PermDeviceControl

	case strings.HasPrefix(cleanPath, "/api/v1/devices/") && strings.HasSuffix(cleanPath, "/webviews/eval"):
		return ee.PermShellAccess

	case strings.HasPrefix(cleanPath, "/api/v1/projects"),
		strings.HasPrefix(cleanPath, "/api/v1/elements"),
		strings.HasPrefix(cleanPath, "/api/v1/test-cases"),
		strings.HasPrefix(cleanPath, "/api/v1/test-runs"),
		strings.HasPrefix(cleanPath, "/api/v1/automation/"),
		strings.HasPrefix(cleanPath, "/api/v1/sync-groups"),
		strings.HasPrefix(cleanPath, "/api/v1/ai/"):
		return ee.PermCaseWrite

	case strings.HasPrefix(cleanPath, "/api/v1/sessions/") && strings.HasSuffix(cleanPath, "/webrtc/offer"):
		return ee.PermDeviceControl

	default:
		return ee.PermDeviceControl
	}
}

// resolveAndAuthorizePrincipal applies X-AeroTest-Workspace multi-tenant switching and RBAC guard onto rawPrincipal.
func (s *Server) resolveAndAuthorizePrincipal(
	w http.ResponseWriter,
	r *http.Request,
	rawPrincipal auth.Principal,
) (auth.Principal, bool) {
	resolved := rawPrincipal
	if strings.TrimSpace(resolved.WorkspaceID) == "" {
		resolved.WorkspaceID = protocol.DefaultWorkspaceID
	}

	if s.ee != nil && r != nil {
		hdrWS := strings.TrimSpace(r.Header.Get(ee.WorkspaceHeaderName))
		if hdrWS == "" && r.URL != nil {
			hdrWS = strings.TrimSpace(r.URL.Query().Get("workspaceId"))
		}
		var err error
		resolved, err = s.ee.ResolvePrincipalWorkspace(r.Context(), rawPrincipal, hdrWS)
		if err != nil {
			if errors.Is(err, ee.ErrForbidden) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "forbidden: user is not authorized to access the requested workspace",
					"code":  "WORKSPACE_FORBIDDEN",
				})
				return auth.Principal{}, false
			}
			if errors.Is(err, ee.ErrWorkspaceNotFound) {
				writeJSON(w, http.StatusNotFound, map[string]any{
					"error": "workspace not found",
					"code":  "WORKSPACE_NOT_FOUND",
				})
				return auth.Principal{}, false
			}
			writeError(w, http.StatusInternalServerError, "failed to resolve workspace membership")
			return auth.Principal{}, false
		}
	}

	reqPerm := requiredPermissionForHTTPRequest(r)
	// Preserve ModeLocal convenience for AI gateway settings when no explicit RBAC viewer override is active.
	if reqPerm == ee.PermWorkspaceAdmin && s.auth.Mode() == auth.ModeLocal && path.Clean("/"+r.URL.Path) == "/api/v1/ai/config" {
		if strings.ToLower(strings.TrimSpace(resolved.Role)) != string(protocol.RoleViewer) {
			return resolved, true
		}
	}

	if !ee.CheckPermission(resolved.Role, reqPerm) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": fmt.Sprintf("forbidden: role %q does not have %q permission", resolved.Role, reqPerm),
			"code":  "RBAC_FORBIDDEN",
		})
		return auth.Principal{}, false
	}

	return resolved, true
}

func (s *Server) recordAudit(r *http.Request, principal auth.Principal, action, targetType, targetID, detail string) {
	if s.ee == nil {
		return
	}
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	s.ee.RecordAuditWithPrincipal(ctx, principal, r, action, targetType, targetID, detail)
}

func (s *Server) settleSessionDeviceUsage(workspaceID, sessionID string, acquiredAtMs int64) {
	if s.ee == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	_, _ = s.ee.SettleSessionUsage(context.Background(), sessionID, workspaceID, acquiredAtMs, 0)
}

// --- Workspaces & Members Handlers ---

func (s *Server) handleEEListWorkspaces(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	list, err := s.ee.ListAccessibleWorkspaces(r.Context(), principal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workspaces")
		return
	}
	if list == nil {
		list = []store.WorkspaceRecord{}
	}
	for i := range list {
		list[i].DefaultEntryMode = protocol.NormalizeWorkspaceEntryMode(list[i].DefaultEntryMode)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspaces":        list,
		"activeWorkspaceId": principal.WorkspaceID,
		"role":              principal.Role,
	})
}

func (s *Server) handleUpdateWorkspacePreferences(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.PathValue("id"))
	principal, ok := s.authorizeWorkspacePathTarget(w, r, wsID, true)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	var req struct {
		DefaultEntryMode      *string `json:"defaultEntryMode"`
		RequireBorrowApproval *bool   `json:"requireBorrowApproval"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.DefaultEntryMode == nil && req.RequireBorrowApproval == nil {
		writeError(w, http.StatusBadRequest, "defaultEntryMode or requireBorrowApproval is required")
		return
	}
	if req.DefaultEntryMode != nil {
		normalized := protocol.NormalizeWorkspaceEntryMode(*req.DefaultEntryMode)
		if _, err := st.SetWorkspaceDefaultEntryMode(r.Context(), wsID, normalized); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "workspace not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to update defaultEntryMode")
			return
		}
	}
	if req.RequireBorrowApproval != nil {
		if err := st.SetWorkspaceBorrowApproval(r.Context(), wsID, *req.RequireBorrowApproval); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "workspace not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to update requireBorrowApproval")
			return
		}
	}
	updated, err := st.GetWorkspace(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reload workspace preferences")
		return
	}
	updated.DefaultEntryMode = protocol.NormalizeWorkspaceEntryMode(updated.DefaultEntryMode)
	s.recordAudit(r, principal, "workspace.preferences.update", "workspace", wsID, fmt.Sprintf("defaultEntryMode=%s requireBorrowApproval=%t", updated.DefaultEntryMode, updated.RequireBorrowApproval))
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleEECreateWorkspace(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req ee.CreateWorkspaceRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.ee.CreateWorkspace(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrDuplicateWorkspace):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(),
				"code":  "WORKSPACE_ALREADY_EXISTS",
			})
		default:
			writeError(w, http.StatusInternalServerError, "failed to create workspace")
		}
		return
	}
	s.recordAudit(r, principal, "workspace.create", "workspace", created.ID, fmt.Sprintf("name=%s plan=%s", created.Name, created.Plan))
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) authorizeWorkspacePathTarget(
	w http.ResponseWriter,
	r *http.Request,
	targetWS string,
	requireWSAdmin bool,
) (auth.Principal, bool) {
	rawPrincipal, err := s.auth.AuthenticateRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return auth.Principal{}, false
	}
	targetWS = strings.TrimSpace(targetWS)
	if targetWS == "" {
		writeError(w, http.StatusBadRequest, "workspace id is required")
		return auth.Principal{}, false
	}
	resolved, err := s.ee.ResolvePrincipalWorkspace(r.Context(), rawPrincipal, targetWS)
	if err != nil {
		if errors.Is(err, ee.ErrForbidden) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "forbidden: user cannot access target workspace",
				"code":  "WORKSPACE_FORBIDDEN",
			})
			return auth.Principal{}, false
		}
		if errors.Is(err, ee.ErrWorkspaceNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return auth.Principal{}, false
		}
		writeError(w, http.StatusInternalServerError, "failed to authorize target workspace")
		return auth.Principal{}, false
	}
	if requireWSAdmin && !ee.IsWorkspaceAdminRole(resolved.Role) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "forbidden: workspace administrator role required",
			"code":  "RBAC_FORBIDDEN",
		})
		return auth.Principal{}, false
	}
	return resolved, true
}

func (s *Server) handleEEListWorkspaceMembers(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.authorizeWorkspacePathTarget(w, r, wsID, false); !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	members, err := s.ee.ListMembers(r.Context(), wsID)
	if err != nil {
		if errors.Is(err, ee.ErrWorkspaceNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to list workspace members")
		return
	}
	if members == nil {
		members = []protocol.WorkspaceMember{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) handleEEUpsertWorkspaceMember(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.PathValue("id"))
	principal, ok := s.authorizeWorkspacePathTarget(w, r, wsID, true)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	var req ee.UpsertMemberRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Role = protocol.WorkspaceRole(strings.ToLower(strings.TrimSpace(string(req.Role))))
	if req.Role == protocol.RoleSuperAdmin && !ee.IsSystemAdminRole(principal.Role) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "forbidden: only super_admin/admin may assign super_admin role",
			"code":  "RBAC_FORBIDDEN",
		})
		return
	}
	if !ee.IsSystemAdminRole(principal.Role) && strings.TrimSpace(req.UserID) != "" {
		if existing, err := st.GetWorkspaceMember(r.Context(), wsID, strings.TrimSpace(req.UserID)); err == nil && ee.IsSystemAdminRole(string(existing.Role)) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "forbidden: only super_admin/admin may modify a super_admin member",
				"code":  "RBAC_FORBIDDEN",
			})
			return
		}
	}
	member, err := s.ee.UpsertMember(r.Context(), wsID, principal.Role, req)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrPermissionDenied), errors.Is(err, ee.ErrForbidden):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "forbidden: insufficient privileges to assign or modify super_admin role",
				"code":  "RBAC_FORBIDDEN",
			})
		case errors.Is(err, ee.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ee.ErrWorkspaceNotFound):
			writeError(w, http.StatusNotFound, "workspace not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to save workspace member")
		}
		return
	}
	s.recordAudit(r, principal, "workspace.member.upsert", "workspace_member", member.UserID, fmt.Sprintf("username=%s role=%s", member.Username, member.Role))
	writeJSON(w, http.StatusOK, member)
}

func (s *Server) handleEEDeleteWorkspaceMember(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.PathValue("id"))
	userID := strings.TrimSpace(r.PathValue("userId"))
	principal, ok := s.authorizeWorkspacePathTarget(w, r, wsID, true)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	if !ee.IsSystemAdminRole(principal.Role) && userID != "" {
		if existing, err := st.GetWorkspaceMember(r.Context(), wsID, userID); err == nil && ee.IsSystemAdminRole(string(existing.Role)) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "forbidden: only super_admin/admin may remove a super_admin member",
				"code":  "RBAC_FORBIDDEN",
			})
			return
		}
	}
	if err := s.ee.RemoveMember(r.Context(), wsID, principal.Role, userID); err != nil {
		switch {
		case errors.Is(err, ee.ErrPermissionDenied), errors.Is(err, ee.ErrForbidden):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "forbidden: only super_admin/admin may remove a super_admin member",
				"code":  "RBAC_FORBIDDEN",
			})
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "workspace member not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to remove workspace member")
		}
		return
	}
	s.recordAudit(r, principal, "workspace.member.delete", "workspace_member", userID, "workspaceId="+wsID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Enterprise SSO Handlers ---

func (s *Server) handleEEGetSSOConfig(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	cfg, err := s.ee.GetSSOConfig(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load SSO configuration")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleEEUpdateSSOConfig(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req ee.SSOConfigUpdateRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := s.ee.UpdateSSOConfig(r.Context(), principal.WorkspaceID, req)
	if err != nil {
		if errors.Is(err, ee.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update SSO configuration")
		return
	}
	s.recordAudit(r, principal, "sso.config.update", "sso_config", principal.WorkspaceID, fmt.Sprintf("enabled=%v protocol=%s", cfg.Enabled, cfg.Protocol))
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleEESSOLogin(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req ee.SSOLoginRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.WorkspaceID) == "" {
		req.WorkspaceID = strings.TrimSpace(r.Header.Get(ee.WorkspaceHeaderName))
	}

	token, principal, err := s.ee.AuthenticateSSO(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrWorkspaceNotFound):
			writeError(w, http.StatusNotFound, "workspace not found")
		case errors.Is(err, ee.ErrSSODisabled):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": err.Error(),
				"code":  "SSO_DISABLED",
			})
		case errors.Is(err, ee.ErrSSODomainForbidden):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": err.Error(),
				"code":  "SSO_DOMAIN_FORBIDDEN",
			})
		case errors.Is(err, ee.ErrSSOAuthFailed):
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": err.Error(),
				"code":  "SSO_AUTH_FAILED",
			})
		default:
			writeError(w, http.StatusInternalServerError, "SSO authentication failed")
		}
		return
	}

	http.SetCookie(w, s.auth.BuildSessionCookie(r, token))
	s.recordAudit(r, principal, "sso.login", "sso", principal.WorkspaceID, fmt.Sprintf("username=%s role=%s", principal.Username, principal.Role))
	writeJSON(w, http.StatusOK, map[string]any{
		"token":       token,
		"user":        principal,
		"workspaceId": principal.WorkspaceID,
	})
}

// --- Device Borrowing Approvals Handlers ---

func (s *Server) handleEEListApprovals(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	list, reqPolicy, err := s.ee.ListApprovals(r.Context(), principal.WorkspaceID, statusFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list device approvals")
		return
	}
	if list == nil {
		list = []protocol.DeviceApproval{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"approvals":             list,
		"requireBorrowApproval": reqPolicy,
	})
}

func (s *Server) handleEECreateApproval(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req ee.CreateApprovalRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.ee.SubmitApproval(r.Context(), principal, req)
	if err != nil {
		if errors.Is(err, ee.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create device borrow request")
		return
	}
	s.recordAudit(r, principal, "approval.create", "device_approval", created.ID, fmt.Sprintf("serial=%s duration=%dm", created.Serial, created.DurationMinutes))
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleEEReviewApproval(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	approvalID := strings.TrimSpace(r.PathValue("id"))
	if approvalID == "" {
		writeError(w, http.StatusBadRequest, "approval id is required")
		return
	}
	var req ee.ReviewApprovalRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	reviewed, err := s.ee.ReviewApproval(r.Context(), principal, approvalID, req)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "device approval not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to review device approval")
		}
		return
	}
	s.recordAudit(r, principal, "approval.review", "device_approval", reviewed.ID, fmt.Sprintf("status=%s serial=%s", reviewed.Status, reviewed.Serial))
	writeJSON(w, http.StatusOK, reviewed)
}

type approvalPolicyRequest struct {
	RequireBorrowApproval bool `json:"requireBorrowApproval"`
}

func (s *Server) handleEEUpdateApprovalPolicy(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req approvalPolicyRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.ee.SetApprovalPolicy(r.Context(), principal.WorkspaceID, req.RequireBorrowApproval); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update borrow approval policy")
		return
	}
	s.recordAudit(r, principal, "approval.policy.update", "workspace", principal.WorkspaceID, fmt.Sprintf("requireBorrowApproval=%v", req.RequireBorrowApproval))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"workspaceId":           principal.WorkspaceID,
		"requireBorrowApproval": req.RequireBorrowApproval,
	})
}

// --- Audit Logs & Watermark Handlers ---

func (s *Server) handleEEListAuditLogs(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	logs, err := s.ee.ListAuditLogs(r.Context(), principal.WorkspaceID, action, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query security audit logs")
		return
	}
	if logs == nil {
		logs = []protocol.AuditLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handleEEGetWatermark(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	policy, err := s.ee.GetWatermarkPolicy(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load watermark policy")
		return
	}
	var clientIP string
	if s.ee != nil {
		clientIP = s.ee.ExtractClientIP(r)
	} else {
		clientIP = ee.ExtractClientIP(r)
	}
	if clientIP != "" {
		w.Header().Set("X-AeroTest-Client-IP", clientIP)
	}
	writeJSON(w, http.StatusOK, policy)
}

func (s *Server) handleEEUpdateWatermark(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req protocol.WatermarkPolicy
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	policy, err := s.ee.UpdateWatermarkPolicy(r.Context(), principal.WorkspaceID, req)
	if err != nil {
		if errors.Is(err, ee.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update watermark policy")
		return
	}
	s.recordAudit(r, principal, "watermark.update", "watermark", principal.WorkspaceID, fmt.Sprintf("enabled=%v opacity=%.2f", policy.Enabled, policy.Opacity))
	writeJSON(w, http.StatusOK, policy)
}

// --- Cloud Billing & AI Quota Handlers ---

func (s *Server) handleEEGetBillingUsage(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	usage, err := s.ee.GetBillingUsage(r.Context(), principal.WorkspaceID)
	if err != nil {
		if errors.Is(err, ee.ErrWorkspaceNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to query workspace billing usage")
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (s *Server) handleEEUpdateBillingPlan(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, ok := s.requireStore(w); !ok {
		return
	}
	var req ee.BillingPlanUpdateRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.ee.UpdateBillingPlan(r.Context(), principal.WorkspaceID, req)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ee.ErrWorkspaceNotFound):
			writeError(w, http.StatusNotFound, "workspace not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to update workspace billing plan")
		}
		return
	}
	s.recordAudit(r, principal, "billing.plan.update", "workspace", principal.WorkspaceID, fmt.Sprintf("plan=%s monthlyAiCredits=%d", updated.Plan, updated.MonthlyAICredits))
	writeJSON(w, http.StatusOK, updated)
}

// --- WebRTC Signaling Handler (POST /api/v1/sessions/{sessionId}/webrtc/offer) ---

func (s *Server) handleWebRTCOffer(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.CheckPermission(principal.Role, ee.PermDeviceControl) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "forbidden: device.control permission required for WebRTC control stream",
			"code":  "RBAC_FORBIDDEN",
		})
		return
	}
	if s.webrtc == nil {
		writeError(w, http.StatusServiceUnavailable, "WebRTC media engine is not configured")
		return
	}

	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	sessRec, exists := s.hub.GetSession(sessionID)
	if !exists {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	sameWorkspace := sessRec.WorkspaceID == "" || principal.WorkspaceID == "" || sessRec.WorkspaceID == principal.WorkspaceID
	if !sameWorkspace && !ee.IsSystemAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: session belongs to another workspace")
		return
	}

	isOwner := principal.UserID != "" && principal.UserID == sessRec.OwnerUserID
	isAdmin := ee.IsWorkspaceAdminRole(principal.Role)
	if !isOwner && !isAdmin {
		writeError(w, http.StatusForbidden, "forbidden: session belongs to another user")
		return
	}

	relaySess, exists := s.relay.GetSession(sessionID)
	if !exists {
		writeError(w, http.StatusNotFound, "relay stream not found")
		return
	}

	var req protocol.WebRTCOfferRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	answer, err := s.webrtc.HandleOffer(r.Context(), sessionID, relaySess, req)
	if err != nil {
		if errors.Is(err, webrtcbridge.ErrInvalidOffer) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to negotiate WebRTC SDP offer: "+err.Error())
		return
	}

	s.hub.TouchLease(sessionID)
	writeJSON(w, http.StatusOK, answer)
}
