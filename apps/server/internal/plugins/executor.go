package plugins

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	pluginToolTimeout = 15 * time.Second
	pluginHookTimeout = 10 * time.Second
)

var placeholderPattern = regexp.MustCompile(`\$\{([A-Za-z0-9_.-]+)\}`)

// CompositeStepExecutor executes a single interpolated protocol.TestStep on a target physical device.
type CompositeStepExecutor func(ctx context.Context, workspaceID, serial string, step protocol.TestStep) (string, error)

// InterpolateCompositeStep replaces ${key} placeholders across step fields using args and applies
// an optional positive args["durationMs"] override on waitMs steps.
func InterpolateCompositeStep(step protocol.TestStep, args map[string]any) protocol.TestStep {
	cp := step
	if step.Target != nil {
		t := *step.Target
		cp.Target = &t
	}
	cp.Name = interpolatePlaceholders(cp.Name, args)
	cp.PackageName = interpolatePlaceholders(cp.PackageName, args)
	cp.Text = interpolatePlaceholders(cp.Text, args)
	cp.Selector = interpolatePlaceholders(cp.Selector, args)
	if cp.Target != nil {
		cp.Target.PackageName = interpolatePlaceholders(cp.Target.PackageName, args)
		cp.Target.Text = interpolatePlaceholders(cp.Target.Text, args)
		cp.Target.ResourceID = interpolatePlaceholders(cp.Target.ResourceID, args)
		cp.Target.ResourceIDTail = interpolatePlaceholders(cp.Target.ResourceIDTail, args)
		cp.Target.ContentDesc = interpolatePlaceholders(cp.Target.ContentDesc, args)
	}
	if cp.Type == protocol.StepWaitMs {
		if dur, ok := extractPositiveInt(args, "durationMs"); ok {
			cp.DurationMs = dur
		}
	}
	return cp
}

func interpolatePlaceholders(raw string, args map[string]any) string {
	if raw == "" || !strings.Contains(raw, "${") || len(args) == 0 {
		return raw
	}
	return placeholderPattern.ReplaceAllStringFunc(raw, func(match string) string {
		sub := placeholderPattern.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		val, exists := args[sub[1]]
		if !exists || val == nil {
			return match
		}
		switch typed := val.(type) {
		case string:
			return typed
		case float64:
			if typed == math.Trunc(typed) {
				return strconv.FormatInt(int64(typed), 10)
			}
			return strconv.FormatFloat(typed, 'f', -1, 64)
		default:
			return fmt.Sprint(typed)
		}
	})
}

func extractPositiveInt(args map[string]any, key string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	raw, exists := args[key]
	if !exists || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case int:
		return v, v > 0
	case int64:
		return int(v), v > 0
	case float64:
		iv := int(math.Round(v))
		return iv, iv > 0
	case json.Number:
		if iv, err := v.Int64(); err == nil && iv > 0 {
			return int(iv), true
		}
	case string:
		if iv, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && iv > 0 {
			return iv, true
		}
	}
	return 0, false
}

// ExecuteQualifiedTool resolves a qualified "plugin_<slug>__<toolName>" identifier and executes the tool.
func (r *Registry) ExecuteQualifiedTool(
	ctx context.Context,
	workspaceID, qualifiedName string,
	args map[string]any,
	stepExec CompositeStepExecutor,
) (string, error) {
	trimmed := strings.TrimSpace(qualifiedName)
	slug, toolName, ok := ParseQualifiedToolName(trimmed)
	if !ok {
		return "", fmt.Errorf("plugins: invalid qualified plugin tool name %q", qualifiedName)
	}
	wsID := normalizePluginWorkspace(workspaceID)
	list, err := r.ListPlugins(ctx, wsID)
	if err != nil {
		return "", err
	}
	for _, rec := range list {
		for _, spec := range rec.Manifest.Tools {
			if QualifiedToolName(rec.PluginID, spec.Name) == trimmed {
				return r.executeRecordTool(ctx, wsID, rec, spec.Name, args, stepExec)
			}
		}
	}
	for _, rec := range list {
		if SanitizeSlug(rec.PluginID) == slug {
			return r.executeRecordTool(ctx, wsID, rec, toolName, args, stepExec)
		}
	}
	return "", ErrPluginNotFound
}

