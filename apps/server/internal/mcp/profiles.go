package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	// MCPProfileHeaderName allows per-request outbound MCP profile selection or narrowing.
	MCPProfileHeaderName = "X-AeroTest-MCP-Profile"

	defaultDeviceShellTimeoutMs = 8000
	maxDeviceShellTimeoutMs     = 30000
	maxDeviceShellOutputBytes   = 64 * 1024
)

// Outbound MCP Built-in Tool Tiers:
//   - readonly (rank 1): 4 read-only diagnostic/perception tools (list_devices, capture_screenshot,
//     dump_ui_hierarchy, read_device_logs). Never exposes mutating tools or plugin_* tools.
//   - standard (rank 2, default when no profile row exists in Store): all 15 standard AeroTest MCP tools
//     (preserving 100% backward compatibility with existing v0.2.0 15-tool clients and tests) EXCEPT
//     run_device_shell, plus enabled MCP-exposed plugin_* tools when ExposePluginTools is true.
//   - full (rank 3): all 15 standard tools + run_device_shell (16 built-in tools), plus enabled
//     MCP-exposed plugin_* tools when ExposePluginTools is true.
//   - custom: exact tool names listed in AllowedTools (plus all MCP-exposed plugin_* tools if ExposePluginTools is true).

func isReadonlyBuiltinTool(name string) bool {
	switch name {
	case "list_devices",
		"capture_screenshot",
		"dump_ui_hierarchy",
		"read_device_logs":
		return true
	default:
		return false
	}
}

func isBuiltinToolAllowedByProfile(profile protocol.MCPOutboundProfile, toolName string) bool {
	switch profile.Mode {
	case protocol.MCPProfileReadonly:
		return isReadonlyBuiltinTool(toolName)
	case protocol.MCPProfileStandard:
		return isKnownMCPTool(toolName) && toolName != "run_device_shell"
	case protocol.MCPProfileFull:
		return isKnownMCPTool(toolName)
	case protocol.MCPProfileCustom:
		for _, allowed := range profile.AllowedTools {
			if strings.TrimSpace(allowed) == toolName {
				return isKnownMCPTool(toolName)
			}
		}
		return false
	default:
		return isKnownMCPTool(toolName) && toolName != "run_device_shell"
	}
}

