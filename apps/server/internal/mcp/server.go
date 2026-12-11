package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	ServerName                  = "aerotest-mcp"
	DefaultServerVersion        = "0.3.0"
	ProtocolVersion20241105     = "2024-11-05"
	ProtocolVersion20250326     = "2025-03-26"
	MaxTraceStepsPerDevice      = 200
	MaxTrackedDevices           = 256
	MaxMCPRequestBytes          = 64 << 20 // 64 MiB (supports bounded base64 package/file payloads)
	DefaultMCPHeadlessLeaseIdle = 10 * time.Minute

	rpcErrParseError     = -32700
	rpcErrInvalidRequest = -32600
	rpcErrMethodNotFound = -32601
	rpcErrInvalidParams  = -32602
	rpcErrInternal       = -32603
	rpcErrForbidden      = -32003
)

// RPCRequest represents a JSON-RPC 2.0 request or notification frame.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// RPCResponse represents a JSON-RPC 2.0 response frame.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// ContentBlock represents an MCP tool result content item ("text" or "image").
type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

// ToolCallResult represents the standard MCP tools/call result envelope.
type ToolCallResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

// ToolDefinition describes an MCP tool exposed by tools/list.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Config configures the native AeroTest MCP Server.
type Config struct {
	Version          string
	Hub              *hub.Hub
	Relay            *relay.Manager
	Store            store.Store
	EE               *ee.Manager
	Plugins          *plugins.Registry
	RegisterTransfer func(filePath, fileName string, ttl time.Duration) (string, error)
	DeleteTransfer   func(transferID string)
	OnSessionRelease func(sess hub.SessionRecord, ctrlSender hub.ControlSender, reason string)
	OnPreviewCapture func(workspaceID, serial string, rawImageBytes []byte)
	RecordAudit      func(r *http.Request, principal auth.Principal, action, targetType, targetID, detail string)
}

type traceKey struct {
	workspaceID string
	serial      string
}

type deviceTraceRecord struct {
	ownerUserID string
	updatedAt   int64
	steps       []protocol.TestStep
}

// Server implements Model Context Protocol (MCP) JSON-RPC 2.0 (`2024-11-05` & `2025-03-26`)
// over Streamable HTTP (`POST /api/v1/mcp`) and maintains per-device MCP Action Traces.
type Server struct {
	version          string
	hub              *hub.Hub
	relay            *relay.Manager
	store            store.Store
	ee               *ee.Manager
	registerTransfer func(filePath, fileName string, ttl time.Duration) (string, error)
	deleteTransfer   func(transferID string)
	onSessionRelease func(sess hub.SessionRecord, ctrlSender hub.ControlSender, reason string)
	onPreviewCapture func(workspaceID, serial string, rawImageBytes []byte)
	recordAudit      func(r *http.Request, principal auth.Principal, action, targetType, targetID, detail string)

	pluginsMu sync.RWMutex
	plugins   *plugins.Registry

	traceMu sync.Mutex
	traces  map[traceKey]*deviceTraceRecord
}

// NewServer creates a new native AeroTest MCP Server instance.
func NewServer(cfg Config) *Server {
	ver := strings.TrimSpace(cfg.Version)
	if ver == "" || ver == "0.1.0" {
		ver = DefaultServerVersion
	}
	st := cfg.Store
	if st == nil && cfg.Hub != nil {
		st = cfg.Hub.Store()
	}
	return &Server{
		version:          ver,
		hub:              cfg.Hub,
		relay:            cfg.Relay,
		store:            st,
		ee:               cfg.EE,
		plugins:          cfg.Plugins,
		registerTransfer: cfg.RegisterTransfer,
		deleteTransfer:   cfg.DeleteTransfer,
		onSessionRelease: cfg.OnSessionRelease,
		onPreviewCapture: cfg.OnPreviewCapture,
		recordAudit:      cfg.RecordAudit,
		traces:           make(map[traceKey]*deviceTraceRecord),
	}
}

// SetPlugins attaches or replaces the zero-compile Plugin Registry dynamically exposed on outbound MCP.
func (s *Server) SetPlugins(reg *plugins.Registry) {
	s.pluginsMu.Lock()
	s.plugins = reg
	s.pluginsMu.Unlock()
}

func (s *Server) getPlugins() *plugins.Registry {
	s.pluginsMu.RLock()
	reg := s.plugins
	s.pluginsMu.RUnlock()
	return reg
}

