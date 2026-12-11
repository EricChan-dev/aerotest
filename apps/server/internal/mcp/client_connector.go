package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os/exec"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	ExternalToolPrefix            = "ext_"
	mcpClientName                 = "aerotest-harness-client"
	mcpClientVersion              = "0.3.0"
	defaultConnectorTimeoutMs     = 15000
	minConnectorTimeoutMs         = 1000
	maxConnectorTimeoutMs         = 60000
	maxExternalMCPResponseBytes   = 4 << 20 // 4 MiB cap
	maxExternalStdioStderrPreview = 64 * 1024
)

var (
	ErrConnectorNotFound       = errors.New("mcp connector: external MCP connector not found")
	ErrConnectorDisabled       = errors.New("mcp connector: external MCP connector is disabled")
	ErrExternalToolNotFound    = errors.New("mcp connector: external MCP tool not found")
	ErrStdioConnectorsDisabled = errors.New("mcp connector: stdio external MCP connectors are disabled")
)

// ConnectorManagerConfig configures the Inbound External MCP Client Connector Manager.
type ConnectorManagerConfig struct {
	Store             store.Store
	AllowStdio        bool
	AllowPrivateCIDRs []netip.Prefix
	HTTPClient        *http.Client
}

// ResolvedExternalTool pairs an enabled external MCP tool summary with its qualified namespace name.
type ResolvedExternalTool struct {
	QualifiedName string                       `json:"qualifiedName"`
	ConnectorID   string                       `json:"connectorId"`
	ConnectorName string                       `json:"connectorName"`
	Tool          protocol.ExternalToolSummary `json:"tool"`
}

// ConnectorManager discovers and invokes external MCP servers (Streamable HTTP & gated stdio) mounted into workspaces.
type ConnectorManager struct {
	store             store.Store
	allowStdio        bool
	allowPrivateCIDRs []netip.Prefix
	httpClient        *http.Client
}

// NewConnectorManager constructs a new Inbound External MCP ConnectorManager.
func NewConnectorManager(cfg ConnectorManagerConfig) *ConnectorManager {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = plugins.NewSafeHTTPClient(60*time.Second, cfg.AllowPrivateCIDRs)
	}
	return &ConnectorManager{
		store:             cfg.Store,
		allowStdio:        cfg.AllowStdio,
		allowPrivateCIDRs: append([]netip.Prefix(nil), cfg.AllowPrivateCIDRs...),
		httpClient:        hc,
	}
}

// AllowStdio reports whether stdio external MCP connectors are permitted in this runtime.
func (m *ConnectorManager) AllowStdio() bool {
	return m != nil && m.allowStdio
}

// QualifiedExternalToolName returns "ext_<connectorSlug>__<toolName>".
func QualifiedExternalToolName(connectorID, toolName string) string {
	return ExternalToolPrefix + plugins.SanitizeSlug(connectorID) + "__" + strings.TrimSpace(toolName)
}

// ParseQualifiedExternalToolName splits "ext_<connectorSlug>__<toolName>" into (connectorSlug, toolName, true).
func ParseQualifiedExternalToolName(qualified string) (connectorSlug string, toolName string, ok bool) {
	trimmed := strings.TrimSpace(qualified)
	if !strings.HasPrefix(trimmed, ExternalToolPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(trimmed, ExternalToolPrefix)
	idx := strings.Index(rest, "__")
	if idx <= 0 {
		return "", "", false
	}
	slug := strings.TrimSpace(rest[:idx])
	tool := strings.TrimSpace(rest[idx+2:])
	if slug == "" || tool == "" {
		return "", "", false
	}
	return slug, tool, true
}

func normalizeConnectorTimeout(timeoutMs int) time.Duration {
	if timeoutMs <= 0 {
		return time.Duration(defaultConnectorTimeoutMs) * time.Millisecond
	}
	if timeoutMs < minConnectorTimeoutMs {
		return time.Duration(minConnectorTimeoutMs) * time.Millisecond
	}
	if timeoutMs > maxConnectorTimeoutMs {
		return time.Duration(maxConnectorTimeoutMs) * time.Millisecond
	}
	return time.Duration(timeoutMs) * time.Millisecond
}

func normalizeConnectorWorkspace(workspaceID string) string {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

// SyncConnector performs MCP initialize + tools/list against connectorID in workspaceID and persists
// CachedTools, LastSyncAt, and LastError in Store.
func (m *ConnectorManager) SyncConnector(
	ctx context.Context,
	workspaceID, connectorID string,
) (protocol.ExternalMCPConnector, error) {
	if m.store == nil {
		return protocol.ExternalMCPConnector{}, errors.New("mcp connector: persistence store is not configured")
	}
	wsID := normalizeConnectorWorkspace(workspaceID)
	conn, err := m.store.GetExternalMCPConnector(ctx, wsID, strings.TrimSpace(connectorID))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return protocol.ExternalMCPConnector{}, ErrConnectorNotFound
		}
		return protocol.ExternalMCPConnector{}, err
	}

	timeout := normalizeConnectorTimeout(conn.TimeoutMs)
	syncCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tools, syncErr := m.discoverConnectorTools(syncCtx, conn)
	nowMs := time.Now().UnixMilli()
	conn.UpdatedAt = nowMs

	saveCtx, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer saveCancel()

	if syncErr != nil {
		conn.LastError = syncErr.Error()
		_ = m.store.UpsertExternalMCPConnector(saveCtx, conn)
		return conn, syncErr
	}

	conn.CachedTools = tools
	conn.LastSyncAt = nowMs
	conn.LastError = ""
	if err := m.store.UpsertExternalMCPConnector(saveCtx, conn); err != nil {
		return conn, err
	}
	return conn, nil
}