func isPluginToolAllowedByProfile(profile protocol.MCPOutboundProfile, qualifiedToolName string) bool {
	switch profile.Mode {
	case protocol.MCPProfileReadonly:
		return false
	case protocol.MCPProfileStandard, protocol.MCPProfileFull:
		return profile.ExposePluginTools
	case protocol.MCPProfileCustom:
		if profile.ExposePluginTools {
			return true
		}
		for _, allowed := range profile.AllowedTools {
			if strings.TrimSpace(allowed) == qualifiedToolName {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func profileModeRank(mode protocol.MCPProfileMode) int {
	switch mode {
	case protocol.MCPProfileReadonly:
		return 1
	case protocol.MCPProfileStandard:
		return 2
	case protocol.MCPProfileFull:
		return 3
	default:
		return 0
	}
}

func parseRequestedProfileOverride(raw string) (protocol.MCPProfileMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(protocol.MCPProfileReadonly):
		return protocol.MCPProfileReadonly, true
	case string(protocol.MCPProfileStandard):
		return protocol.MCPProfileStandard, true
	case string(protocol.MCPProfileFull):
		return protocol.MCPProfileFull, true
	default:
		return "", false
	}
}

func isPrivilegedProfileCaller(httpReq *http.Request, principal auth.Principal) bool {
	if ee.IsWorkspaceAdminRole(principal.Role) {
		return true
	}
	if strings.TrimSpace(principal.UserID) == "local" && verifyDirectLoopbackRequest(httpReq) == nil {
		return true
	}
	return false
}

func (s *Server) loadStoredOutboundProfile(ctx context.Context, workspaceID string) (protocol.MCPOutboundProfile, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = protocol.DefaultWorkspaceID
	}
	if s.store == nil {
		return protocol.MCPOutboundProfile{
			WorkspaceID:       wsID,
			Mode:              protocol.MCPProfileStandard,
			ExposePluginTools: true,
		}, nil
	}
	p, err := s.store.GetMCPOutboundProfile(ctx, wsID)
	if err != nil {
		return protocol.MCPOutboundProfile{}, err
	}
	p.Mode = protocol.NormalizeMCPProfileMode(string(p.Mode))
	return p, nil
}

func (s *Server) resolveEffectiveOutboundProfile(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
) (protocol.MCPOutboundProfile, *RPCError, int) {
	stored, err := s.loadStoredOutboundProfile(ctx, principal.WorkspaceID)
	if err != nil {
		return protocol.MCPOutboundProfile{}, &RPCError{
			Code:    rpcErrInternal,
			Message: "failed to load workspace MCP outbound profile: " + err.Error(),
		}, http.StatusOK
	}

	var rawOverride string
	if httpReq != nil {
		if httpReq.URL != nil {
			rawOverride = strings.TrimSpace(httpReq.URL.Query().Get("profile"))
		}
		if rawOverride == "" {
			rawOverride = strings.TrimSpace(httpReq.Header.Get(MCPProfileHeaderName))
		}
	}
	if rawOverride == "" {
		return stored, nil, http.StatusOK
	}

	reqMode, valid := parseRequestedProfileOverride(rawOverride)
	if !valid {
		return protocol.MCPOutboundProfile{}, &RPCError{
			Code:    rpcErrInvalidParams,
			Message: fmt.Sprintf("invalid MCP profile override %q (expected readonly, standard, or full)", rawOverride),
		}, http.StatusOK
	}

	canEscalate := isPrivilegedProfileCaller(httpReq, principal)

	if stored.Mode == protocol.MCPProfileCustom {
		if canEscalate {
			return protocol.MCPOutboundProfile{
				WorkspaceID:       stored.WorkspaceID,
				Mode:              reqMode,
				ExposePluginTools: reqMode != protocol.MCPProfileReadonly && (stored.ExposePluginTools || reqMode == protocol.MCPProfileFull),
			}, nil, http.StatusOK
		}
		if reqMode == protocol.MCPProfileReadonly {
			narrowed := make([]string, 0, len(stored.AllowedTools))
			for _, name := range stored.AllowedTools {
				trimmed := strings.TrimSpace(name)
				if isReadonlyBuiltinTool(trimmed) {
					narrowed = append(narrowed, trimmed)
				}
			}
			return protocol.MCPOutboundProfile{
				WorkspaceID:       stored.WorkspaceID,
				Mode:              protocol.MCPProfileCustom,
				AllowedTools:      narrowed,
				ExposePluginTools: false,
			}, nil, http.StatusOK
		}
		return protocol.MCPOutboundProfile{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: role %q cannot escalate custom workspace MCP profile to %q", principal.Role, reqMode),
		}, http.StatusForbidden
	}

	storedRank := profileModeRank(stored.Mode)
	reqRank := profileModeRank(reqMode)
	if reqRank > storedRank && !canEscalate {
		return protocol.MCPOutboundProfile{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: role %q cannot escalate workspace MCP profile from %q to %q", principal.Role, stored.Mode, reqMode),
		}, http.StatusForbidden
	}

	effective := stored
	effective.Mode = reqMode
	if reqMode == protocol.MCPProfileReadonly {
		effective.ExposePluginTools = false
	}
	return effective, nil, http.StatusOK
}

func (s *Server) listToolsForProfile(
	ctx context.Context,
	workspaceID string,
	profile protocol.MCPOutboundProfile,
) ([]ToolDefinition, error) {
	builtins := allBuiltinToolDefinitions()
	filtered := make([]ToolDefinition, 0, len(builtins))
	for _, td := range builtins {
		if isBuiltinToolAllowedByProfile(profile, td.Name) {
			filtered = append(filtered, td)
		}
	}

	plugReg := s.getPlugins()
	if plugReg == nil || profile.Mode == protocol.MCPProfileReadonly {
		return filtered, nil
	}

	activePluginTools, err := plugReg.ListActiveTools(ctx, workspaceID, true)
	if err != nil {
		return nil, err
	}
	for _, pt := range activePluginTools {
		if !isPluginToolAllowedByProfile(profile, pt.QualifiedName) {
			continue
		}
		schema := pt.Spec.InputSchema
		if len(schema) == 0 {
			schema = map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			}
		}
		desc := strings.TrimSpace(pt.Spec.Description)
		if desc == "" {
			desc = fmt.Sprintf("Plugin tool %s (%s)", pt.Spec.Name, pt.PluginName)
		}
		filtered = append(filtered, ToolDefinition{
			Name:        pt.QualifiedName,
			Description: desc,
			InputSchema: schema,
		})
	}
	return filtered, nil
}

func (s *Server) authorizeAndDispatchPluginTool(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	profile protocol.MCPOutboundProfile,
	qualifiedName string,
	rawArgs json.RawMessage,
) (ToolCallResult, *RPCError, int) {
	plugReg := s.getPlugins()
	if plugReg == nil {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrInvalidParams,
			Message: fmt.Sprintf("unknown MCP tool %q", qualifiedName),
		}, http.StatusOK
	}

	slug, rawToolName, ok := plugins.ParseQualifiedToolName(qualifiedName)
	if !ok {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrInvalidParams,
			Message: fmt.Sprintf("invalid MCP plugin tool name %q", qualifiedName),
		}, http.StatusOK
	}

	// Look up plugin record to distinguish unknown tool (-32602) vs forbidden by policy (-32003).
	pluginList, err := plugReg.ListPlugins(ctx, principal.WorkspaceID)
	if err != nil {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrInternal,
			Message: err.Error(),
		}, http.StatusOK
	}
	var matchedPlugin *protocol.InstalledPluginRecord
	var hasTool bool
	for i := range pluginList {
		for _, ts := range pluginList[i].Manifest.Tools {
			if plugins.QualifiedToolName(pluginList[i].PluginID, ts.Name) == qualifiedName {
				matchedPlugin = &pluginList[i]
				hasTool = true
				break
			}
		}
		if hasTool {
			break
		}
	}
	if !hasTool {
		for i := range pluginList {
			if plugins.SanitizeSlug(pluginList[i].PluginID) == slug {
				matchedPlugin = &pluginList[i]
				for _, ts := range pluginList[i].Manifest.Tools {
					if ts.Name == rawToolName {
						hasTool = true
						break
					}
				}
				break
			}
		}
	}
	if matchedPlugin == nil || !hasTool {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrInvalidParams,
			Message: fmt.Sprintf("unknown MCP plugin tool %q", qualifiedName),
		}, http.StatusOK
	}

	if !isPluginToolAllowedByProfile(profile, qualifiedName) {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: plugin tool %q is not permitted by outbound MCP profile %q", qualifiedName, profile.Mode),
		}, http.StatusForbidden
	}
	if !matchedPlugin.Manifest.ExposeToMCP {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: plugin %q does not expose tools to outbound MCP", matchedPlugin.PluginID),
		}, http.StatusForbidden
	}
	if !matchedPlugin.Enabled {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: plugin %q is currently disabled", matchedPlugin.PluginID),
		}, http.StatusForbidden
	}
	if !ee.CheckPermission(principal.Role, ee.PermDeviceControl) {
		return ToolCallResult{}, &RPCError{
			Code:    rpcErrForbidden,
			Message: fmt.Sprintf("forbidden: role %q does not have %q permission for plugin tool %q", principal.Role, ee.PermDeviceControl, qualifiedName),
		}, http.StatusForbidden
	}

	argsMap := make(map[string]any)
	if len(bytes.TrimSpace(rawArgs)) > 0 {
		if err := json.Unmarshal(rawArgs, &argsMap); err != nil {
			return errorTextResult("invalid arguments for %s: %v", qualifiedName, err), nil, http.StatusOK
		}
	}

	stepExec := func(stepCtx context.Context, _ string, serial string, step protocol.TestStep) (string, error) {
		return s.executeCompositeStep(stepCtx, principal, serial, step)
	}
	out, execErr := plugReg.ExecuteQualifiedTool(ctx, principal.WorkspaceID, qualifiedName, argsMap, stepExec)
	if execErr != nil {
		return errorResult(execErr), nil, http.StatusOK
	}
	s.audit(httpReq, principal, "mcp.plugin.tool_call", "plugin", matchedPlugin.PluginID, fmt.Sprintf("tool=%s", qualifiedName))
	return textResult(out), nil, http.StatusOK
}