func normalizeTraceKey(workspaceID, serial string) traceKey {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		ws = protocol.DefaultWorkspaceID
	}
	return traceKey{
		workspaceID: ws,
		serial:      strings.TrimSpace(serial),
	}
}

func (s *Server) evictOldestTraceLocked() {
	var (
		victimKey traceKey
		hasVictim bool
		oldestAt  int64
	)
	for k, rec := range s.traces {
		ts := int64(0)
		if rec != nil {
			ts = rec.updatedAt
		}
		if !hasVictim || ts < oldestAt {
			victimKey = k
			oldestAt = ts
			hasVictim = true
		}
	}
	if hasVictim {
		delete(s.traces, victimKey)
	}
}

// ResetTrace clears recorded MCP action steps for (workspaceID, serial).
func (s *Server) ResetTrace(workspaceID, serial string) {
	key := normalizeTraceKey(workspaceID, serial)
	s.traceMu.Lock()
	delete(s.traces, key)
	s.traceMu.Unlock()
}

// ResetTraceForOwner resets the recorded MCP Action Trace for (workspaceID, serial) and binds it to ownerUserID.
func (s *Server) ResetTraceForOwner(workspaceID, serial, ownerUserID string) {
	key := normalizeTraceKey(workspaceID, serial)
	owner := strings.TrimSpace(ownerUserID)
	nowNs := time.Now().UnixNano()

	s.traceMu.Lock()
	if _, exists := s.traces[key]; !exists && len(s.traces) >= MaxTrackedDevices {
		s.evictOldestTraceLocked()
	}
	s.traces[key] = &deviceTraceRecord{
		ownerUserID: owner,
		updatedAt:   nowNs,
		steps:       nil,
	}
	s.traceMu.Unlock()
}

// AppendTraceStep appends an executed TestStep to the per-(workspaceID, serial) trace (capped at last 200 steps).
func (s *Server) AppendTraceStep(workspaceID, serial string, step protocol.TestStep) {
	s.AppendTraceStepForOwner(workspaceID, serial, "", step)
}

// AppendTraceStepForOwner appends an executed TestStep scoped to ownerUserID, isolating traces across different users
// and bounding total tracked devices to MaxTrackedDevices.
func (s *Server) AppendTraceStepForOwner(workspaceID, serial, ownerUserID string, step protocol.TestStep) {
	key := normalizeTraceKey(workspaceID, serial)
	owner := strings.TrimSpace(ownerUserID)
	cp := cloneStep(step)
	nowNs := time.Now().UnixNano()

	s.traceMu.Lock()
	rec, exists := s.traces[key]
	if !exists || rec == nil {
		if !exists && len(s.traces) >= MaxTrackedDevices {
			s.evictOldestTraceLocked()
		}
		rec = &deviceTraceRecord{
			ownerUserID: owner,
		}
		s.traces[key] = rec
	} else if rec.ownerUserID != owner {
		// Isolate traces when a different user interacts with the device so cross-user steps never mix.
		rec.ownerUserID = owner
		rec.steps = nil
	}

	list := append(rec.steps, cp)
	if len(list) > MaxTraceStepsPerDevice {
		list = append([]protocol.TestStep(nil), list[len(list)-MaxTraceStepsPerDevice:]...)
	}
	for i := range list {
		list[i].Order = i + 1
		if strings.TrimSpace(list[i].ID) == "" || strings.HasPrefix(list[i].ID, "mcp_step_") {
			list[i].ID = fmt.Sprintf("mcp_step_%d", i+1)
		}
	}
	rec.steps = list
	rec.updatedAt = nowNs
	s.traceMu.Unlock()
}

// RecordedTrace returns a deep copy of the recorded MCP action steps for (workspaceID, serial).
func (s *Server) RecordedTrace(workspaceID, serial string) []protocol.TestStep {
	steps, _, _ := s.RecordedTraceWithOwner(workspaceID, serial)
	return steps
}

// RecordedTraceWithOwner returns a deep copy of the recorded MCP action steps and the trace ownerUserID.
func (s *Server) RecordedTraceWithOwner(workspaceID, serial string) ([]protocol.TestStep, string, bool) {
	key := normalizeTraceKey(workspaceID, serial)
	s.traceMu.Lock()
	rec, ok := s.traces[key]
	if !ok || rec == nil {
		s.traceMu.Unlock()
		return nil, "", false
	}
	out := make([]protocol.TestStep, len(rec.steps))
	for i := range rec.steps {
		out[i] = cloneStep(rec.steps[i])
	}
	owner := rec.ownerUserID
	s.traceMu.Unlock()
	return out, owner, true
}