// ExecuteTool executes toolName on pluginID within workspaceID.
func (r *Registry) ExecuteTool(
	ctx context.Context,
	workspaceID, pluginID, toolName string,
	args map[string]any,
	stepExec CompositeStepExecutor,
) (string, error) {
	wsID := normalizePluginWorkspace(workspaceID)
	rec, err := r.GetPlugin(ctx, wsID, pluginID)
	if err != nil {
		return "", err
	}
	return r.executeRecordTool(ctx, wsID, rec, toolName, args, stepExec)
}

func (r *Registry) executeRecordTool(
	ctx context.Context,
	workspaceID string,
	rec protocol.InstalledPluginRecord,
	toolName string,
	args map[string]any,
	stepExec CompositeStepExecutor,
) (string, error) {
	if rec.Manifest.Kind == protocol.PluginKindScriptRunner && !r.allowScriptPlugins {
		return "", ErrScriptPluginsDisabled
	}
	if !rec.Enabled {
		return "", ErrPluginDisabled
	}

	wantTool := strings.TrimSpace(toolName)
	var found *protocol.PluginToolSpec
	for i := range rec.Manifest.Tools {
		if rec.Manifest.Tools[i].Name == wantTool {
			found = &rec.Manifest.Tools[i]
			break
		}
	}
	if found == nil {
		return "", ErrToolNotFound
	}

	safeArgs := args
	if safeArgs == nil {
		safeArgs = map[string]any{}
	}

	// 1. Composite macro steps (preset-skill or any tool declaring compositeSteps)
	if len(found.CompositeSteps) > 0 || rec.Manifest.Kind == protocol.PluginKindPresetSkill {
		return r.executeCompositeTool(ctx, workspaceID, rec.PluginID, *found, safeArgs, stepExec)
	}

	switch rec.Manifest.Kind {
	case protocol.PluginKindWebhookTool:
		return r.executeWebhookTool(ctx, workspaceID, rec.PluginID, *found, safeArgs)
	case protocol.PluginKindScriptRunner:
		return r.executeScriptTool(ctx, rec, *found, safeArgs)
	default:
		return "", fmt.Errorf("plugins: unsupported plugin kind %q", rec.Manifest.Kind)
	}
}

func (r *Registry) executeCompositeTool(
	ctx context.Context,
	workspaceID, pluginID string,
	tool protocol.PluginToolSpec,
	args map[string]any,
	stepExec CompositeStepExecutor,
) (string, error) {
	if len(tool.CompositeSteps) == 0 {
		return "", fmt.Errorf("plugins: composite tool %q in plugin %q defines no compositeSteps", tool.Name, pluginID)
	}
	if stepExec == nil {
		return "", errors.New("plugins: composite step executor is required to run composite macro tools")
	}
	serialRaw, _ := args["serial"].(string)
	serial := strings.TrimSpace(serialRaw)
	if serial == "" {
		return "", fmt.Errorf("plugins: composite tool %q requires non-empty 'serial' argument", tool.Name)
	}

	type stepOutcome struct {
		Order  int               `json:"order"`
		Name   string            `json:"name"`
		Type   protocol.StepType `json:"type"`
		Output string            `json:"output,omitempty"`
		Error  string            `json:"error,omitempty"`
	}

	outcomes := make([]stepOutcome, 0, len(tool.CompositeSteps))
	for idx, rawStep := range tool.CompositeSteps {
		step := InterpolateCompositeStep(rawStep, args)
		if step.Order <= 0 {
			step.Order = idx + 1
		}
		if strings.TrimSpace(step.Name) == "" {
			step.Name = fmt.Sprintf("Step %d (%s)", step.Order, step.Type)
		}
		out, err := stepExec(ctx, workspaceID, serial, step)
		if err != nil {
			if step.OnError == protocol.StepErrorContinue {
				outcomes = append(outcomes, stepOutcome{
					Order: step.Order,
					Name:  step.Name,
					Type:  step.Type,
					Error: err.Error(),
				})
				continue
			}
			return "", fmt.Errorf("plugins: composite tool %q step %d (%s) failed: %w", tool.Name, step.Order, step.Type, err)
		}
		outcomes = append(outcomes, stepOutcome{
			Order:  step.Order,
			Name:   step.Name,
			Type:   step.Type,
			Output: out,
		})
	}

	resBytes, err := json.Marshal(map[string]any{
		"ok":            true,
		"pluginId":      pluginID,
		"toolName":      tool.Name,
		"serial":        serial,
		"executedSteps": len(outcomes),
		"steps":         outcomes,
	})
	if err != nil {
		return "", err
	}
	return string(resBytes), nil
}

