package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/harness"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	connectorSecretPlaceholder = "********"
	sseKeepaliveInterval       = 15 * time.Second
	harnessHeadlessLeaseIdle   = 10 * time.Minute
)

func (s *Server) registerV030Routes() {
	// Agentic Harness REST & SSE
	s.apiMux.HandleFunc("GET /api/v1/harness/presets", s.handleHarnessListPresets)
	s.apiMux.HandleFunc("GET /api/v1/harness/sessions", s.handleHarnessListSessions)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions", s.handleHarnessStartSession)
	s.apiMux.HandleFunc("GET /api/v1/harness/sessions/{id}", s.handleHarnessGetSession)
	s.apiMux.HandleFunc("GET /api/v1/harness/sessions/{id}/events", s.handleHarnessSessionEvents)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions/{id}/steer", s.handleHarnessSteerSession)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions/{id}/pause", s.handleHarnessPauseSession)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions/{id}/resume", s.handleHarnessResumeSession)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions/{id}/cancel", s.handleHarnessCancelSession)
	s.apiMux.HandleFunc("POST /api/v1/harness/sessions/{id}/export-case", s.handleHarnessExportCase)

	// Outbound MCP Profile
	s.apiMux.HandleFunc("GET /api/v1/mcp/profile", s.handleGetMCPProfile)
	s.apiMux.HandleFunc("PUT /api/v1/mcp/profile", s.handleUpdateMCPProfile)

	// Inbound External MCP Connectors
	s.apiMux.HandleFunc("GET /api/v1/mcp/connectors", s.handleListMCPConnectors)
	s.apiMux.HandleFunc("POST /api/v1/mcp/connectors", s.handleCreateMCPConnector)
	s.apiMux.HandleFunc("PUT /api/v1/mcp/connectors/{id}", s.handleUpdateMCPConnector)
	s.apiMux.HandleFunc("DELETE /api/v1/mcp/connectors/{id}", s.handleDeleteMCPConnector)
	s.apiMux.HandleFunc("POST /api/v1/mcp/connectors/{id}/sync", s.handleSyncMCPConnector)

	// Zero-Compile Pluggable Plugins
	s.apiMux.HandleFunc("GET /api/v1/plugins", s.handleListPlugins)
	s.apiMux.HandleFunc("POST /api/v1/plugins", s.handleInstallPlugin)
	s.apiMux.HandleFunc("PATCH /api/v1/plugins/{id}", s.handleTogglePlugin)
	s.apiMux.HandleFunc("DELETE /api/v1/plugins/{id}", s.handleUninstallPlugin)
	s.apiMux.HandleFunc("POST /api/v1/plugins/reload", s.handleReloadPlugins)
	s.apiMux.HandleFunc("POST /api/v1/plugins/{id}/test-tool", s.handleTestPluginTool)
}

// --- harnessDeviceOps bridges harness.DeviceOps -> Hub & Agent ControlSender ---

type harnessDeviceOps struct {
	server *Server
	ctrl   *hubDeviceController
}

var _ harness.DeviceOps = (*harnessDeviceOps)(nil)

func (h *harnessDeviceOps) GetDevice(_ context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error) {
	dev, ok := h.server.hub.GetDevice(workspaceID, serial)
	if !ok {
		return protocol.DeviceSnapshot{}, hub.ErrDeviceNotFound
	}
	return dev, nil
}

func (h *harnessDeviceOps) AcquireHeadlessLease(
	ctx context.Context,
	workspaceID, serial, ownerUserID, ownerName, ownerRole string,
) (string, error) {
	sess, _, err := h.server.hub.AcquireLease(ctx, hub.AcquireLeaseReq{
		WorkspaceID:     workspaceID,
		Serial:          serial,
		OwnerUserID:     ownerUserID,
		OwnerName:       ownerName,
		OwnerRole:       ownerRole,
		QualityPreset:   protocol.QualityHD,
		MaxIdleOverride: harnessHeadlessLeaseIdle,
	})
	if err != nil {
		if errors.Is(err, hub.ErrDeviceBusy) {
			return "", harness.ErrDeviceBusy
		}
		return "", err
	}
	return sess.SessionID, nil
}

func (h *harnessDeviceOps) ReleaseHeadlessLease(_ context.Context, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return nil
	}
	released, sess, ctrlSender, err := h.server.hub.ReleaseSessionByUser(sessionID, auth.Principal{Role: "admin"})
	if err != nil || !released {
		return err
	}
	if h.server.webrtc != nil {
		h.server.webrtc.CloseSession(sess.SessionID)
	}
	h.server.settleSessionDeviceUsage(sess.WorkspaceID, sess.SessionID, sess.AcquiredAt)
	h.server.stopAgentSession(ctrlSender, sess.SessionID, "harness_finished")
	return nil
}

