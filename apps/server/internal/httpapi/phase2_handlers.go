package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/automation"
	"github.com/EricChan-dev/aerotest/apps/server/internal/diag"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/apps/server/internal/updater"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	phase2AutomationActionTimeout = 25 * time.Second
)

func (s *Server) registerPhase2AutomationRoutes() {
	// Projects
	s.apiMux.HandleFunc("GET /api/v1/projects", s.handleListProjects)
	s.apiMux.HandleFunc("POST /api/v1/projects", s.handleCreateProject)

	// Elements Library
	s.apiMux.HandleFunc("GET /api/v1/elements", s.handleListElements)
	s.apiMux.HandleFunc("POST /api/v1/elements", s.handleUpsertElement)
	s.apiMux.HandleFunc("DELETE /api/v1/elements/{id}", s.handleDeleteElement)

	// Test Cases & Asynchronous Playback Runner
	s.apiMux.HandleFunc("GET /api/v1/test-cases", s.handleListTestCases)
	s.apiMux.HandleFunc("POST /api/v1/test-cases", s.handleCreateTestCase)
	s.apiMux.HandleFunc("GET /api/v1/test-cases/{id}", s.handleGetTestCase)
	s.apiMux.HandleFunc("PUT /api/v1/test-cases/{id}", s.handleUpdateTestCase)
	s.apiMux.HandleFunc("DELETE /api/v1/test-cases/{id}", s.handleDeleteTestCase)
	s.apiMux.HandleFunc("POST /api/v1/test-cases/{id}/run", s.handleRunTestCase)

	// Test Run Reports
	s.apiMux.HandleFunc("GET /api/v1/test-runs", s.handleListTestRuns)
	s.apiMux.HandleFunc("GET /api/v1/test-runs/{id}", s.handleGetTestRun)

	// 1-to-N Element-Semantic Multi-Device Sync
	s.apiMux.HandleFunc("GET /api/v1/sync-groups", s.handleListSyncGroups)
	s.apiMux.HandleFunc("POST /api/v1/sync-groups", s.handleCreateSyncGroup)
	s.apiMux.HandleFunc("DELETE /api/v1/sync-groups/{id}", s.handleDeleteSyncGroup)
	s.apiMux.HandleFunc("POST /api/v1/sync-groups/{id}/dispatch", s.handleDispatchSyncGroup)

	// SHA-256 Hot Updater & Desensitized Diagnostic Bundle
	s.apiMux.HandleFunc("GET /api/v1/system/update/status", s.handleGetUpdateStatus)
	s.apiMux.HandleFunc("POST /api/v1/system/update/check", s.handleCheckUpdates)
	s.apiMux.HandleFunc("POST /api/v1/system/update/apply", s.handleApplyUpdate)
	s.apiMux.HandleFunc("GET /api/v1/diagnostics/bundle.zip", s.handleDownloadDiagnosticBundle)
}

func (s *Server) requireStore(w http.ResponseWriter) (store.Store, bool) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "persistence store is not configured")
		return nil, false
	}
	return s.store, true
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return auth.Principal{}, false
	}
	if !ee.IsSystemAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: administrator role required")
		return auth.Principal{}, false
	}
	return principal, true
}

// --- hubDeviceController bridges automation.DeviceController -> Hub + Agent ControlSender ---

type hubDeviceController struct {
	server *Server
}

var _ automation.DeviceController = (*hubDeviceController)(nil)