func (r *Registry) executeWebhookTool(
	ctx context.Context,
	workspaceID, pluginID string,
	tool protocol.PluginToolSpec,
	args map[string]any,
) (string, error) {
	parsedURL, err := ValidateOutboundHTTPURL(tool.EndpointURL)
	if err != nil {
		return "", err
	}
	method := strings.ToUpper(strings.TrimSpace(tool.Method))
	if method == "" {
		method = http.MethodPost
	}

	reqCtx, cancel := context.WithTimeout(ctx, pluginToolTimeout)
	defer cancel()

	var bodyReader io.Reader
	if method != http.MethodGet && method != http.MethodHead {
		payload := map[string]any{
			"workspaceId": workspaceID,
			"pluginId":    pluginID,
			"toolName":    tool.Name,
			"arguments":   args,
		}
		rawBody, mErr := json.Marshal(payload)
		if mErr != nil {
			return "", fmt.Errorf("plugins: marshal webhook tool payload: %w", mErr)
		}
		bodyReader = bytes.NewReader(rawBody)
	}

	req, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return "", fmt.Errorf("plugins: build webhook request: %w", err)
	}
	if bodyReader != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.8")
	req.Header.Set("User-Agent", "AeroTest-Plugin-Engine/0.3.0")
	for k, v := range tool.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("plugins: webhook tool %q request failed: %w", tool.Name, err)
	}
	defer resp.Body.Close()

	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPluginOutputBytes))
	if readErr != nil {
		return "", fmt.Errorf("plugins: read webhook tool %q response: %w", tool.Name, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		preview := strings.TrimSpace(string(respBytes))
		if len(preview) > 240 {
			preview = preview[:240] + "..."
		}
		return "", fmt.Errorf("plugins: webhook tool %q returned HTTP %d: %s", tool.Name, resp.StatusCode, preview)
	}
	return string(respBytes), nil
}

func (r *Registry) executeScriptTool(
	ctx context.Context,
	rec protocol.InstalledPluginRecord,
	tool protocol.PluginToolSpec,
	args map[string]any,
) (string, error) {
	if !r.allowScriptPlugins {
		return "", ErrScriptPluginsDisabled
	}
	if !strings.EqualFold(strings.TrimSpace(rec.Source), "disk") || strings.TrimSpace(rec.DirPath) == "" {
		return "", ErrScriptPluginDiskOnly
	}
	inputBytes, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("plugins: marshal script stdin JSON: %w", err)
	}
	return runBoundedPluginScript(ctx, rec.DirPath, tool.Runtime, tool.ScriptPath, inputBytes, pluginToolTimeout)
}

