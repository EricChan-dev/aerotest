package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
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
	// Projects & Portable YAML/JSON Engineering Bundles
	s.apiMux.HandleFunc("GET /api/v1/projects", s.handleListProjects)
	s.apiMux.HandleFunc("POST /api/v1/projects", s.handleCreateProject)
	s.apiMux.HandleFunc("GET /api/v1/automation/projects", s.handleListProjects)
	s.apiMux.HandleFunc("POST /api/v1/automation/projects", s.handleCreateProject)
	s.apiMux.HandleFunc("GET /api/v1/automation/projects/{id}", s.handleGetProject)
	s.apiMux.HandleFunc("PUT /api/v1/automation/projects/{id}", s.handleUpdateProject)
	s.apiMux.HandleFunc("DELETE /api/v1/automation/projects/{id}", s.handleDeleteProject)
	s.apiMux.HandleFunc("GET /api/v1/automation/projects/{id}/export", s.handleExportProject)
	s.apiMux.HandleFunc("POST /api/v1/automation/projects/import", s.handleImportProject)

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
	s.apiMux.HandleFunc("POST /api/v1/test-cases/{id}/clone", s.handleCloneTestCase)
	s.apiMux.HandleFunc("POST /api/v1/automation/cases/{id}/clone", s.handleCloneTestCase)

	// Test Run Reports
	s.apiMux.HandleFunc("GET /api/v1/test-runs", s.handleListTestRuns)
	s.apiMux.HandleFunc("GET /api/v1/test-runs/{id}", s.handleGetTestRun)

	// Enterprise Test Suites, Suite Matrix Runs, Standalone HTML Report & CI Webhook Trigger
	s.apiMux.HandleFunc("GET /api/v1/automation/suites", s.handleListTestSuites)
	s.apiMux.HandleFunc("POST /api/v1/automation/suites", s.handleCreateTestSuite)
	s.apiMux.HandleFunc("GET /api/v1/automation/suites/{id}", s.handleGetTestSuite)
	s.apiMux.HandleFunc("PUT /api/v1/automation/suites/{id}", s.handleUpdateTestSuite)
	s.apiMux.HandleFunc("DELETE /api/v1/automation/suites/{id}", s.handleDeleteTestSuite)
	s.apiMux.HandleFunc("POST /api/v1/automation/suites/{id}/run", s.handleRunTestSuite)
	s.apiMux.HandleFunc("GET /api/v1/automation/suite-runs", s.handleListTestSuiteRuns)
	s.apiMux.HandleFunc("GET /api/v1/automation/suite-runs/{id}", s.handleGetTestSuiteRun)
	s.apiMux.HandleFunc("GET /api/v1/automation/suite-runs/{id}/report.html", s.handleGetSuiteRunReportHTML)
	s.apiMux.HandleFunc("POST /api/v1/webhooks/suites/{id}/trigger", s.handleWebhookTriggerSuite)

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
		s.writeAutomationRunError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"runs": runs})
}

func (s *Server) writeAutomationRunError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ee.ErrApprovalRequired):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": err.Error(),
			"code":  "APPROVAL_REQUIRED",
		})
	case errors.Is(err, automation.ErrConcurrencyLimitExceeded):
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": err.Error(),
			"code":  "CONCURRENCY_LIMIT_EXCEEDED",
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

// --- v0.2.0 Enterprise Test Engineering, Bundles, Test Suites, HTML Matrix Reports & CI Webhooks ---