func (c *hubDeviceController) resolveAuthorizedDevice(
	ctx context.Context,
	workspaceID, serial string,
) (protocol.DeviceSnapshot, hub.ControlSender, error) {
	dev, exists := c.server.hub.GetDevice(workspaceID, serial)
	if !exists {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceNotFound
	}
	if p, hasP := auth.PrincipalFromContext(ctx); hasP && c.server.ee != nil {
		if strings.TrimSpace(p.WorkspaceID) == "" {
			p.WorkspaceID = workspaceID
		}
		if err := c.server.ee.CheckDeviceBorrowAllowed(ctx, p, dev.Serial); err != nil {
			return protocol.DeviceSnapshot{}, nil, err
		}
	}
	if dev.State == protocol.DeviceStateOffline {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceOffline
	}

	if dev.State == protocol.DeviceStateBusy {
		ownerID := ""
		ownerName := ""
		sessionID := ""
		if dev.Lease != nil {
			ownerID = dev.Lease.OwnerUserID
			ownerName = dev.Lease.OwnerName
			sessionID = dev.Lease.SessionID
		}
		p, hasP := auth.PrincipalFromContext(ctx)
		if !hasP {
			return protocol.DeviceSnapshot{}, nil, &hub.DeviceBusyError{
				Serial:      dev.Serial,
				OwnerUserID: ownerID,
				OwnerName:   ownerName,
			}
		}
		isAdmin := ee.IsWorkspaceAdminRole(p.Role)
		isOwner := p.UserID != "" && ownerID != "" && dev.Lease != nil && p.UserID == ownerID
		if !isOwner && !isAdmin {
			return protocol.DeviceSnapshot{}, nil, &hub.DeviceBusyError{
				Serial:      dev.Serial,
				OwnerUserID: ownerID,
				OwnerName:   ownerName,
			}
		}
		if sessionID != "" {
			c.server.hub.TouchLease(sessionID)
		}
	}

	ctrlSender, ok := c.server.hub.AgentControlSender(dev.AgentID)
	if !ok {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceOffline
	}
	return dev, ctrlSender, nil
}

func (c *hubDeviceController) GetDevice(ctx context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error) {
	dev, _, err := c.resolveAuthorizedDevice(ctx, workspaceID, serial)
	return dev, err
}

func (c *hubDeviceController) DumpUIHierarchy(
	ctx context.Context,
	workspaceID, serial string,
) (protocol.UIHierarchyResult, error) {
	dev, ctrlSender, err := c.resolveAuthorizedDevice(ctx, workspaceID, serial)
	if err != nil {
		return protocol.UIHierarchyResult{}, err
	}
	ack, sendErr := c.server.sendDeviceControlCommand(
		ctx,
		ctrlSender,
		m2UIDumpTimeout,
		protocol.CtrlUIDump,
		protocol.UIDumpPayload{Serial: dev.Serial},
	)
	if sendErr != nil {
		return protocol.UIHierarchyResult{}, sendErr
	}
	if !ack.OK {
		return protocol.UIHierarchyResult{}, errors.New(firstNonEmptyMsg(ack.Error, "agent failed to dump UI hierarchy"))
	}
	return protocol.DecodeControlAckData[protocol.UIHierarchyResult](ack)
}

func (c *hubDeviceController) ExecuteAction(
	ctx context.Context,
	workspaceID, serial string,
	action protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	dev, ctrlSender, err := c.resolveAuthorizedDevice(ctx, workspaceID, serial)
	if err != nil {
		return protocol.AutomationActionResult{}, err
	}
	action.Serial = dev.Serial
	ack, sendErr := c.server.sendDeviceControlCommand(
		ctx,
		ctrlSender,
		phase2AutomationActionTimeout,
		protocol.CtrlAutomationAction,
		action,
	)
	if sendErr != nil {
		return protocol.AutomationActionResult{}, sendErr
	}
	if !ack.OK {
		return protocol.AutomationActionResult{}, errors.New(firstNonEmptyMsg(ack.Error, "agent automation action failed"))
	}
	if len(ack.Data) == 0 {
		return protocol.AutomationActionResult{}, nil
	}
	return protocol.DecodeControlAckData[protocol.AutomationActionResult](ack)
}

func (c *hubDeviceController) LaunchApp(ctx context.Context, workspaceID, serial, packageName string) error {
	return c.packageCmd(ctx, workspaceID, serial, packageName, protocol.CtrlAppLaunch)
}

func (c *hubDeviceController) StopApp(ctx context.Context, workspaceID, serial, packageName string) error {
	return c.packageCmd(ctx, workspaceID, serial, packageName, protocol.CtrlAppStop)
}