// DispatchHook delivers lifecycle event notifications across all enabled plugins in workspaceID
// subscribing to event (supporting HMAC-SHA256 signed webhooks and gated disk scripts). Never panics.
func (r *Registry) DispatchHook(
	ctx context.Context,
	workspaceID string,
	event protocol.PluginHookEvent,
	payload map[string]any,
) (errs []error) {
	defer func() {
		if rec := recover(); rec != nil {
			errs = append(errs, fmt.Errorf("plugins: recovered panic in DispatchHook(%s): %v", event, rec))
		}
	}()

	wsID := normalizePluginWorkspace(workspaceID)
	list, err := r.ListPlugins(ctx, wsID)
	if err != nil {
		return []error{err}
	}

	safePayload := payload
	if safePayload == nil {
		safePayload = map[string]any{}
	}

	for _, rec := range list {
		if !rec.Enabled {
			continue
		}
		for _, hook := range rec.Manifest.Hooks {
			if hook.Event != event {
				continue
			}
			if hErr := r.dispatchSingleHook(ctx, wsID, rec, hook, safePayload); hErr != nil {
				errs = append(errs, fmt.Errorf("plugin %s hook %s: %w", rec.PluginID, event, hErr))
			}
		}
	}
	return errs
}

func (r *Registry) dispatchSingleHook(
	ctx context.Context,
	workspaceID string,
	rec protocol.InstalledPluginRecord,
	hook protocol.PluginHookSpec,
	payload map[string]any,
) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	bodyBytes, err := json.Marshal(map[string]any{
		"event":       string(hook.Event),
		"workspaceId": workspaceID,
		"pluginId":    rec.PluginID,
		"timestamp":   time.Now().UnixMilli(),
		"payload":     payload,
	})
	if err != nil {
		return err
	}

	if strings.TrimSpace(hook.EndpointURL) != "" {
		parsedURL, uErr := ValidateOutboundHTTPURL(hook.EndpointURL)
		if uErr != nil {
			return uErr
		}
		hCtx, cancel := context.WithTimeout(ctx, pluginHookTimeout)
		defer cancel()

		req, rErr := http.NewRequestWithContext(hCtx, http.MethodPost, parsedURL.String(), bytes.NewReader(bodyBytes))
		if rErr != nil {
			return rErr
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("User-Agent", "AeroTest-Plugin-Engine/0.3.0")
		req.Header.Set("X-AeroTest-Hook-Event", string(hook.Event))
		if hook.Secret != "" {
			mac := hmac.New(sha256.New, []byte(hook.Secret))
			_, _ = mac.Write(bodyBytes)
			req.Header.Set("X-AeroTest-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}

		resp, dErr := r.httpClient.Do(req)
		if dErr != nil {
			return dErr
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxPluginOutputBytes))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			preview := strings.TrimSpace(string(respBytes))
			if len(preview) > 200 {
				preview = preview[:200] + "..."
			}
			return fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, preview)
		}
	}

	if strings.TrimSpace(hook.ScriptPath) != "" {
		if !r.allowScriptPlugins {
			return ErrScriptPluginsDisabled
		}
		if !strings.EqualFold(strings.TrimSpace(rec.Source), "disk") || strings.TrimSpace(rec.DirPath) == "" {
			return ErrScriptPluginDiskOnly
		}
		if _, sErr := runBoundedPluginScript(ctx, rec.DirPath, hook.Runtime, hook.ScriptPath, bodyBytes, pluginHookTimeout); sErr != nil {
			return sErr
		}
	}
	return nil
}