// ListActiveExternalTools returns all cached tools across enabled external MCP connectors in workspaceID.
func (m *ConnectorManager) ListActiveExternalTools(
	ctx context.Context,
	workspaceID string,
) ([]ResolvedExternalTool, error) {
	if m.store == nil {
		return []ResolvedExternalTool{}, nil
	}
	wsID := normalizeConnectorWorkspace(workspaceID)
	connectors, err := m.store.ListExternalMCPConnectors(ctx, wsID)
	if err != nil {
		return nil, err
	}

	out := make([]ResolvedExternalTool, 0)
	for _, conn := range connectors {
		if !conn.Enabled {
			continue
		}
		if conn.Transport == protocol.ExternalMCPTransportStdio && !m.allowStdio {
			continue
		}
		for _, tool := range conn.CachedTools {
			out = append(out, ResolvedExternalTool{
				QualifiedName: QualifiedExternalToolName(conn.ID, tool.Name),
				ConnectorID:   conn.ID,
				ConnectorName: conn.Name,
				Tool:          tool,
			})
		}
	}
	return out, nil
}

// CallExternalTool executes tools/call on the target external MCP connector for qualifiedName ("ext_<slug>__<tool>").
func (m *ConnectorManager) CallExternalTool(
	ctx context.Context,
	workspaceID, qualifiedName string,
	args map[string]any,
) (string, error) {
	if m.store == nil {
		return "", errors.New("mcp connector: persistence store is not configured")
	}
	trimmedQual := strings.TrimSpace(qualifiedName)
	connSlug, rawToolName, ok := ParseQualifiedExternalToolName(trimmedQual)
	if !ok {
		return "", fmt.Errorf("mcp connector: invalid qualified external tool name %q", qualifiedName)
	}

	wsID := normalizeConnectorWorkspace(workspaceID)
	connectors, err := m.store.ListExternalMCPConnectors(ctx, wsID)
	if err != nil {
		return "", err
	}

	var matched *protocol.ExternalMCPConnector
	toolKnown := false
	for i := range connectors {
		for _, t := range connectors[i].CachedTools {
			if QualifiedExternalToolName(connectors[i].ID, t.Name) == trimmedQual {
				matched = &connectors[i]
				rawToolName = t.Name
				toolKnown = true
				break
			}
		}
		if toolKnown {
			break
		}
	}
	if matched == nil {
		for i := range connectors {
			if plugins.SanitizeSlug(connectors[i].ID) == connSlug {
				matched = &connectors[i]
				break
			}
		}
	}
	if matched == nil {
		return "", ErrConnectorNotFound
	}
	if !matched.Enabled {
		return "", ErrConnectorDisabled
	}
	if !toolKnown {
		for _, t := range matched.CachedTools {
			if t.Name == rawToolName {
				toolKnown = true
				break
			}
		}
	}
	if !toolKnown {
		return "", fmt.Errorf("%w: %q on connector %q", ErrExternalToolNotFound, rawToolName, matched.ID)
	}

	safeArgs := args
	if safeArgs == nil {
		safeArgs = map[string]any{}
	}

	timeout := normalizeConnectorTimeout(matched.TimeoutMs)
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var callRes ToolCallResult
	switch effectiveConnectorTransport(*matched) {
	case protocol.ExternalMCPTransportHTTP:
		callRes, err = m.callToolHTTP(callCtx, *matched, rawToolName, safeArgs)
	case protocol.ExternalMCPTransportStdio:
		callRes, err = m.callToolStdio(callCtx, *matched, rawToolName, safeArgs)
	default:
		return "", fmt.Errorf("mcp connector: unsupported transport %q", matched.Transport)
	}
	if err != nil {
		return "", err
	}

	text := extractToolResultText(callRes)
	if callRes.IsError {
		if text == "" {
			text = "external MCP tool returned isError=true"
		}
		return "", fmt.Errorf("mcp connector %q tool %q failed: %s", matched.ID, rawToolName, text)
	}
	return text, nil
}