func (s *Server) executeCompositeStep(
	ctx context.Context,
	principal auth.Principal,
	serial string,
	step protocol.TestStep,
) (string, error) {
	if s.hub == nil {
		return "", errors.New("mcp server: device hub is not configured")
	}

	switch step.Type {
	case protocol.StepLaunchApp:
		raw, _ := json.Marshal(map[string]any{
			"serial":      serial,
			"packageName": step.PackageName,
		})
		res := s.toolLaunchApp(ctx, principal, raw)
		return unwrapToolCallResult(res)

	case protocol.StepStopApp:
		dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, serial)
		if err != nil {
			return "", err
		}
		pkg := strings.TrimSpace(step.PackageName)
		if pkg == "" {
			return "", errors.New("stopApp step requires packageName")
		}
		if dev.EffectivePlatform() == protocol.PlatformIOS {
			if !mcpIOSBundleIDRe.MatchString(pkg) {
				return "", fmt.Errorf("invalid iOS bundleId %q", pkg)
			}
		} else if err := protocol.ValidatePackageName(pkg); err != nil {
			return "", err
		}
		if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAppStop, protocol.AppPackagePayload{
			Serial:      dev.Serial,
			PackageName: pkg,
		}); err != nil {
			return "", err
		}
		s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
			Name:        "Stop " + pkg,
			Type:        protocol.StepStopApp,
			PackageName: pkg,
		})
		return fmt.Sprintf("stopped %s on %s", pkg, dev.Serial), nil

	case protocol.StepWaitMs:
		dev, _, err := s.resolveControllableOnlineDevice(ctx, principal, serial)
		if err != nil {
			return "", err
		}
		durMs := step.DurationMs
		if durMs <= 0 {
			durMs = 500
		} else if durMs > 30000 {
			durMs = 30000
		}
		timer := time.NewTimer(time.Duration(durMs) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
		s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
			Name:       fmt.Sprintf("Wait %dms", durMs),
			Type:       protocol.StepWaitMs,
			DurationMs: durMs,
		})
		return fmt.Sprintf("waited %dms", durMs), nil

	case protocol.StepTap:
		tapArgs := map[string]any{"serial": serial}
		if step.Target != nil {
			if step.Target.ResourceID != "" {
				tapArgs["resourceId"] = step.Target.ResourceID
			}
			if step.Target.Text != "" {
				tapArgs["text"] = step.Target.Text
			}
			if step.Target.ContentDesc != "" {
				tapArgs["accessibilityId"] = step.Target.ContentDesc
			}
			if step.Target.ResourceID == "" && step.Target.Text == "" && step.Target.ContentDesc == "" {
				tapArgs["x"] = step.Target.NormX
				tapArgs["y"] = step.Target.NormY
			}
		}
		if len(tapArgs) == 1 && strings.TrimSpace(step.Selector) != "" {
			switch step.Strategy {
			case protocol.LocatorID:
				tapArgs["resourceId"] = step.Selector
			case protocol.LocatorAccessibilityID:
				tapArgs["accessibilityId"] = step.Selector
			case protocol.LocatorCoordinates:
				parts := strings.SplitN(step.Selector, ",", 2)
				if len(parts) == 2 {
					x, xErr := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
					y, yErr := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
					if xErr == nil && yErr == nil {
						tapArgs["x"] = x
						tapArgs["y"] = y
					}
				}
			default:
				tapArgs["text"] = step.Selector
			}
		}
		raw, _ := json.Marshal(tapArgs)
		return unwrapToolCallResult(s.toolTap(ctx, principal, raw))

	case protocol.StepSwipe:
		var sx, sy float64 = 0.5, 0.8
		if step.Target != nil && (step.Target.NormX > 0 || step.Target.NormY > 0) {
			sx, sy = step.Target.NormX, step.Target.NormY
		}
		ex, ey := step.EndNormX, step.EndNormY
		if ex == 0 && ey == 0 {
			ex, ey = 0.5, 0.25
		}
		raw, _ := json.Marshal(map[string]any{
			"serial":     serial,
			"startX":     sx,
			"startY":     sy,
			"endX":       ex,
			"endY":       ey,
			"durationMs": step.DurationMs,
		})
		return unwrapToolCallResult(s.toolSwipe(ctx, principal, raw))

	case protocol.StepInputText:
		inArgs := map[string]any{
			"serial": serial,
			"text":   step.Text,
		}
		if step.Target != nil {
			if step.Target.ResourceID != "" {
				inArgs["resourceId"] = step.Target.ResourceID
			}
			if step.Target.Text != "" {
				inArgs["targetText"] = step.Target.Text
			}
		} else if strings.TrimSpace(step.Selector) != "" {
			if step.Strategy == protocol.LocatorID {
				inArgs["resourceId"] = step.Selector
			} else {
				inArgs["targetText"] = step.Selector
			}
		}
		raw, _ := json.Marshal(inArgs)
		return unwrapToolCallResult(s.toolInputText(ctx, principal, raw))

	case protocol.StepKeyEvent:
		var keyVal any = step.KeyCode
		if step.KeyCode <= 0 {
			if strings.TrimSpace(step.Text) != "" {
				keyVal = step.Text
			} else {
				keyVal = step.Selector
			}
		}
		raw, _ := json.Marshal(map[string]any{
			"serial": serial,
			"key":    keyVal,
		})
		return unwrapToolCallResult(s.toolPressKey(ctx, principal, raw))

	default:
		return "", fmt.Errorf("unsupported composite step type %q", step.Type)
	}
}