func runBoundedPluginScript(
	ctx context.Context,
	pluginDir, runtimeName, relScriptPath string,
	stdinJSON []byte,
	timeout time.Duration,
) (string, error) {
	realDir, safeScript, err := resolveSafeScriptPath(pluginDir, relScriptPath)
	if err != nil {
		return "", err
	}
	bin, err := resolveScriptRuntime(runtimeName)
	if err != nil {
		return "", err
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, safeScript)
	cmd.Dir = realDir
	cmd.Stdin = bytes.NewReader(stdinJSON)
	cmd.WaitDelay = 200 * time.Millisecond

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("plugins: open script stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return "", fmt.Errorf("plugins: open script stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("plugins: start script %q (%s): %w", relScriptPath, bin, err)
	}

	type readResult struct {
		data []byte
		err  error
	}
	outCh := make(chan readResult, 1)
	errCh := make(chan readResult, 1)

	go func() {
		b, rErr := io.ReadAll(io.LimitReader(stdoutPipe, maxPluginOutputBytes))
		_, _ = io.Copy(io.Discard, stdoutPipe)
		outCh <- readResult{data: b, err: rErr}
	}()
	go func() {
		b, rErr := io.ReadAll(io.LimitReader(stderrPipe, maxPluginOutputBytes))
		_, _ = io.Copy(io.Discard, stderrPipe)
		errCh <- readResult{data: b, err: rErr}
	}()

	waitErr := cmd.Wait()
	outRes := <-outCh
	errRes := <-errCh

	if waitErr != nil {
		errText := strings.TrimSpace(string(errRes.data))
		if len(errText) > 300 {
			errText = errText[:300] + "..."
		}
		if errText != "" {
			return "", fmt.Errorf("plugins: script %q failed (%v): %s", relScriptPath, waitErr, errText)
		}
		return "", fmt.Errorf("plugins: script %q failed: %w", relScriptPath, waitErr)
	}
	if outRes.err != nil && !errors.Is(outRes.err, os.ErrClosed) {
		return "", fmt.Errorf("plugins: read script %q stdout: %w", relScriptPath, outRes.err)
	}
	return strings.TrimSpace(string(outRes.data)), nil
}

func resolveScriptRuntime(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "sh":
		return "sh", nil
	case "bash":
		return "bash", nil
	case "python3", "python":
		return "python3", nil
	case "node":
		return "node", nil
	default:
		return "", fmt.Errorf("plugins: unsupported script runtime %q (expected python3, node, sh, or bash)", raw)
	}
}

func resolveSafeScriptPath(pluginDir, relScriptPath string) (realPluginDir string, realScript string, err error) {
	trimmedRel := strings.TrimSpace(relScriptPath)
	if trimmedRel == "" {
		return "", "", errors.New("plugins: scriptPath must not be empty")
	}
	if strings.ContainsRune(trimmedRel, '\x00') {
		return "", "", errors.New("plugins: scriptPath must not contain NUL bytes")
	}
	if strings.HasPrefix(trimmedRel, "/") || strings.HasPrefix(trimmedRel, `\`) || filepath.IsAbs(trimmedRel) {
		return "", "", fmt.Errorf("plugins: scriptPath %q must be relative to plugin directory", relScriptPath)
	}

	absBase, err := filepath.Abs(strings.TrimSpace(pluginDir))
	if err != nil {
		return "", "", fmt.Errorf("plugins: resolve plugin directory %q: %w", pluginDir, err)
	}
	realBase, err := filepath.EvalSymlinks(absBase)
	if err != nil {
		return "", "", fmt.Errorf("plugins: evaluate plugin directory %q: %w", pluginDir, err)
	}

	candidate := filepath.Join(realBase, filepath.FromSlash(strings.ReplaceAll(trimmedRel, `\`, "/")))
	lexRel, err := filepath.Rel(realBase, candidate)
	if err != nil || lexRel == "." || lexRel == ".." || strings.HasPrefix(lexRel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("plugins: scriptPath %q escapes plugin directory", relScriptPath)
	}

	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", fmt.Errorf("plugins: resolve script file %q: %w", relScriptPath, err)
	}
	targetRel, err := filepath.Rel(realBase, realTarget)
	if err != nil || targetRel == "." || targetRel == ".." || strings.HasPrefix(targetRel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("plugins: resolved scriptPath %q escapes plugin directory via symlink", relScriptPath)
	}

	info, err := os.Stat(realTarget)
	if err != nil {
		return "", "", fmt.Errorf("plugins: stat script file %q: %w", relScriptPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("plugins: scriptPath %q must reference a regular file", relScriptPath)
	}
	return realBase, realTarget, nil
}