func effectiveConnectorTransport(conn protocol.ExternalMCPConnector) protocol.ExternalMCPTransport {
	switch protocol.ExternalMCPTransport(strings.ToLower(strings.TrimSpace(string(conn.Transport)))) {
	case protocol.ExternalMCPTransportStdio:
		return protocol.ExternalMCPTransportStdio
	case protocol.ExternalMCPTransportHTTP:
		return protocol.ExternalMCPTransportHTTP
	default:
		if strings.TrimSpace(conn.EndpointURL) != "" {
			return protocol.ExternalMCPTransportHTTP
		}
		return conn.Transport
	}
}

func (m *ConnectorManager) discoverConnectorTools(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
) ([]protocol.ExternalToolSummary, error) {
	switch effectiveConnectorTransport(conn) {
	case protocol.ExternalMCPTransportHTTP:
		return m.discoverToolsHTTP(ctx, conn)
	case protocol.ExternalMCPTransportStdio:
		return m.discoverToolsStdio(ctx, conn)
	default:
		return nil, fmt.Errorf("mcp connector: unsupported transport %q", conn.Transport)
	}
}

// --- Streamable HTTP MCP Client ---

func (m *ConnectorManager) discoverToolsHTTP(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
) ([]protocol.ExternalToolSummary, error) {
	endpoint, err := plugins.ValidateOutboundHTTPURL(conn.EndpointURL)
	if err != nil {
		return nil, err
	}

	sessionID, err := m.handshakeHTTP(ctx, endpoint.String(), conn.Headers)
	if err != nil {
		return nil, err
	}

	resp, _, err := m.postHTTPRPC(ctx, endpoint.String(), conn.Headers, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	}, false)
	if err != nil {
		return nil, err
	}
	return decodeToolsListResult(resp)
}

func (m *ConnectorManager) callToolHTTP(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
	toolName string,
	args map[string]any,
) (ToolCallResult, error) {
	endpoint, err := plugins.ValidateOutboundHTTPURL(conn.EndpointURL)
	if err != nil {
		return ToolCallResult{}, err
	}

	sessionID, err := m.handshakeHTTP(ctx, endpoint.String(), conn.Headers)
	if err != nil {
		return ToolCallResult{}, err
	}

	resp, _, err := m.postHTTPRPC(ctx, endpoint.String(), conn.Headers, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}, false)
	if err != nil {
		return ToolCallResult{}, err
	}
	return decodeToolCallResult(resp)
}

func (m *ConnectorManager) handshakeHTTP(
	ctx context.Context,
	endpoint string,
	headers map[string]string,
) (string, error) {
	initResp, sessionID, err := m.postHTTPRPC(ctx, endpoint, headers, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": ProtocolVersion20250326,
			"capabilities":    map[string]any{},
			"clientInfo": map[string]any{
				"name":    mcpClientName,
				"version": mcpClientVersion,
			},
		},
	}, false)
	if err != nil {
		return "", err
	}
	if initResp.Error != nil && initResp.Error.Code != rpcErrMethodNotFound {
		return "", fmt.Errorf("mcp connector initialize RPC error (%d): %s", initResp.Error.Code, initResp.Error.Message)
	}

	// Best-effort notifications/initialized frame forwarding optional Mcp-Session-Id.
	_, nextSess, notifErr := m.postHTTPRPC(ctx, endpoint, headers, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	}, true)
	if notifErr != nil {
		return "", notifErr
	}
	if nextSess != "" {
		sessionID = nextSess
	}
	return sessionID, nil
}