// TrackedDeviceCount returns the current number of per-device MCP Action Trace entries held in memory.
func (s *Server) TrackedDeviceCount() int {
	s.traceMu.Lock()
	n := len(s.traces)
	s.traceMu.Unlock()
	return n
}

func cloneStep(st protocol.TestStep) protocol.TestStep {
	if st.Target != nil {
		cpT := *st.Target
		st.Target = &cpT
	}
	return st
}

// ServeHTTPWithPrincipal handles an authenticated Streamable HTTP `POST /api/v1/mcp` JSON-RPC 2.0 request.
func (s *Server) ServeHTTPWithPrincipal(w http.ResponseWriter, r *http.Request, principal auth.Principal) {
	if r.Body == nil {
		writeRPCJSON(w, http.StatusBadRequest, RPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &RPCError{Code: rpcErrParseError, Message: "empty JSON-RPC request body"},
		})
		return
	}
	limited := http.MaxBytesReader(w, r.Body, MaxMCPRequestBytes)
	rawBody, err := io.ReadAll(limited)
	if err != nil {
		writeRPCJSON(w, http.StatusBadRequest, RPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &RPCError{Code: rpcErrParseError, Message: "failed to read JSON-RPC body: " + err.Error()},
		})
		return
	}

	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		writeRPCJSON(w, http.StatusBadRequest, RPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &RPCError{Code: rpcErrParseError, Message: "empty JSON-RPC payload"},
		})
		return
	}

	if strings.TrimSpace(principal.WorkspaceID) == "" {
		principal.WorkspaceID = protocol.DefaultWorkspaceID
	}

	// Support Streamable HTTP 2025-03-26 JSON-RPC batch arrays as well as standard single-message objects.
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			writeRPCJSON(w, http.StatusOK, RPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &RPCError{Code: rpcErrParseError, Message: "invalid JSON-RPC batch: " + err.Error()},
			})
			return
		}
		if len(batch) == 0 {
			writeRPCJSON(w, http.StatusOK, RPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &RPCError{Code: rpcErrInvalidRequest, Message: "empty JSON-RPC batch"},
			})
			return
		}
		var responses []RPCResponse
		for _, item := range batch {
			resp, isNotification, _ := s.dispatchSingleJSONRPC(r.Context(), r, principal, item)
			if !isNotification {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeRPCJSON(w, http.StatusOK, responses)
		return
	}

	resp, isNotification, statusCode := s.dispatchSingleJSONRPC(r.Context(), r, principal, trimmed)
	if isNotification {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeRPCJSON(w, statusCode, resp)
}

func (s *Server) dispatchSingleJSONRPC(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawMsg []byte,
) (resp RPCResponse, isNotification bool, httpStatus int) {
	var req RPCRequest
	if err := json.Unmarshal(rawMsg, &req); err != nil {
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &RPCError{Code: rpcErrParseError, Message: "parse error: " + err.Error()},
		}, false, http.StatusOK
	}

	isNotif := len(bytes.TrimSpace(req.ID)) == 0
	respID := normalizeRPCID(req.ID)

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		if isNotif {
			return RPCResponse{}, true, http.StatusAccepted
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Error:   &RPCError{Code: rpcErrInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		}, false, http.StatusOK
	}

	// JSON-RPC 2.0 Notification (no `id` field, e.g. `notifications/initialized`, `notifications/cancelled`):
	// never emit a JSON-RPC response frame; HTTP returns 202 Accepted and stdio emits nothing.
	if isNotif {
		return RPCResponse{}, true, http.StatusAccepted
	}

	switch req.Method {
	case "initialize":
		var initParams struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(bytes.TrimSpace(req.Params)) > 0 {
			_ = json.Unmarshal(req.Params, &initParams)
		}
		negotiatedVer := negotiateProtocolVersion(initParams.ProtocolVersion)
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Result: map[string]any{
				"protocolVersion": negotiatedVer,
				"capabilities": map[string]any{
					"tools": map[string]any{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]any{
					"name":    ServerName,
					"version": s.version,
				},
			},
		}, false, http.StatusOK

	case "ping":
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Result:  map[string]any{},
		}, false, http.StatusOK

	case "tools/list":
		profile, rpcErr, httpCode := s.resolveEffectiveOutboundProfile(ctx, httpReq, principal)
		if rpcErr != nil {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   rpcErr,
			}, false, httpCode
		}
		tools, err := s.listToolsForProfile(ctx, principal.WorkspaceID, profile)
		if err != nil {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &RPCError{Code: rpcErrInternal, Message: err.Error()},
			}, false, http.StatusOK
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Result: map[string]any{
				"tools": tools,
			},
		}, false, http.StatusOK

	case "tools/call":
		var callParams struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if len(bytes.TrimSpace(req.Params)) == 0 {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &RPCError{Code: rpcErrInvalidParams, Message: "tools/call requires params with tool name"},
			}, false, http.StatusOK
		}
		if err := json.Unmarshal(req.Params, &callParams); err != nil {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &RPCError{Code: rpcErrInvalidParams, Message: "invalid tools/call params: " + err.Error()},
			}, false, http.StatusOK
		}
		toolName := strings.TrimSpace(callParams.Name)
		if toolName == "" {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &RPCError{Code: rpcErrInvalidParams, Message: "tools/call requires non-empty tool name"},
			}, false, http.StatusOK
		}

		profile, profileErr, profileStatus := s.resolveEffectiveOutboundProfile(ctx, httpReq, principal)
		if profileErr != nil {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   profileErr,
			}, false, profileStatus
		}

		if strings.HasPrefix(toolName, plugins.PluginToolPrefix) {
			pluginRes, rpcErr, httpCode := s.authorizeAndDispatchPluginTool(ctx, httpReq, principal, profile, toolName, callParams.Arguments)
			if rpcErr != nil {
				return RPCResponse{
					JSONRPC: "2.0",
					ID:      respID,
					Error:   rpcErr,
				}, false, httpCode
			}
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Result:  pluginRes,
			}, false, http.StatusOK
		}

		if !isKnownMCPTool(toolName) {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &RPCError{Code: rpcErrInvalidParams, Message: fmt.Sprintf("unknown MCP tool %q", toolName)},
			}, false, http.StatusOK
		}

		if !isBuiltinToolAllowedByProfile(profile, toolName) {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error: &RPCError{
					Code:    rpcErrForbidden,
					Message: fmt.Sprintf("forbidden: tool %q is not permitted by outbound MCP profile %q", toolName, profile.Mode),
				},
			}, false, http.StatusForbidden
		}

		reqPerm := requiredPermissionForTool(toolName)
		if !ee.CheckPermission(principal.Role, reqPerm) {
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error: &RPCError{
					Code:    rpcErrForbidden,
					Message: fmt.Sprintf("forbidden: role %q does not have %q permission for tool %q", principal.Role, reqPerm, toolName),
				},
			}, false, http.StatusForbidden
		}

		toolRes := s.executeToolCall(ctx, httpReq, principal, toolName, callParams.Arguments)
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Result:  toolRes,
		}, false, http.StatusOK

	default:
		if strings.HasPrefix(req.Method, "notifications/") {
			return RPCResponse{}, true, http.StatusAccepted
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      respID,
			Error:   &RPCError{Code: rpcErrMethodNotFound, Message: fmt.Sprintf("method %q not found", req.Method)},
		}, false, http.StatusOK
	}
}

func negotiateProtocolVersion(clientVer string) string {
	switch strings.TrimSpace(clientVer) {
	case ProtocolVersion20250326:
		return ProtocolVersion20250326
	case ProtocolVersion20241105:
		return ProtocolVersion20241105
	default:
		return ProtocolVersion20241105
	}
}

func normalizeRPCID(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	return bytes.Clone(trimmed)
}

func writeRPCJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func textResult(v any) ToolCallResult {
	switch s := v.(type) {
	case string:
		return ToolCallResult{
			Content: []ContentBlock{{Type: "text", Text: s}},
		}
	default:
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return errorResult(err)
		}
		return ToolCallResult{
			Content: []ContentBlock{{Type: "text", Text: string(raw)}},
		}
	}
}

func errorResult(err error) ToolCallResult {
	msg := "tool execution failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	return ToolCallResult{
		Content: []ContentBlock{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func errorTextResult(format string, args ...any) ToolCallResult {
	return errorResult(errors.New(fmt.Sprintf(format, args...)))
}