func (h *harnessDeviceOps) DumpUI(ctx context.Context, workspaceID, serial string) (protocol.UIHierarchyResult, error) {
	dev, ctrlSender, err := h.resolveOnlineSender(workspaceID, serial)
	if err != nil {
		return protocol.UIHierarchyResult{}, err
	}
	if dev.Lease != nil && dev.Lease.SessionID != "" {
		h.server.hub.TouchLease(dev.Lease.SessionID)
	}
	ack, sendErr := h.server.sendDeviceControlCommand(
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

func (h *harnessDeviceOps) CaptureScreenshotBase64(ctx context.Context, workspaceID, serial string) (string, error) {
	dev, ctrlSender, err := h.resolveOnlineSender(workspaceID, serial)
	if err != nil {
		return "", err
	}
	ack, sendErr := h.server.sendDeviceControlCommand(
		ctx,
		ctrlSender,
		phase2AutomationActionTimeout,
		protocol.CtrlAutomationAction,
		protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionScreenshot,
		},
	)
	if sendErr != nil || !ack.OK {
		return "", sendErr
	}
	res, decErr := protocol.DecodeControlAckData[protocol.AutomationActionResult](ack)
	if decErr != nil {
		return "", decErr
	}
	rawStr := strings.TrimSpace(res.ScreenshotBase64)
	if rawStr != "" {
		if idx := strings.Index(rawStr, ","); idx >= 0 && strings.HasPrefix(rawStr, "data:") {
			rawStr = rawStr[idx+1:]
		}
		if imgBytes, bErr := base64.StdEncoding.DecodeString(rawStr); bErr == nil && len(imgBytes) > 0 {
			_, _ = h.server.StoreDevicePreview(workspaceID, dev.Serial, imgBytes)
		}
	}
	return res.ScreenshotBase64, nil
}

func (h *harnessDeviceOps) ExecuteStep(
	ctx context.Context,
	workspaceID, serial string,
	step protocol.TestStep,
) (string, error) {
	dev, ctrlSender, err := h.resolveOnlineSender(workspaceID, serial)
	if err != nil {
		return "", err
	}
	if dev.Lease != nil && dev.Lease.SessionID != "" {
		h.server.hub.TouchLease(dev.Lease.SessionID)
	}

	switch step.Type {
	case protocol.StepLaunchApp:
		ack, sErr := h.server.sendDeviceControlCommand(ctx, ctrlSender, phase2AutomationActionTimeout, protocol.CtrlAppLaunch, protocol.AppPackagePayload{
			Serial:      dev.Serial,
			PackageName: step.PackageName,
		})
		if sErr != nil {
			return "", sErr
		}
		if !ack.OK {
			return "", errors.New(firstNonEmptyMsg(ack.Error, "launch app failed"))
		}
		return "launched " + step.PackageName, nil

	case protocol.StepStopApp:
		ack, sErr := h.server.sendDeviceControlCommand(ctx, ctrlSender, phase2AutomationActionTimeout, protocol.CtrlAppStop, protocol.AppPackagePayload{
			Serial:      dev.Serial,
			PackageName: step.PackageName,
		})
		if sErr != nil {
			return "", sErr
		}
		if !ack.OK {
			return "", errors.New(firstNonEmptyMsg(ack.Error, "stop app failed"))
		}
		return "stopped " + step.PackageName, nil

	case protocol.StepWaitMs:
		dur := step.DurationMs
		if dur <= 0 {
			dur = 500
		} else if dur > 10000 {
			dur = 10000
		}
		timer := time.NewTimer(time.Duration(dur) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
		return fmt.Sprintf("waited %dms", dur), nil

	case protocol.StepTap:
		nx, ny := 0.5, 0.5
		if step.Target != nil {
			nx, ny = step.Target.NormX, step.Target.NormY
		}
		px, py := normToPixels(nx, ny, dev.Width, dev.Height)
		return h.sendAutomationAction(ctx, ctrlSender, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionTap,
			X:      px,
			Y:      py,
		})

	case protocol.StepSwipe:
		sx, sy := 0.5, 0.8
		if step.Target != nil {
			sx, sy = step.Target.NormX, step.Target.NormY
		}
		px1, py1 := normToPixels(sx, sy, dev.Width, dev.Height)
		px2, py2 := normToPixels(step.EndNormX, step.EndNormY, dev.Width, dev.Height)
		return h.sendAutomationAction(ctx, ctrlSender, protocol.AutomationActionPayload{
			Serial:     dev.Serial,
			Action:     protocol.AutomationActionSwipe,
			X:          px1,
			Y:          py1,
			EndX:       px2,
			EndY:       py2,
			DurationMs: step.DurationMs,
		})

	case protocol.StepInputText:
		if step.Target != nil && (step.Target.NormX > 0 || step.Target.NormY > 0) {
			px, py := normToPixels(step.Target.NormX, step.Target.NormY, dev.Width, dev.Height)
			_, _ = h.sendAutomationAction(ctx, ctrlSender, protocol.AutomationActionPayload{
				Serial: dev.Serial,
				Action: protocol.AutomationActionTap,
				X:      px,
				Y:      py,
			})
		}
		return h.sendAutomationAction(ctx, ctrlSender, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionInputText,
			Text:   step.Text,
		})

	case protocol.StepKeyEvent:
		return h.sendAutomationAction(ctx, ctrlSender, protocol.AutomationActionPayload{
			Serial:  dev.Serial,
			Action:  protocol.AutomationActionKeyEvent,
			KeyCode: step.KeyCode,
		})

	default:
		return "", fmt.Errorf("unsupported harness step type %q", step.Type)
	}
}