func (m *ConnectorManager) postHTTPRPC(
	ctx context.Context,
	endpoint string,
	customHeaders map[string]string,
	sessionID string,
	payload map[string]any,
	isNotification bool,
) (RPCResponse, string, error) {
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return RPCResponse{}, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return RPCResponse{}, "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "AeroTest-MCP-Client/0.3.0")
	for k, v := range customHeaders {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	if strings.TrimSpace(sessionID) != "" {
		req.Header.Set("Mcp-Session-Id", strings.TrimSpace(sessionID))
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return RPCResponse{}, "", fmt.Errorf("mcp connector HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	respSessionID := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id"))
	if respSessionID == "" {
		respSessionID = sessionID
	}

	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxExternalMCPResponseBytes))
	if readErr != nil {
		return RPCResponse{}, respSessionID, fmt.Errorf("mcp connector read response: %w", readErr)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview := strings.TrimSpace(string(respBytes))
		if len(preview) > 240 {
			preview = preview[:240] + "..."
		}
		return RPCResponse{}, respSessionID, fmt.Errorf("mcp connector HTTP %d: %s", resp.StatusCode, preview)
	}

	if isNotification {
		return RPCResponse{}, respSessionID, nil
	}

	rpcResp, parseErr := parseHTTPOrSSERPCResponse(resp.Header.Get("Content-Type"), respBytes)
	if parseErr != nil {
		return RPCResponse{}, respSessionID, parseErr
	}
	return rpcResp, respSessionID, nil
}

func parseHTTPOrSSERPCResponse(contentType string, raw []byte) (RPCResponse, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return RPCResponse{}, errors.New("mcp connector returned empty response body")
	}

	isSSE := strings.Contains(strings.ToLower(contentType), "text/event-stream") ||
		bytes.HasPrefix(trimmed, []byte("data:")) ||
		bytes.HasPrefix(trimmed, []byte("event:")) ||
		bytes.HasPrefix(trimmed, []byte(":"))

	if !isSSE {
		var resp RPCResponse
		if err := json.Unmarshal(trimmed, &resp); err != nil {
			return RPCResponse{}, fmt.Errorf("mcp connector decode JSON-RPC response: %w", err)
		}
		return resp, nil
	}

	// Parse text/event-stream frames and pick the JSON-RPC response object carrying result or error.
	scanner := bufio.NewScanner(bytes.NewReader(trimmed))
	scanner.Buffer(make([]byte, 0, 64*1024), maxExternalMCPResponseBytes)

	var dataLines []string
	var lastValid *RPCResponse

	flushEvent := func() {
		if len(dataLines) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = nil
		if joined == "" {
			return
		}
		var rawObj map[string]json.RawMessage
		if json.Unmarshal([]byte(joined), &rawObj) != nil {
			return
		}
		// Ignore server-to-client JSON-RPC notifications or requests carrying a "method" field.
		if rawMethod, hasMethod := rawObj["method"]; hasMethod {
			var methodStr string
			if json.Unmarshal(rawMethod, &methodStr) == nil && strings.TrimSpace(methodStr) != "" {
				return
			}
		}
		_, hasResult := rawObj["result"]
		var candidate RPCResponse
		if json.Unmarshal([]byte(joined), &candidate) == nil {
			if hasResult || candidate.Error != nil {
				cp := candidate
				lastValid = &cp
			}
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			flushEvent()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flushEvent()

	if err := scanner.Err(); err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector scan SSE stream: %w", err)
	}
	if lastValid == nil {
		return RPCResponse{}, errors.New("mcp connector SSE stream contained no JSON-RPC response frame")
	}
	return *lastValid, nil
}

// --- Gated Stdio MCP Client ---

func (m *ConnectorManager) discoverToolsStdio(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
) ([]protocol.ExternalToolSummary, error) {
	resp, err := m.runStdioSession(ctx, conn, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	})
	if err != nil {
		return nil, err
	}
	return decodeToolsListResult(resp)
}