const webhookTokenHeaderName = "X-AeroTest-Webhook-Token"

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	proj, err := st.GetProject(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

type updateProjectHTTPRequest struct {
	Name          *string                     `json:"name"`
	Description   *string                     `json:"description"`
	Variables     *map[string]string          `json:"variables"`
	PopupWatchers *[]protocol.PopupWatcherRule `json:"popupWatchers"`
	Archived      *bool                       `json:"archived"`
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "project id is required")
		return
	}

	cur, err := st.GetProject(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load project")
		return
	}

	var req updateProjectHTTPRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "project name must not be empty")
			return
		}
		cur.Name = trimmed
	}
	if req.Description != nil {
		cur.Description = strings.TrimSpace(*req.Description)
	}
	if req.Variables != nil {
		cur.Variables = *req.Variables
	}
	if req.PopupWatchers != nil {
		watchers := *req.PopupWatchers
		for i := range watchers {
			if strings.TrimSpace(watchers[i].ID) == "" {
				pwID, _ := randomHexID("pw_", 6)
				watchers[i].ID = pwID
			}
		}
		cur.PopupWatchers = watchers
	}
	if req.Archived != nil {
		cur.Archived = *req.Archived
	}
	cur.WorkspaceID = principal.WorkspaceID
	cur.UpdatedAt = time.Now().UnixMilli()

	if err := st.UpdateProject(r.Context(), cur); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := st.GetProject(r.Context(), principal.WorkspaceID, id)
	if err == nil {
		cur = updated
	}
	s.recordAudit(r, principal, "project.update", "project", cur.ID, fmt.Sprintf("name=%s archived=%v", cur.Name, cur.Archived))
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := st.DeleteProject(r.Context(), principal.WorkspaceID, id); err != nil {
		switch {
		case errors.Is(err, store.ErrCannotDeleteDefaultProject):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "project not found")
		default:
			writeError(w, http.StatusInternalServerError, "failed to delete project")
		}
		return
	}
	s.recordAudit(r, principal, "project.delete", "project", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleExportProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "yaml"
	}

	raw, contentType, err := automation.ExportProjectBundle(r.Context(), st, principal.WorkspaceID, id, format)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "project not found")
		case errors.Is(err, automation.ErrInvalidProjectBundle):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to export project bundle")
		}
		return
	}

	ext := "yaml"
	if format == "json" {
		ext = "json"
	}
	safeName := sanitizeDownloadFilename(id)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fmt.Sprintf("%s-bundle.%s", safeName, ext)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

type importProjectEnvelope struct {
	Content string          `json:"content"`
	Bundle  json.RawMessage `json:"bundle"`
	Format  string          `json:"format"`
	Name    string          `json:"name"`
	Project json.RawMessage `json:"project"`
}

func (s *Server) handleImportProject(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "request body must not be empty")
		return
	}

	limited := http.MaxBytesReader(w, r.Body, automation.MaxProjectBundleBytes)
	rawBody, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, automation.ErrProjectBundleTooLarge.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "failed to read import payload")
		return
	}

	format := strings.TrimSpace(r.URL.Query().Get("format"))
	overrideName := strings.TrimSpace(r.URL.Query().Get("name"))
	payloadBytes := rawBody

	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var env importProjectEnvelope
		if json.Unmarshal(trimmed, &env) == nil && len(bytes.TrimSpace(env.Project)) == 0 {
			if strings.TrimSpace(env.Content) != "" {
				payloadBytes = []byte(env.Content)
				if format == "" {
					format = strings.TrimSpace(env.Format)
				}
				if overrideName == "" {
					overrideName = strings.TrimSpace(env.Name)
				}
			} else if len(bytes.TrimSpace(env.Bundle)) > 0 {
				payloadBytes = env.Bundle
				if format == "" {
					format = "json"
				}
				if overrideName == "" {
					overrideName = strings.TrimSpace(env.Name)
				}
			}
		}
	}

	imported, err := automation.ImportProjectBundle(r.Context(), st, principal.WorkspaceID, payloadBytes, format, overrideName)
	if err != nil {
		switch {
		case errors.Is(err, automation.ErrProjectBundleTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		case errors.Is(err, automation.ErrInvalidProjectBundle):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	s.recordAudit(r, principal, "project.import", "project", imported.Project.ID,
		fmt.Sprintf("name=%s cases=%d suites=%d", imported.Project.Name, len(imported.Cases), len(imported.Suites)))
	writeJSON(w, http.StatusCreated, imported)
}

type cloneTestCaseHTTPRequest struct {
	Name      string `json:"name"`
	Folder    string `json:"folder"`
	ProjectID string `json:"projectId"`
}

func (s *Server) handleCloneTestCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	srcID := strings.TrimSpace(r.PathValue("id"))
	if srcID == "" {
		writeError(w, http.StatusBadRequest, "test case id is required")
		return
	}

	src, err := st.GetTestCase(r.Context(), principal.WorkspaceID, srcID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test case not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load source test case")
		return
	}

	var req cloneTestCaseHTTPRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	newID, err := randomHexID("tc_", 8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate cloned test case id")
		return
	}

	cloned := src
	cloned.ID = newID
	cloned.WorkspaceID = principal.WorkspaceID
	if name := strings.TrimSpace(req.Name); name != "" {
		cloned.Name = name
	} else {
		cloned.Name = src.Name + " (副本)"
	}
	if folder := strings.TrimSpace(req.Folder); folder != "" {
		cloned.Folder = folder
	}
	if targetProj := strings.TrimSpace(req.ProjectID); targetProj != "" && targetProj != src.ProjectID {
		if _, pErr := st.GetProject(r.Context(), principal.WorkspaceID, targetProj); pErr != nil {
			if errors.Is(pErr, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "target project not found")
				return
			}
			writeError(w, http.StatusInternalServerError, "failed to check target project")
			return
		}
		cloned.ProjectID = targetProj
	}

	clonedSteps := make([]protocol.TestStep, len(src.Steps))
	copy(clonedSteps, src.Steps)
	for i := range clonedSteps {
		clonedSteps[i].ID = fmt.Sprintf("step_%d", i+1)
		clonedSteps[i].Order = i + 1
	}
	cloned.Steps = clonedSteps
	now := time.Now().UnixMilli()
	cloned.CreatedAt = now
	cloned.UpdatedAt = now

	if err := st.CreateOrUpdateTestCase(r.Context(), cloned); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if saved, gErr := st.GetTestCase(r.Context(), principal.WorkspaceID, cloned.ID); gErr == nil {
		cloned = saved
	}
	writeJSON(w, http.StatusCreated, cloned)
}