func (c *hubDeviceController) packageCmd(
	ctx context.Context,
	workspaceID, serial, packageName string,
	ctrlType protocol.ControlType,
) error {
	dev, ctrlSender, err := c.resolveAuthorizedDevice(ctx, workspaceID, serial)
	if err != nil {
		return err
	}
	packageName = strings.TrimSpace(packageName)
	if dev.EffectivePlatform() != protocol.PlatformIOS {
		if err := protocol.ValidatePackageName(packageName); err != nil {
			return err
		}
	} else if packageName == "" {
		return errors.New("bundleId must not be empty")
	}
	ack, sendErr := c.server.sendDeviceControlCommand(
		ctx,
		ctrlSender,
		m2AppActionTimeout,
		ctrlType,
		protocol.AppPackagePayload{
			Serial:      dev.Serial,
			PackageName: packageName,
		},
	)
	if sendErr != nil {
		return sendErr
	}
	if !ack.OK {
		return errors.New(firstNonEmptyMsg(ack.Error, "agent package action failed"))
	}
	return nil
}

func firstNonEmptyMsg(a, b string) string {
	if t := strings.TrimSpace(a); t != "" {
		return t
	}
	return b
}

// --- Projects Handlers ---

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	projects, err := st.ListProjects(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list projects")
		return
	}
	if projects == nil {
		projects = []protocol.Project{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}

	var req protocol.Project
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "project name is required")
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		id, err := randomHexID("proj_", 8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate project id")
			return
		}
		req.ID = id
	}
	req.WorkspaceID = principal.WorkspaceID
	req.CreatedAt = time.Now().UnixMilli()

	if err := st.CreateProject(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

// --- Elements Handlers ---

func (s *Server) handleListElements(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	elements, err := st.ListElements(r.Context(), principal.WorkspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list saved elements")
		return
	}
	if elements == nil {
		elements = []protocol.SavedElement{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"elements": elements})
}

func (s *Server) handleUpsertElement(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}

	var el protocol.SavedElement
	if err := decodeJSONBody(w, r, &el); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	el.Name = strings.TrimSpace(el.Name)
	if el.Name == "" {
		writeError(w, http.StatusBadRequest, "element name is required")
		return
	}
	if strings.TrimSpace(el.ID) == "" {
		id, err := randomHexID("el_", 8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate element id")
			return
		}
		el.ID = id
	}
	if strings.TrimSpace(el.ProjectID) == "" {
		el.ProjectID = protocol.DefaultProjectID
	}
	if strings.TrimSpace(el.Platform) == "" {
		el.Platform = protocol.PlatformAndroid
	}
	if el.Strategy == "" {
		el.Strategy = protocol.LocatorSemantic
	}
	if el.Semantic.ResourceIDTail == "" && el.Semantic.ResourceID != "" {
		el.Semantic.ResourceIDTail = protocol.ExtractResourceIDTail(el.Semantic.ResourceID)
	}
	now := time.Now().UnixMilli()
	el.WorkspaceID = principal.WorkspaceID
	if el.CreatedAt <= 0 {
		el.CreatedAt = now
	}
	el.UpdatedAt = now

	if err := st.UpsertElement(r.Context(), el); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "element not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	saved, err := st.GetElement(r.Context(), principal.WorkspaceID, el.ID)
	if err == nil {
		el = saved
	}
	writeJSON(w, http.StatusCreated, el)
}

func (s *Server) handleDeleteElement(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := st.DeleteElement(r.Context(), principal.WorkspaceID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "element not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete element")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Test Cases & Playback Runner Handlers ---

func (s *Server) handleListTestCases(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	cases, err := st.ListTestCases(r.Context(), principal.WorkspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list test cases")
		return
	}
	if cases == nil {
		cases = []protocol.TestCase{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"testCases": cases})
}

func (s *Server) handleCreateTestCase(w http.ResponseWriter, r *http.Request) {
	s.upsertTestCase(w, r, "", http.StatusCreated)
}

func (s *Server) handleUpdateTestCase(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "test case id is required")
		return
	}
	s.upsertTestCase(w, r, id, http.StatusOK)
}