func (m *ConnectorManager) callToolStdio(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
	toolName string,
	args map[string]any,
) (ToolCallResult, error) {
	resp, err := m.runStdioSession(ctx, conn, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	if err != nil {
		return ToolCallResult{}, err
	}
	return decodeToolCallResult(resp)
}

func (m *ConnectorManager) runStdioSession(
	ctx context.Context,
	conn protocol.ExternalMCPConnector,
	secondReq map[string]any,
) (RPCResponse, error) {
	if !m.allowStdio {
		return RPCResponse{}, ErrStdioConnectorsDisabled
	}
	command := strings.TrimSpace(conn.Command)
	if command == "" {
		return RPCResponse{}, errors.New("mcp connector: stdio command must not be empty")
	}

	cleanEnv, envErr := plugins.SanitizedSubprocessEnv(conn.Env)
	if envErr != nil {
		return RPCResponse{}, envErr
	}

	cmd := exec.CommandContext(ctx, command, conn.Args...)
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.Env = cleanEnv

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector open stdin: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector open stdout: %w", err)
	}
	var stderrBuf boundedByteWriter
	stderrBuf.max = maxExternalStdioStderrPreview
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector start %q: %w", command, err)
	}
	defer func() {
		_ = stdinPipe.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	reader := bufio.NewReaderSize(stdoutPipe, 64*1024)

	writeFrame := func(msg map[string]any) error {
		b, mErr := json.Marshal(msg)
		if mErr != nil {
			return mErr
		}
		b = append(b, '\n')
		_, wErr := stdinPipe.Write(b)
		return wErr
	}

	readResponseForID := func(wantID string) (RPCResponse, error) {
		for {
			if err := ctx.Err(); err != nil {
				return RPCResponse{}, err
			}
			line, rErr := readBoundedLine(reader, maxExternalMCPResponseBytes)
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var frame RPCResponse
				if json.Unmarshal(trimmed, &frame) == nil {
					gotID := strings.Trim(string(bytes.TrimSpace(frame.ID)), `"`)
					if gotID == wantID {
						return frame, nil
					}
				}
			}
			if rErr != nil {
				errPreview := strings.TrimSpace(stderrBuf.String())
				if errPreview != "" {
					return RPCResponse{}, fmt.Errorf("mcp connector stdio closed (%v): %s", rErr, errPreview)
				}
				return RPCResponse{}, fmt.Errorf("mcp connector stdio closed: %w", rErr)
			}
		}
	}

	if err := writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": ProtocolVersion20250326,
			"capabilities":    map[string]any{},
			"clientInfo": map[string]any{
				"name":    mcpClientName,
				"version": mcpClientVersion,
			},
		},
	}); err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector stdio write initialize: %w", err)
	}

	initResp, err := readResponseForID("1")
	if err != nil {
		return RPCResponse{}, err
	}
	if initResp.Error != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector stdio initialize error (%d): %s", initResp.Error.Code, initResp.Error.Message)
	}

	_ = writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})

	if err := writeFrame(secondReq); err != nil {
		return RPCResponse{}, fmt.Errorf("mcp connector stdio write request: %w", err)
	}
	return readResponseForID("2")
}

type boundedByteWriter struct {
	buf bytes.Buffer
	max int
}

func (w *boundedByteWriter) Write(p []byte) (int, error) {
	origLen := len(p)
	rem := w.max - w.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			p = p[:rem]
		}
		_, _ = w.buf.Write(p)
	}
	return origLen, nil
}

func (w *boundedByteWriter) String() string {
	return w.buf.String()
}

func decodeToolsListResult(resp RPCResponse) ([]protocol.ExternalToolSummary, error) {
	if resp.Error != nil {
		return nil, fmt.Errorf("mcp connector tools/list RPC error (%d): %s", resp.Error.Code, resp.Error.Message)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []protocol.ExternalToolSummary `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("mcp connector decode tools/list result: %w", err)
	}
	if parsed.Tools == nil {
		parsed.Tools = []protocol.ExternalToolSummary{}
	}
	return parsed.Tools, nil
}

func decodeToolCallResult(resp RPCResponse) (ToolCallResult, error) {
	if resp.Error != nil {
		return ToolCallResult{}, fmt.Errorf("mcp connector tools/call RPC error (%d): %s", resp.Error.Code, resp.Error.Message)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		return ToolCallResult{}, err
	}
	var res ToolCallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ToolCallResult{}, fmt.Errorf("mcp connector decode tools/call result: %w", err)
	}
	return res, nil
}

func extractToolResultText(res ToolCallResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	parts := make([]string, 0, len(res.Content))
	for _, item := range res.Content {
		if item.Type == "text" || item.Text != "" {
			if strings.TrimSpace(item.Text) != "" {
				parts = append(parts, item.Text)
			}
			continue
		}
		if raw, err := json.Marshal(item); err == nil {
			parts = append(parts, string(raw))
		}
	}
	return strings.Join(parts, "\n")
}