// --- Test Suites & Matrix Suite Runs Handlers ---

func sanitizeSuiteForPrincipal(suite protocol.TestSuite, principal auth.Principal) protocol.TestSuite {
	if !ee.CheckPermission(principal.Role, ee.PermCaseWrite) {
		suite.WebhookToken = ""
	}
	return suite
}

func (s *Server) handleListTestSuites(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	suites, err := st.ListTestSuites(r.Context(), principal.WorkspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list test suites")
		return
	}
	if suites == nil {
		suites = []protocol.TestSuite{}
	}
	for i := range suites {
		suites[i] = sanitizeSuiteForPrincipal(suites[i], principal)
	}
	writeJSON(w, http.StatusOK, map[string]any{"suites": suites})
}

func (s *Server) handleCreateTestSuite(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}

	var suite protocol.TestSuite
	if err := decodeJSONBody(w, r, &suite); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	suite.Name = strings.TrimSpace(suite.Name)
	if suite.Name == "" {
		writeError(w, http.StatusBadRequest, "test suite name is required")
		return
	}
	if strings.TrimSpace(suite.ID) == "" {
		id, err := randomHexID("suite_", 8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate test suite id")
			return
		}
		suite.ID = id
	}
	if strings.TrimSpace(suite.ProjectID) == "" {
		suite.ProjectID = protocol.DefaultProjectID
	}
	if strings.TrimSpace(suite.WebhookToken) == "" {
		tok, err := automation.GenerateWebhookToken()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to generate webhook token")
			return
		}
		suite.WebhookToken = tok
	}
	if suite.CaseIDs == nil {
		suite.CaseIDs = []string{}
	}
	now := time.Now().UnixMilli()
	suite.WorkspaceID = principal.WorkspaceID
	suite.CreatedAt = now
	suite.UpdatedAt = now

	if err := st.CreateOrUpdateTestSuite(r.Context(), suite); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if saved, err := st.GetTestSuite(r.Context(), principal.WorkspaceID, suite.ID); err == nil {
		suite = saved
	}
	s.recordAudit(r, principal, "suite.create", "test_suite", suite.ID, "name="+suite.Name)
	writeJSON(w, http.StatusCreated, suite)
}

func (s *Server) handleGetTestSuite(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	suite, err := st.GetTestSuite(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load test suite")
		return
	}
	writeJSON(w, http.StatusOK, sanitizeSuiteForPrincipal(suite, principal))
}