func normToPixels(nx, ny float64, width, height int) (int, int) {
	if width <= 0 {
		width = 1080
	}
	if height <= 0 {
		height = 2400
	}
	if nx > 1 || ny > 1 {
		return int(nx), int(ny)
	}
	return int(nx * float64(width)), int(ny * float64(height))
}

func (h *harnessDeviceOps) sendAutomationAction(
	ctx context.Context,
	ctrlSender hub.ControlSender,
	payload protocol.AutomationActionPayload,
) (string, error) {
	ack, err := h.server.sendDeviceControlCommand(ctx, ctrlSender, phase2AutomationActionTimeout, protocol.CtrlAutomationAction, payload)
	if err != nil {
		return "", err
	}
	if !ack.OK {
		return "", errors.New(firstNonEmptyMsg(ack.Error, "device automation action failed"))
	}
	return fmt.Sprintf("executed %s", payload.Action), nil
}

func (h *harnessDeviceOps) ReadRecentErrorLogs(
	ctx context.Context,
	workspaceID, serial string,
	maxLines int,
) ([]string, error) {
	dev, ctrlSender, err := h.resolveOnlineSender(workspaceID, serial)
	if err != nil {
		return nil, err
	}
	if maxLines <= 0 {
		maxLines = 100
	}
	ack, sendErr := h.server.sendDeviceControlCommand(
		ctx,
		ctrlSender,
		m2UIDumpTimeout,
		protocol.CtrlLogcatDump,
		protocol.LogcatDumpPayload{
			Serial: dev.Serial,
			Lines:  maxLines,
		},
	)
	if sendErr != nil {
		return nil, sendErr
	}
	if !ack.OK {
		return nil, errors.New(firstNonEmptyMsg(ack.Error, "failed to read device logs"))
	}
	res, decErr := protocol.DecodeControlAckData[protocol.LogcatDumpResult](ack)
	if decErr != nil {
		return nil, decErr
	}
	return res.Lines, nil
}

func (h *harnessDeviceOps) resolveOnlineSender(workspaceID, serial string) (protocol.DeviceSnapshot, hub.ControlSender, error) {
	dev, ok := h.server.hub.GetDevice(workspaceID, serial)
	if !ok {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceNotFound
	}
	if dev.State == protocol.DeviceStateOffline {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceOffline
	}
	ctrlSender, ok := h.server.hub.AgentControlSender(dev.AgentID)
	if !ok {
		return protocol.DeviceSnapshot{}, nil, hub.ErrDeviceOffline
	}
	return dev, ctrlSender, nil
}

// --- Agentic Harness HTTP & SSE Handlers ---