func (s *Server) upsertTestCase(w http.ResponseWriter, r *http.Request, forcedID string, successStatus int) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}

	var tc protocol.TestCase
	if err := decodeJSONBody(w, r, &tc); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if forcedID != "" {
		tc.ID = forcedID
	}
	tc.Name = strings.TrimSpace(tc.Name)
	if tc.Name == "" {
		writeError(w, http.StatusBadRequest, "test case name is required")
		return
	}
	if strings.TrimSpace(tc.ID) == "" {
		id, err := randomHexID("tc_", 8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate test case id")
			return
		}
		tc.ID = id
	}
	if strings.TrimSpace(tc.ProjectID) == "" {
		tc.ProjectID = protocol.DefaultProjectID
	}
	if strings.TrimSpace(tc.Platform) == "" {
		tc.Platform = protocol.PlatformAndroid
	}
	if tc.Steps == nil {
		tc.Steps = []protocol.TestStep{}
	}
	for i := range tc.Steps {
		if tc.Steps[i].Order <= 0 {
			tc.Steps[i].Order = i + 1
		}
		if strings.TrimSpace(tc.Steps[i].ID) == "" {
			tc.Steps[i].ID = fmt.Sprintf("step_%d", i+1)
		}
		if tc.Steps[i].Target != nil && tc.Steps[i].Target.ResourceIDTail == "" && tc.Steps[i].Target.ResourceID != "" {
			tc.Steps[i].Target.ResourceIDTail = protocol.ExtractResourceIDTail(tc.Steps[i].Target.ResourceID)
		}
	}

	now := time.Now().UnixMilli()
	tc.WorkspaceID = principal.WorkspaceID
	if tc.CreatedAt <= 0 {
		tc.CreatedAt = now
	}
	tc.UpdatedAt = now

	if err := st.CreateOrUpdateTestCase(r.Context(), tc); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test case not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	saved, err := st.GetTestCase(r.Context(), principal.WorkspaceID, tc.ID)
	if err == nil {
		tc = saved
	}
	writeJSON(w, successStatus, tc)
}

func (s *Server) handleGetTestCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	tc, err := st.GetTestCase(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test case not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load test case")
		return
	}
	writeJSON(w, http.StatusOK, tc)
}

func (s *Server) handleDeleteTestCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := st.DeleteTestCase(r.Context(), principal.WorkspaceID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test case not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete test case")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type runTestCaseRequest struct {
	Serials []string `json:"serials"`
	Serial  string   `json:"serial,omitempty"`
}

func (s *Server) handleRunTestCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.runner == nil {
		writeError(w, http.StatusServiceUnavailable, "automation runner is not configured")
		return
	}

	caseID := strings.TrimSpace(r.PathValue("id"))
	if caseID == "" {
		writeError(w, http.StatusBadRequest, "test case id is required")
		return
	}

	var req runTestCaseRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	serials := req.Serials
	if len(serials) == 0 && strings.TrimSpace(req.Serial) != "" {
		serials = []string{req.Serial}
	}
	if len(serials) == 0 {
		writeError(w, http.StatusBadRequest, "serials array must contain at least one device serial")
		return
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	runs, err := s.runner.StartRunInWorkspace(ctx, principal.WorkspaceID, caseID, serials)
	if err != nil {
		switch {
		case errors.Is(err, ee.ErrApprovalRequired):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": err.Error(),
				"code":  "APPROVAL_REQUIRED",
			})
		case errors.Is(err, store.ErrNotFound), errors.Is(err, hub.ErrDeviceNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, hub.ErrDeviceOffline):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(),
				"code":  "DEVICE_OFFLINE",
			})
		case errors.Is(err, hub.ErrDeviceBusy):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(),
				"code":  "DEVICE_BUSY",
			})
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"runs": runs})
}

// --- Test Runs Handlers ---