func (s *Server) handleUpdateTestSuite(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "test suite id is required")
		return
	}

	existing, err := st.GetTestSuite(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load test suite")
		return
	}

	var suite protocol.TestSuite
	if err := decodeJSONBody(w, r, &suite); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	suite.ID = id
	suite.WorkspaceID = principal.WorkspaceID
	suite.Name = strings.TrimSpace(suite.Name)
	if suite.Name == "" {
		suite.Name = existing.Name
	}
	if strings.TrimSpace(suite.ProjectID) == "" {
		suite.ProjectID = existing.ProjectID
	}
	if suite.CaseIDs == nil {
		suite.CaseIDs = existing.CaseIDs
	}

	regen := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("regenerateToken")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("regenerateToken")) == "1"
	if regen {
		tok, tokErr := automation.GenerateWebhookToken()
		if tokErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to regenerate webhook token")
			return
		}
		suite.WebhookToken = tok
	} else if strings.TrimSpace(suite.WebhookToken) == "" {
		if strings.TrimSpace(existing.WebhookToken) != "" {
			suite.WebhookToken = existing.WebhookToken
		} else {
			tok, _ := automation.GenerateWebhookToken()
			suite.WebhookToken = tok
		}
	}

	suite.CreatedAt = existing.CreatedAt
	suite.UpdatedAt = time.Now().UnixMilli()

	if err := st.CreateOrUpdateTestSuite(r.Context(), suite); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if saved, gErr := st.GetTestSuite(r.Context(), principal.WorkspaceID, id); gErr == nil {
		suite = saved
	}
	s.recordAudit(r, principal, "suite.update", "test_suite", suite.ID, fmt.Sprintf("name=%s regenToken=%v", suite.Name, regen))
	writeJSON(w, http.StatusOK, suite)
}

func (s *Server) handleDeleteTestSuite(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := st.DeleteTestSuite(r.Context(), principal.WorkspaceID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete test suite")
		return
	}
	s.recordAudit(r, principal, "suite.delete", "test_suite", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type runTestSuiteHTTPRequest struct {
	DeviceSerials []string `json:"deviceSerials"`
	Serials       []string `json:"serials"`
	Serial        string   `json:"serial,omitempty"`
}

func (s *Server) handleRunTestSuite(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if s.runner == nil {
		writeError(w, http.StatusServiceUnavailable, "automation runner is not configured")
		return
	}

	suiteID := strings.TrimSpace(r.PathValue("id"))
	if suiteID == "" {
		writeError(w, http.StatusBadRequest, "test suite id is required")
		return
	}

	var req runTestSuiteHTTPRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	serials := req.DeviceSerials
	if len(serials) == 0 {
		serials = req.Serials
	}
	if len(serials) == 0 && strings.TrimSpace(req.Serial) != "" {
		serials = []string{req.Serial}
	}
	if len(serials) == 0 {
		writeError(w, http.StatusBadRequest, "deviceSerials array must contain at least one device serial")
		return
	}

	ctx := auth.ContextWithPrincipal(r.Context(), principal)
	sr, err := s.runner.StartSuiteRunInWorkspace(ctx, principal.WorkspaceID, suiteID, serials, "manual")
	if err != nil {
		s.writeAutomationRunError(w, err)
		return
	}

	s.recordAudit(r, principal, "suite.run", "test_suite_run", sr.ID, fmt.Sprintf("suiteId=%s devices=%d", suiteID, len(sr.DeviceSerials)))
	writeJSON(w, http.StatusCreated, sr)
}

func (s *Server) handleListTestSuiteRuns(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	suiteID := strings.TrimSpace(r.URL.Query().Get("suiteId"))
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))

	runs, err := st.ListTestSuiteRuns(r.Context(), principal.WorkspaceID, projectID, suiteID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list test suite runs")
		return
	}
	if runs == nil {
		runs = []protocol.TestSuiteRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"suiteRuns": runs})
}

func (s *Server) handleGetTestSuiteRun(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	sr, err := st.GetTestSuiteRun(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite run not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to query test suite run")
		return
	}
	writeJSON(w, http.StatusOK, sr)
}

func (s *Server) handleGetSuiteRunReportHTML(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	htmlBytes, err := automation.RenderSuiteRunHTML(r.Context(), st, principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "test suite run not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to render HTML report")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(htmlBytes)
}

// --- Public CI Webhook Trigger (POST /api/v1/webhooks/suites/{id}/trigger) ---

type webhookTriggerSuiteRequest struct {
	DeviceSerials []string `json:"deviceSerials"`
	Serials       []string `json:"serials"`
	Platform      string   `json:"platform,omitempty"`
	MaxDevices    int      `json:"maxDevices,omitempty"`
}

func verifyWebhookTokenConstantTime(expected, provided string) bool {
	exp := strings.TrimSpace(expected)
	prov := strings.TrimSpace(provided)
	expHash := sha256.Sum256([]byte(exp))
	provHash := sha256.Sum256([]byte(prov))
	hashMatch := subtle.ConstantTimeCompare(expHash[:], provHash[:]) == 1
	lenMatch := len(exp) > 0 && subtle.ConstantTimeEq(int32(len(exp)), int32(len(prov))) == 1
	if !lenMatch {
		return false
	}
	return hashMatch && subtle.ConstantTimeCompare([]byte(exp), []byte(prov)) == 1
}