func (s *Server) handleHarnessListPresets(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	presets, err := s.harness.ListPresets(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": presets})
}

func (s *Server) handleHarnessListSessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	sessions := s.harness.ListSessions(principal.WorkspaceID, limit)
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleHarnessStartSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req harness.StartSessionRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.WorkspaceID = principal.WorkspaceID
	req.CallerUserID = principal.UserID
	req.CallerName = principal.Username
	req.CallerRole = principal.Role

	sess, err := s.harness.StartSession(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, harness.ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, harness.ErrDeviceBusy):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(),
				"code":  "DEVICE_BUSY",
			})
		case errors.Is(err, harness.ErrDeviceOffline), errors.Is(err, hub.ErrDeviceOffline):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, hub.ErrDeviceNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.recordAudit(r, principal, "harness.session.start", "device", sess.PrimarySerial, fmt.Sprintf("sessionId=%s preset=%s", sess.ID, sess.PresetID))
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleHarnessGetSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	sess, err := s.harness.GetSession(principal.WorkspaceID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, harness.ErrSessionNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleHarnessSessionEvents(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	initial, ch, unsub, err := s.harness.SubscribeEvents(principal.WorkspaceID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, harness.ErrSessionNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE := func(ev protocol.HarnessEvent) bool {
		raw, mErr := json.Marshal(ev)
		if mErr != nil {
			return false
		}
		if _, wErr := fmt.Fprintf(w, "data: %s\n\n", raw); wErr != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !writeSSE(initial) {
		return
	}
	if initial.Session != nil && isHarnessTerminal(initial.Session.Status) {
		return
	}

	ticker := time.NewTicker(sseKeepaliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCtx.Done():
			return
		case <-ticker.C:
			if _, wErr := io.WriteString(w, ": ping\n\n"); wErr != nil {
				return
			}
			flusher.Flush()
		case ev := <-ch:
			if !writeSSE(ev) {
				return
			}
			if ev.Session != nil && isHarnessTerminal(ev.Session.Status) {
				return
			}
		}
	}
}

func isHarnessTerminal(st protocol.HarnessSessionStatus) bool {
	return st == protocol.HarnessStatusCompleted ||
		st == protocol.HarnessStatusFailed ||
		st == protocol.HarnessStatusCancelled
}

func (s *Server) handleHarnessSteerSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req struct {
		Instruction string `json:"instruction"`
		AutoResume  *bool  `json:"autoResume"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	autoResume := true
	if req.AutoResume != nil {
		autoResume = *req.AutoResume
	}
	sess, err := s.harness.SteerSession(principal.WorkspaceID, r.PathValue("id"), req.Instruction, autoResume)
	if err != nil {
		writeHarnessControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleHarnessPauseSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	sess, err := s.harness.PauseSession(principal.WorkspaceID, r.PathValue("id"))
	if err != nil {
		writeHarnessControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleHarnessResumeSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	sess, err := s.harness.ResumeSession(principal.WorkspaceID, r.PathValue("id"))
	if err != nil {
		writeHarnessControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleHarnessCancelSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	sess, err := s.harness.CancelSession(principal.WorkspaceID, r.PathValue("id"))
	if err != nil {
		writeHarnessControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleHarnessExportCase(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var req struct {
		ProjectID string `json:"projectId"`
		Name      string `json:"name"`
	}
	_ = decodeJSONBody(w, r, &req) // optional body
	tc, err := s.harness.ExportToTestCase(r.Context(), principal.WorkspaceID, r.PathValue("id"), req.ProjectID, req.Name)
	if err != nil {
		writeHarnessControlError(w, err)
		return
	}
	s.recordAudit(r, principal, "harness.session.export_case", "test_case", tc.ID, "name="+tc.Name)
	writeJSON(w, http.StatusCreated, tc)
}

func writeHarnessControlError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harness.ErrSessionNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, harness.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, harness.ErrInvalidState):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// --- Outbound MCP Profile Handlers ---

func (s *Server) handleGetMCPProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	profile, err := st.GetMCPOutboundProfile(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load MCP outbound profile")
		return
	}
	profile.Mode = protocol.NormalizeMCPProfileMode(string(profile.Mode))
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleUpdateMCPProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	var req protocol.MCPOutboundProfile
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.WorkspaceID = principal.WorkspaceID
	req.Mode = protocol.NormalizeMCPProfileMode(string(req.Mode))
	req.UpdatedAt = time.Now().UnixMilli()
	if err := st.UpsertMCPOutboundProfile(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, principal, "mcp.profile.update", "workspace", principal.WorkspaceID, fmt.Sprintf("mode=%s exposePluginTools=%t", req.Mode, req.ExposePluginTools))
	writeJSON(w, http.StatusOK, req)
}

// --- Inbound External MCP Connectors Handlers ---

func isSensitiveHeaderOrEnvKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	if lower == "authorization" || lower == "cookie" || lower == "proxy-authorization" {
		return true
	}
	for _, needle := range []string{"token", "key", "secret", "password", "passwd", "credential"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func redactConnectorSecrets(conn protocol.ExternalMCPConnector) protocol.ExternalMCPConnector {
	if len(conn.Headers) > 0 {
		h := make(map[string]string, len(conn.Headers))
		for k, v := range conn.Headers {
			if isSensitiveHeaderOrEnvKey(k) && v != "" {
				h[k] = connectorSecretPlaceholder
			} else {
				h[k] = v
			}
		}
		conn.Headers = h
	}
	if len(conn.Env) > 0 {
		env := make(map[string]string, len(conn.Env))
		for k, v := range conn.Env {
			if isSensitiveHeaderOrEnvKey(k) && v != "" {
				env[k] = connectorSecretPlaceholder
			} else {
				env[k] = v
			}
		}
		conn.Env = env
	}
	return conn
}

func mergePreservedSecrets(existing, incoming map[string]string) map[string]string {
	if len(incoming) == 0 {
		return nil
	}
	out := make(map[string]string, len(incoming))
	for k, v := range incoming {
		if v == connectorSecretPlaceholder && existing != nil {
			if orig, ok := existing[k]; ok {
				out[k] = orig
				continue
			}
		}
		out[k] = v
	}
	return out
}

func (s *Server) handleListMCPConnectors(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	list, err := st.ListExternalMCPConnectors(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]protocol.ExternalMCPConnector, 0, len(list))
	for _, item := range list {
		out = append(out, redactConnectorSecrets(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"connectors": out,
		"allowStdio": s.mcpConnectors != nil && s.mcpConnectors.AllowStdio(),
	})
}

func (s *Server) handleCreateMCPConnector(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	var req protocol.ExternalMCPConnector
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.WorkspaceID = principal.WorkspaceID
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		req.ID, _ = randomHexID("mcpc_", 6)
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "connector name is required")
		return
	}
	if req.Transport == "" {
		req.Transport = protocol.ExternalMCPTransportHTTP
	}
	if req.Transport == protocol.ExternalMCPTransportStdio && (s.mcpConnectors == nil || !s.mcpConnectors.AllowStdio()) {
		writeError(w, http.StatusForbidden, mcp.ErrStdioConnectorsDisabled.Error())
		return
	}
	if req.Transport == protocol.ExternalMCPTransportHTTP {
		if _, err := plugins.ValidateOutboundHTTPURL(req.EndpointURL); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	nowMs := time.Now().UnixMilli()
	req.CreatedAt = nowMs
	req.UpdatedAt = nowMs
	if err := st.UpsertExternalMCPConnector(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, principal, "mcp.connector.create", "mcp_connector", req.ID, "name="+req.Name)
	writeJSON(w, http.StatusCreated, redactConnectorSecrets(req))
}

func (s *Server) handleUpdateMCPConnector(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	existing, err := st.GetExternalMCPConnector(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "external MCP connector not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req protocol.ExternalMCPConnector
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = existing.ID
	req.WorkspaceID = principal.WorkspaceID
	if strings.TrimSpace(req.Name) == "" {
		req.Name = existing.Name
	}
	if req.Transport == "" {
		req.Transport = existing.Transport
	}
	if req.Transport == protocol.ExternalMCPTransportStdio && (s.mcpConnectors == nil || !s.mcpConnectors.AllowStdio()) {
		writeError(w, http.StatusForbidden, mcp.ErrStdioConnectorsDisabled.Error())
		return
	}
	if req.Transport == protocol.ExternalMCPTransportHTTP {
		if _, err := plugins.ValidateOutboundHTTPURL(req.EndpointURL); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	req.Headers = mergePreservedSecrets(existing.Headers, req.Headers)
	req.Env = mergePreservedSecrets(existing.Env, req.Env)
	req.CachedTools = existing.CachedTools
	req.LastSyncAt = existing.LastSyncAt
	req.LastError = existing.LastError
	req.CreatedAt = existing.CreatedAt
	req.UpdatedAt = time.Now().UnixMilli()

	if err := st.UpsertExternalMCPConnector(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, principal, "mcp.connector.update", "mcp_connector", req.ID, "name="+req.Name)
	writeJSON(w, http.StatusOK, redactConnectorSecrets(req))
}

func (s *Server) handleDeleteMCPConnector(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	st, ok := s.requireStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := st.DeleteExternalMCPConnector(r.Context(), principal.WorkspaceID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "external MCP connector not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, principal, "mcp.connector.delete", "mcp_connector", id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleSyncMCPConnector(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	updated, err := s.mcpConnectors.SyncConnector(r.Context(), principal.WorkspaceID, id)
	if err != nil {
		switch {
		case errors.Is(err, mcp.ErrConnectorNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, mcp.ErrStdioConnectorsDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error":     err.Error(),
				"connector": redactConnectorSecrets(updated),
			})
		}
		return
	}
	s.recordAudit(r, principal, "mcp.connector.sync", "mcp_connector", id, fmt.Sprintf("tools=%d", len(updated.CachedTools)))
	writeJSON(w, http.StatusOK, redactConnectorSecrets(updated))
}

// --- Zero-Compile Pluggable Plugins Handlers ---

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	list, err := s.plugins.ListPlugins(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugins":            list,
		"allowScriptPlugins": s.plugins.AllowScriptPlugins(),
	})
}

func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read plugin manifest payload")
		return
	}
	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) == 0 {
		writeError(w, http.StatusBadRequest, "plugin manifest body must not be empty")
		return
	}

	rawManifest := trimmed
	var wrapper struct {
		Manifest string `json:"manifest"`
	}
	if json.Unmarshal(trimmed, &wrapper) == nil && strings.TrimSpace(wrapper.Manifest) != "" {
		rawManifest = []byte(wrapper.Manifest)
	}

	rec, err := s.plugins.InstallManifest(r.Context(), principal.WorkspaceID, rawManifest)
	if err != nil {
		switch {
		case errors.Is(err, plugins.ErrScriptPluginDiskOnly), errors.Is(err, plugins.ErrScriptPluginsDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, plugins.ErrCannotOverwriteDiskPlugin):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	s.recordAudit(r, principal, "plugin.install", "plugin", rec.PluginID, "kind="+string(rec.Manifest.Kind))
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleTogglePlugin(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("id"))
	rec, err := s.plugins.SetPluginEnabled(r.Context(), principal.WorkspaceID, pluginID, req.Enabled)
	if err != nil {
		switch {
		case errors.Is(err, plugins.ErrPluginNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, plugins.ErrScriptPluginsDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.recordAudit(r, principal, "plugin.toggle", "plugin", pluginID, fmt.Sprintf("enabled=%t", req.Enabled))
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleUninstallPlugin(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("id"))
	if err := s.plugins.UninstallPlugin(r.Context(), principal.WorkspaceID, pluginID); err != nil {
		switch {
		case errors.Is(err, plugins.ErrPluginNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, plugins.ErrCannotUninstallDiskPlugin):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.recordAudit(r, principal, "plugin.uninstall", "plugin", pluginID, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": pluginID})
}

func (s *Server) handleReloadPlugins(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	if err := s.plugins.ReloadDiskPlugins(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list, err := s.plugins.ListPlugins(r.Context(), principal.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, principal, "plugin.reload", "workspace", principal.WorkspaceID, fmt.Sprintf("count=%d", len(list)))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"plugins":            list,
		"allowScriptPlugins": s.plugins.AllowScriptPlugins(),
	})
}

func (s *Server) handleTestPluginTool(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !ee.IsWorkspaceAdminRole(principal.Role) {
		writeError(w, http.StatusForbidden, "forbidden: workspace admin role required")
		return
	}
	var req struct {
		ToolName  string         `json:"toolName"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.ToolName) == "" {
		writeError(w, http.StatusBadRequest, "toolName is required")
		return
	}
	pluginID := strings.TrimSpace(r.PathValue("id"))
	ops := &harnessDeviceOps{server: s}
	stepExec := func(stepCtx context.Context, wsID, serial string, step protocol.TestStep) (string, error) {
		return ops.ExecuteStep(stepCtx, wsID, serial, step)
	}
	out, err := s.plugins.ExecuteTool(r.Context(), principal.WorkspaceID, pluginID, req.ToolName, req.Arguments, stepExec)
	if err != nil {
		switch {
		case errors.Is(err, plugins.ErrPluginNotFound), errors.Is(err, plugins.ErrToolNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, plugins.ErrPluginDisabled), errors.Is(err, plugins.ErrScriptPluginsDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	s.recordAudit(r, principal, "plugin.test_tool", "plugin", pluginID, "tool="+req.ToolName)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"pluginId": pluginID,
		"toolName": req.ToolName,
		"output":   out,
	})
}

// Keep unused import check satisfied when auth is used via principal fields.
var _ auth.Principal