func unwrapToolCallResult(res ToolCallResult) (string, error) {
	var text string
	if len(res.Content) > 0 {
		text = res.Content[0].Text
	}
	if res.IsError {
		if strings.TrimSpace(text) == "" {
			text = "composite device step failed"
		}
		return "", errors.New(text)
	}
	return text, nil
}

// --- 16. run_device_shell (full / explicit custom profile only) ---

func (s *Server) toolRunDeviceShell(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial    string `json:"serial"`
		Command   string `json:"command"`
		TimeoutMs int    `json:"timeoutMs"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid run_device_shell arguments: %v", err)
	}
	cmdLine := strings.TrimSpace(args.Command)
	if cmdLine == "" {
		return errorTextResult("command is required")
	}
	if strings.ContainsRune(cmdLine, '\x00') {
		return errorTextResult("command must not contain NUL bytes")
	}

	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}
	platform := dev.EffectivePlatform()
	if platform == protocol.PlatformIOS {
		return errorTextResult("run_device_shell is only supported on Android and HarmonyOS devices")
	}

	timeoutMs := args.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = defaultDeviceShellTimeoutMs
	} else if timeoutMs > maxDeviceShellTimeoutMs {
		timeoutMs = maxDeviceShellTimeoutMs
	}
	timeout := time.Duration(timeoutMs) * time.Millisecond

	streamID, err := randomMCPID("raw_shell_mcp_", 8)
	if err != nil {
		return errorResult(err)
	}

	var rawSess *relay.RawStreamSession
	if s.relay != nil {
		rawSess = s.relay.GetOrCreateRawStreamWithOptions(streamID, relay.RawStreamOptions{
			Serial:      dev.Serial,
			OwnerUserID: principal.UserID,
		})
		defer s.relay.CloseRawStream(streamID)
	}

	ack, err := s.sendControl(ctx, ctrlSender, timeout, protocol.CtrlShellStart, protocol.ShellStartPayload{
		StreamID: streamID,
		Serial:   dev.Serial,
	})
	if err != nil {
		return errorResult(err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer stopCancel()
		_, _ = s.sendControl(stopCtx, ctrlSender, 2*time.Second, protocol.CtrlStreamStop, protocol.StreamStopPayload{
			StreamID: streamID,
		})
	}()

	s.audit(httpReq, principal, "mcp.shell.exec", "device", dev.Serial, fmt.Sprintf("cmd=%q", cmdLine))

	// If a mock or direct agent returned structured output immediately in ack.Data, honor it directly.
	if len(bytes.TrimSpace(ack.Data)) > 0 {
		var direct struct {
			Output string `json:"output"`
		}
		if json.Unmarshal(ack.Data, &direct) == nil && direct.Output != "" {
			return textResult(map[string]any{
				"ok":      true,
				"serial":  dev.Serial,
				"command": cmdLine,
				"output":  direct.Output,
			})
		}
		return textResult(string(ack.Data))
	}

	if rawSess == nil {
		return errorTextResult("mcp server: stream relay is not configured for run_device_shell")
	}

	shellCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	pipe := newOneShotShellViewerPipe(streamID, cmdLine+"\nexit\n", maxDeviceShellOutputBytes)
	serveErr := rawSess.ServeViewer(shellCtx, pipe)
	output := pipe.Output()
	if serveErr != nil && output == "" {
		return errorResult(fmt.Errorf("run_device_shell stream failed: %w", serveErr))
	}

	return textResult(map[string]any{
		"ok":      true,
		"serial":  dev.Serial,
		"command": cmdLine,
		"output":  output,
	})
}

type oneShotShellViewerPipe struct {
	sessionID string
	inCh      chan []byte
	closeCh   chan struct{}
	closeOnce sync.Once

	mu       sync.Mutex
	buf      bytes.Buffer
	maxBytes int
}

func newOneShotShellViewerPipe(sessionID, commandInput string, maxBytes int) *oneShotShellViewerPipe {
	inCh := make(chan []byte, 1)
	inCh <- []byte(commandInput)
	return &oneShotShellViewerPipe{
		sessionID: sessionID,
		inCh:      inCh,
		closeCh:   make(chan struct{}),
		maxBytes:  maxBytes,
	}
}

func (p *oneShotShellViewerPipe) SessionID() string {
	return p.sessionID
}

func (p *oneShotShellViewerPipe) SendBinaryFrame(_ context.Context, frame []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := p.maxBytes - p.buf.Len()
	if rem > 0 {
		if len(frame) > rem {
			frame = frame[:rem]
		}
		_, _ = p.buf.Write(frame)
	}
	return nil
}

func (p *oneShotShellViewerPipe) RecvBinaryFrame(ctx context.Context) ([]byte, error) {
	select {
	case payload := <-p.inCh:
		return payload, nil
	default:
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.closeCh:
		return nil, context.Canceled
	}
}

func (p *oneShotShellViewerPipe) Close() error {
	p.closeOnce.Do(func() {
		close(p.closeCh)
	})
	return nil
}

func (p *oneShotShellViewerPipe) Output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}