func (s *Server) handleListTestRuns(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	caseID := strings.TrimSpace(r.URL.Query().Get("caseId"))
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))

	runs, err := st.ListTestRuns(r.Context(), principal.WorkspaceID, caseID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list test runs")
		return
	}
	if runs == nil {
		runs = []protocol.TestRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetTestRun(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	run, err := st.GetTestRun(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test run not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to query test run")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// --- 1-to-N Semantic Sync Handlers ---

func (s *Server) handleListSyncGroups(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	groups := s.syncGroups.List(principal.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

type createSyncGroupRequest struct {
	MasterSerial       string   `json:"masterSerial"`
	FollowerSerials    []string `json:"followerSerials"`
	CoordinateFallback bool     `json:"coordinateFallback"`
}

func (s *Server) handleCreateSyncGroup(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req createSyncGroupRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if master := strings.TrimSpace(req.MasterSerial); master != "" {
		if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, master) {
			return
		}
	}
	for _, follower := range req.FollowerSerials {
		if f := strings.TrimSpace(follower); f != "" {
			if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, f) {
				return
			}
		}
	}
	grp, err := s.syncGroups.Create(
		principal.WorkspaceID,
		principal.UserID,
		req.MasterSerial,
		req.FollowerSerials,
		req.CoordinateFallback,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, grp)
}

func (s *Server) handleDeleteSyncGroup(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.syncGroups.Delete(principal.WorkspaceID, id) {
		writeError(w, http.StatusNotFound, "sync group not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDispatchSyncGroup(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	groupID := strings.TrimSpace(r.PathValue("id"))
	if groupID == "" {
		writeError(w, http.StatusBadRequest, "sync group id is required")
		return
	}

	var req protocol.SyncDispatchRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if grp, exists := s.syncGroups.Get(principal.WorkspaceID, groupID); exists {
		if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, grp.MasterSerial) {
			return
		}
		for _, follower := range grp.FollowerSerials {
			if !s.checkDeviceBorrowAllowedHTTP(w, r.Context(), principal, follower) {
				return
			}
		}
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	outcomes, err := s.syncGroups.Dispatch(ctx, principal.WorkspaceID, groupID, req)
	if err != nil {
		if errors.Is(err, automation.ErrSyncGroupNotFound) {
			writeError(w, http.StatusNotFound, "sync group not found")
			return
		}
		if errors.Is(err, ee.ErrApprovalRequired) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": err.Error(),
				"code":  "APPROVAL_REQUIRED",
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"outcomes": outcomes})
}

// --- SHA-256 Hot Updater & Desensitized Diagnostics Handlers ---

func (s *Server) handleGetUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.updater.Status())
}

func (s *Server) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	items, st, err := s.updater.Check(r.Context())
	if err != nil && !errors.Is(err, updater.ErrNoFeedURL) {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	if items == nil {
		items = []protocol.UpdateManifestItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"status": st,
	})
}

type applyUpdateHTTPRequest struct {
	Component string `json:"component"`
	Version   string `json:"version,omitempty"`
}

func (s *Server) handleApplyUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body applyUpdateHTTPRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	comp := strings.TrimSpace(body.Component)
	if comp == "" {
		writeError(w, http.StatusBadRequest, "component is required")
		return
	}

	// Enforce AEROTEST_UPDATE_FEED_URL trust boundary: never accept client-supplied downloadUrl or sha256 over HTTP.
	st, err := s.updater.Apply(r.Context(), updater.ApplyRequest{
		Component:   comp,
		Version:     strings.TrimSpace(body.Version),
		DownloadURL: "",
		SHA256:      "",
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, updater.ErrItemNotFound) || errors.Is(err, updater.ErrNoFeedURL) {
			status = http.StatusBadRequest
		} else if errors.Is(err, updater.ErrSHA256Mismatch) {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, map[string]any{
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDownloadDiagnosticBundle(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}

	devices := s.hub.ListDevices(principal.WorkspaceID)
	var (
		agents     []protocol.AgentInfo
		recentRuns []protocol.TestRun
	)
	if s.store != nil {
		agents, _ = s.store.ListAgents(r.Context(), principal.WorkspaceID)
		recentRuns, _ = s.store.ListTestRuns(r.Context(), principal.WorkspaceID, "", 50)
	}
	var logs string
	if s.logProvider != nil {
		logs = s.logProvider()
	}

	zipBytes, err := diag.BuildBundle(diag.BundleInput{
		Version:    s.version,
		Mode:       string(s.auth.Mode()),
		Devices:    devices,
		Agents:     agents,
		RecentRuns: recentRuns,
		Logs:       logs,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate diagnostic bundle")
		return
	}

	fileName := fmt.Sprintf("aerotest-diagnostics-%d.zip", time.Now().Unix())
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}