func (s *Server) handleWebhookTriggerSuite(w http.ResponseWriter, r *http.Request) {
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	if s.runner == nil {
		writeError(w, http.StatusServiceUnavailable, "automation runner is not configured")
		return
	}

	suiteID := strings.TrimSpace(r.PathValue("id"))
	providedToken := strings.TrimSpace(r.Header.Get(webhookTokenHeaderName))
	if providedToken == "" && r.URL != nil {
		providedToken = strings.TrimSpace(r.URL.Query().Get("token"))
	}

	suite, err := st.GetTestSuiteByIDGlobal(r.Context(), suiteID)
	if err != nil {
		_ = verifyWebhookTokenConstantTime("dummy_00000000000000000000000000000000", providedToken)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "invalid webhook token or suite")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to query test suite")
		return
	}

	if !verifyWebhookTokenConstantTime(suite.WebhookToken, providedToken) {
		writeError(w, http.StatusUnauthorized, "invalid webhook token")
		return
	}

	var req webhookTriggerSuiteRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	workspaceID := strings.TrimSpace(suite.WorkspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}

	serials := req.DeviceSerials
	if len(serials) == 0 {
		serials = req.Serials
	}

	// Query workspace concurrency limit when EE manager is configured so auto-selection respects available slots.
	maxConc := 0
	if s.ee != nil {
		if usage, bErr := s.ee.GetBillingUsage(r.Context(), workspaceID); bErr == nil && usage.MaxConcurrentRuns > 0 {
			maxConc = usage.MaxConcurrentRuns
		}
	}

	if len(serials) == 0 {
		wantPlatform := strings.ToLower(strings.TrimSpace(req.Platform))
		allDevs := s.hub.ListDevices(workspaceID)
		for _, d := range allDevs {
			if d.State != protocol.DeviceStateIdle || d.Lease != nil {
				continue
			}
			if wantPlatform != "" && !strings.EqualFold(d.EffectivePlatform(), wantPlatform) {
				continue
			}
			serials = append(serials, d.Serial)
		}
		if len(serials) == 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "no online IDLE devices available in workspace",
				"code":  "NO_IDLE_DEVICES",
			})
			return
		}
		if req.MaxDevices > 0 && len(serials) > req.MaxDevices {
			serials = serials[:req.MaxDevices]
		}
		if maxConc > 0 {
			avail := maxConc - s.runner.ActiveDeviceRuns(workspaceID)
			if avail <= 0 {
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error": automation.ErrConcurrencyLimitExceeded.Error(),
					"code":  "CONCURRENCY_LIMIT_EXCEEDED",
				})
				return
			}
			if len(serials) > avail {
				serials = serials[:avail]
			}
		}
	} else {
		// Never allow unauthenticated/CI webhook runs to disturb an active human remote-control session.
		for _, rawSer := range serials {
			ser := strings.TrimSpace(rawSer)
			if ser == "" {
				continue
			}
			if dev, exists := s.hub.GetDevice(workspaceID, ser); exists && dev.State == protocol.DeviceStateBusy {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error": fmt.Sprintf("device %q is currently busy in an interactive session", ser),
					"code":  "DEVICE_BUSY",
				})
				return
			}
		}
	}

	webhookPrincipal := auth.Principal{
		UserID:      "system:ci-webhook",
		Username:    "ci-webhook",
		Role:        string(protocol.RoleWorkspaceAdmin),
		WorkspaceID: workspaceID,
	}
	ctx := auth.ContextWithPrincipal(r.Context(), webhookPrincipal)
	sr, err := s.runner.StartSuiteRunInWorkspace(ctx, workspaceID, suite.ID, serials, "webhook")
	if err != nil {
		s.writeAutomationRunError(w, err)
		return
	}

	s.recordAudit(r, webhookPrincipal, "suite.webhook.trigger", "test_suite_run", sr.ID,
		fmt.Sprintf("suiteId=%s devices=%d", suite.ID, len(sr.DeviceSerials)))
	writeJSON(w, http.StatusAccepted, sr)
}

func sanitizeDownloadFilename(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < 48; i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "project"
	}
	return b.String()
}
