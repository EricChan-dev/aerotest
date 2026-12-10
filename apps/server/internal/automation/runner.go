package automation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultStepTimeout  = 5000 * time.Millisecond
	DefaultPollInterval = 600 * time.Millisecond
)

// DeviceController abstracts headless device inspection and automation execution for Runner and SyncGroupManager.
type DeviceController interface {
	GetDevice(ctx context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error)
	DumpUIHierarchy(ctx context.Context, workspaceID, serial string) (protocol.UIHierarchyResult, error)
	ExecuteAction(ctx context.Context, workspaceID, serial string, action protocol.AutomationActionPayload) (protocol.AutomationActionResult, error)
	LaunchApp(ctx context.Context, workspaceID, serial, packageName string) error
	StopApp(ctx context.Context, workspaceID, serial, packageName string) error
}

// RunnerConfig configures the asynchronous automation playback Runner.
type RunnerConfig struct {
	Store        store.Store
	Controller   DeviceController
	Healer       LocatorHealer
	PollInterval time.Duration
}

// Runner executes multi-step automation TestCases asynchronously across 1..N devices
// with Playwright-style auto-waiting, Phase 3 LocatorHealer self-healing, and failure screenshot capture.
type Runner struct {
	store        store.Store
	ctrl         DeviceController
	pollInterval time.Duration

	mu       sync.RWMutex
	healer   LocatorHealer
	closing  bool
	closeCtx context.Context
	cancelFn context.CancelFunc
	wg       sync.WaitGroup
}

// NewRunner constructs a new automation TestCase playback Runner.
func NewRunner(cfg RunnerConfig) *Runner {
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
	}
	closeCtx, cancel := context.WithCancel(context.Background())
	return &Runner{
		store:        cfg.Store,
		ctrl:         cfg.Controller,
		pollInterval: poll,
		healer:       cfg.Healer,
		closeCtx:     closeCtx,
		cancelFn:     cancel,
	}
}

// SetHealer registers or clears the optional Phase 3 AI visual/semantic LocatorHealer.
func (r *Runner) SetHealer(h LocatorHealer) {
	r.mu.Lock()
	r.healer = h
	r.mu.Unlock()
}

// HasHealer reports whether a non-nil LocatorHealer is currently attached to Runner.
func (r *Runner) HasHealer() bool {
	return r.getHealer() != nil
}

func (r *Runner) getHealer() LocatorHealer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.healer
}

// Close cancels any in-flight asynchronous runs and waits for background workers to exit cleanly.
func (r *Runner) Close() error {
	r.mu.Lock()
	if !r.closing {
		r.closing = true
		r.cancelFn()
	}
	r.mu.Unlock()
	r.wg.Wait()
	return nil
}

// StartRun creates TestRun records (Status: "RUNNING") and launches asynchronous playback per target device.
func (r *Runner) StartRun(ctx context.Context, caseID string, deviceSerials []string) ([]protocol.TestRun, error) {
	ws := protocol.DefaultWorkspaceID
	if p, ok := auth.PrincipalFromContext(ctx); ok && strings.TrimSpace(p.WorkspaceID) != "" {
		ws = strings.TrimSpace(p.WorkspaceID)
	}
	return r.StartRunInWorkspace(ctx, ws, caseID, deviceSerials)
}

// StartRunInWorkspace validates workspace-scoped TestCase and devices, persists initial RUNNING TestRuns, and spawns workers.
func (r *Runner) StartRunInWorkspace(
	ctx context.Context,
	workspaceID, caseID string,
	deviceSerials []string,
) ([]protocol.TestRun, error) {
	if r.store == nil || r.ctrl == nil {
		return nil, errors.New("automation: Runner store and controller must not be nil")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		workspaceID = protocol.DefaultWorkspaceID
	}
	caseID = strings.TrimSpace(caseID)
	if caseID == "" {
		return nil, errors.New("automation: caseId must not be empty")
	}

	serials := dedupeSerials(deviceSerials)
	if len(serials) == 0 {
		return nil, errors.New("automation: at least one target device serial is required")
	}

	tc, err := r.store.GetTestCase(ctx, workspaceID, caseID)
	if err != nil {
		return nil, err
	}

	orderedSteps := make([]protocol.TestStep, len(tc.Steps))
	copy(orderedSteps, tc.Steps)
	sort.SliceStable(orderedSteps, func(i, j int) bool {
		return orderedSteps[i].Order < orderedSteps[j].Order
	})
	for i := range orderedSteps {
		if orderedSteps[i].Order <= 0 {
			orderedSteps[i].Order = i + 1
		}
		if strings.TrimSpace(orderedSteps[i].ID) == "" {
			orderedSteps[i].ID = fmt.Sprintf("step_%d", i+1)
		}
	}
	tc.Steps = orderedSteps

	devs := make([]protocol.DeviceSnapshot, 0, len(serials))
	for _, ser := range serials {
		d, dErr := r.ctrl.GetDevice(ctx, workspaceID, ser)
		if dErr != nil {
			return nil, dErr
		}
		devs = append(devs, d)
	}

	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return nil, errors.New("automation: runner is shutting down")
	}
	r.mu.Unlock()

	now := time.Now().UnixMilli()
	created := make([]protocol.TestRun, 0, len(devs))
	for _, dev := range devs {
		runID, idErr := randomAutoID("run_", 10)
		if idErr != nil {
			return nil, idErr
		}
		model := strings.TrimSpace(dev.Model)
		if model == "" {
			model = dev.Serial
		}
		run := protocol.TestRun{
			ID:           runID,
			WorkspaceID:  workspaceID,
			ProjectID:    tc.ProjectID,
			CaseID:       tc.ID,
			CaseName:     tc.Name,
			DeviceSerial: dev.Serial,
			DeviceModel:  model,
			Status:       protocol.TestRunStatusRunning,
			TotalSteps:   len(tc.Steps),
			Steps:        []protocol.StepRunResult{},
			StartedAt:    now,
		}
		if err := r.store.CreateTestRun(ctx, run); err != nil {
			return nil, err
		}
		created = append(created, run)
	}

	// Detach from short-lived HTTP request ctx while preserving Principal authorization context
	// and binding Principal.WorkspaceID strictly to run.WorkspaceID for multi-tenant AI self-healing & credit metering.
	bgBaseCtx := r.closeCtx
	if p, ok := auth.PrincipalFromContext(ctx); ok {
		p.WorkspaceID = workspaceID
		bgBaseCtx = auth.ContextWithPrincipal(bgBaseCtx, p)
	} else {
		bgBaseCtx = auth.ContextWithPrincipal(bgBaseCtx, auth.Principal{
			WorkspaceID: workspaceID,
		})
	}

	for i := range created {
		runCopy := created[i]
		devCopy := devs[i]
		tcCopy := tc

		r.mu.Lock()
		if r.closing {
			r.mu.Unlock()
			runCopy.Status = protocol.TestRunStatusFailed
			runCopy.FinishedAt = time.Now().UnixMilli()
			_ = r.store.UpdateTestRun(context.Background(), runCopy)
			created[i] = runCopy
			continue
		}
		r.wg.Add(1)
		r.mu.Unlock()

		go func() {
			defer r.wg.Done()
			r.executeDeviceRun(bgBaseCtx, tcCopy, devCopy, runCopy)
		}()
	}

	return created, nil
}

func (r *Runner) executeDeviceRun(
	ctx context.Context,
	tc protocol.TestCase,
	dev protocol.DeviceSnapshot,
	run protocol.TestRun,
) {
	results := make([]protocol.StepRunResult, 0, len(tc.Steps))
	aborted := false

	for idx, rawStep := range tc.Steps {
		if aborted || ctx.Err() != nil {
			results = append(results, protocol.StepRunResult{
				StepID: rawStep.ID,
				Order:  rawStep.Order,
				Name:   rawStep.Name,
				Type:   rawStep.Type,
				Status: protocol.StepStatusSkipped,
			})
			continue
		}

		step := r.hydrateStepFromElement(ctx, run.WorkspaceID, rawStep)
		if strings.TrimSpace(step.Name) == "" {
			step.Name = fmt.Sprintf("Step %d (%s)", idx+1, step.Type)
		}

		stepRes := r.executeSingleStep(ctx, run.WorkspaceID, dev, step)
		results = append(results, stepRes)

		switch stepRes.Status {
		case protocol.StepStatusPass:
			run.PassedSteps++
		case protocol.StepStatusHealed:
			run.HealedSteps++
		case protocol.StepStatusFail:
			run.FailedSteps++
			if step.OnError != protocol.StepErrorContinue {
				aborted = true
			}
		}

		run.Steps = results
		_ = r.store.UpdateTestRun(context.Background(), run)
	}

	run.Steps = results
	run.FinishedAt = time.Now().UnixMilli()
	notAllCompleted := len(tc.Steps) == 0 || (run.PassedSteps+run.HealedSteps) < len(tc.Steps)
	if run.FailedSteps > 0 || (ctx.Err() != nil && notAllCompleted) {
		run.Status = protocol.TestRunStatusFailed
	} else {
		run.Status = protocol.TestRunStatusPassed
	}
	_ = r.store.UpdateTestRun(context.Background(), run)
}

func (r *Runner) hydrateStepFromElement(ctx context.Context, workspaceID string, step protocol.TestStep) protocol.TestStep {
	elID := strings.TrimSpace(step.ElementID)
	if elID == "" || r.store == nil {
		return step
	}
	saved, err := r.store.GetElement(ctx, workspaceID, elID)
	if err != nil {
		return step
	}
	if step.Strategy == "" {
		step.Strategy = saved.Strategy
	}
	if step.Selector == "" {
		step.Selector = saved.Selector
	}
	if step.Target == nil {
		cp := saved.Semantic
		step.Target = &cp
	}
	return step
}

func (r *Runner) executeSingleStep(
	ctx context.Context,
	workspaceID string,
	dev protocol.DeviceSnapshot,
	step protocol.TestStep,
) protocol.StepRunResult {
	t0 := time.Now()
	res := protocol.StepRunResult{
		StepID: step.ID,
		Order:  step.Order,
		Name:   step.Name,
		Type:   step.Type,
		Status: protocol.StepStatusPass,
	}

	failStep := func(err error, captureScreenshot bool) protocol.StepRunResult {
		res.Status = protocol.StepStatusFail
		if err != nil {
			res.Error = err.Error()
		}
		if captureScreenshot && res.ScreenshotBase64 == "" {
			if shot, sErr := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
				Serial: dev.Serial,
				Action: protocol.AutomationActionScreenshot,
			}); sErr == nil {
				res.ScreenshotBase64 = shot.ScreenshotBase64
			}
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res
	}

	devW, devH := dev.Width, dev.Height
	if devW <= 0 {
		devW = 1080
	}
	if devH <= 0 {
		devH = 2400
	}

	switch step.Type {
	case protocol.StepWaitMs:
		dur := step.DurationMs
		if dur <= 0 {
			dur = 500
		}
		timer := time.NewTimer(time.Duration(dur) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return failStep(ctx.Err(), false)
		case <-timer.C:
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepKeyEvent:
		_, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial:  dev.Serial,
			Action:  protocol.AutomationActionKeyEvent,
			KeyCode: step.KeyCode,
		})
		if err != nil {
			return failStep(err, true)
		}
		res.MatchedBy = protocol.SyncMatchedByDirectAction
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepLaunchApp:
		pkg := firstNonEmpty(step.PackageName, step.Selector, step.Text)
		if err := r.ctrl.LaunchApp(ctx, workspaceID, dev.Serial, pkg); err != nil {
			return failStep(err, true)
		}
		res.MatchedBy = protocol.SyncMatchedByDirectAction
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepStopApp:
		pkg := firstNonEmpty(step.PackageName, step.Selector, step.Text)
		if err := r.ctrl.StopApp(ctx, workspaceID, dev.Serial, pkg); err != nil {
			return failStep(err, true)
		}
		res.MatchedBy = protocol.SyncMatchedByDirectAction
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepScreenshot:
		shot, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionScreenshot,
		})
		if err != nil {
			return failStep(err, false)
		}
		res.ScreenshotBase64 = shot.ScreenshotBase64
		res.MatchedBy = protocol.SyncMatchedByDirectAction
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepSwipe:
		startX, startY := scaleNormPoint(0.5, 0.75, devW, devH)
		if step.Target != nil && (step.Target.NormX > 0 || step.Target.NormY > 0) {
			startX, startY = scaleNormPoint(step.Target.NormX, step.Target.NormY, devW, devH)
		} else if step.Strategy != "" && step.Strategy != protocol.LocatorCoordinates {
			node, matchedBy, healedReason, shotB64, locErr := r.waitForNodeOrHeal(ctx, workspaceID, dev.Serial, step)
			if locErr != nil {
				res.ScreenshotBase64 = shotB64
				return failStep(locErr, true)
			}
			startX, startY = boundsCenter(node.Bounds)
			cp := node.Bounds
			res.ResolvedBounds = &cp
			res.MatchedBy = matchedBy
			if healedReason != "" {
				res.Status = protocol.StepStatusHealed
				res.HealingReason = healedReason
				res.ScreenshotBase64 = shotB64
			}
		}
		endX, endY := scaleNormPoint(step.EndNormX, step.EndNormY, devW, devH)
		dur := step.DurationMs
		if dur <= 0 {
			dur = 300
		}
		if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial:     dev.Serial,
			Action:     protocol.AutomationActionSwipe,
			X:          startX,
			Y:          startY,
			EndX:       endX,
			EndY:       endY,
			DurationMs: dur,
		}); err != nil {
			return failStep(err, true)
		}
		if res.MatchedBy == "" {
			res.MatchedBy = protocol.SyncMatchedByDirectAction
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepClearText, protocol.StepInputText:
		if hasStepElementTarget(step) {
			if step.Strategy == protocol.LocatorCoordinates {
				cx, cy := resolveCoordinateStepPoint(step, devW, devH)
				if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
					Serial: dev.Serial,
					Action: protocol.AutomationActionTap,
					X:      cx,
					Y:      cy,
				}); err != nil {
					return failStep(err, true)
				}
				res.MatchedBy = string(protocol.LocatorCoordinates)
			} else {
				node, matchedBy, healedReason, shotB64, locErr := r.waitForNodeOrHeal(ctx, workspaceID, dev.Serial, step)
				if locErr != nil {
					res.ScreenshotBase64 = shotB64
					return failStep(locErr, true)
				}
				cx, cy := boundsCenter(node.Bounds)
				if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
					Serial: dev.Serial,
					Action: protocol.AutomationActionTap,
					X:      cx,
					Y:      cy,
				}); err != nil {
					return failStep(err, true)
				}
				cp := node.Bounds
				res.ResolvedBounds = &cp
				res.MatchedBy = matchedBy
				if healedReason != "" {
					res.Status = protocol.StepStatusHealed
					res.HealingReason = healedReason
					res.ScreenshotBase64 = shotB64
				}
			}
		}

		actType := protocol.AutomationActionInputText
		if step.Type == protocol.StepClearText {
			actType = protocol.AutomationActionClearText
		}
		if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: actType,
			Text:   step.Text,
		}); err != nil {
			return failStep(err, true)
		}
		if res.MatchedBy == "" {
			res.MatchedBy = protocol.SyncMatchedByDirectAction
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepTap, protocol.StepDoubleTap, protocol.StepLongPress:
		if step.Strategy == protocol.LocatorCoordinates {
			cx, cy := resolveCoordinateStepPoint(step, devW, devH)
			if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
				Serial:     dev.Serial,
				Action:     string(step.Type),
				X:          cx,
				Y:          cy,
				DurationMs: step.DurationMs,
			}); err != nil {
				return failStep(err, true)
			}
			res.MatchedBy = string(protocol.LocatorCoordinates)
			res.DurationMs = time.Since(t0).Milliseconds()
			return res
		}

		node, matchedBy, healedReason, shotB64, locErr := r.waitForNodeOrHeal(ctx, workspaceID, dev.Serial, step)
		if locErr != nil {
			res.ScreenshotBase64 = shotB64
			return failStep(locErr, true)
		}
		cx, cy := boundsCenter(node.Bounds)
		if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial:     dev.Serial,
			Action:     string(step.Type),
			X:          cx,
			Y:          cy,
			DurationMs: step.DurationMs,
		}); err != nil {
			return failStep(err, true)
		}
		cp := node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = matchedBy
		if healedReason != "" {
			res.Status = protocol.StepStatusHealed
			res.HealingReason = healedReason
			res.ScreenshotBase64 = shotB64
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepAssertExists, protocol.StepAssertTextContains:
		node, matchedBy, healedReason, shotB64, locErr := r.waitForNodeOrHeal(ctx, workspaceID, dev.Serial, step)
		if locErr != nil {
			res.ScreenshotBase64 = shotB64
			return failStep(locErr, true)
		}
		cp := node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = matchedBy
		if healedReason != "" {
			res.Status = protocol.StepStatusHealed
			res.HealingReason = healedReason
			res.ScreenshotBase64 = shotB64
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	default:
		return failStep(fmt.Errorf("automation: unsupported step type %q", step.Type), false)
	}
}

func (r *Runner) waitForNodeOrHeal(
	ctx context.Context,
	workspaceID, serial string,
	step protocol.TestStep,
) (*protocol.UINode, string, string, string, error) {
	timeout := DefaultStepTimeout
	if step.TimeoutMs > 0 {
		timeout = time.Duration(step.TimeoutMs) * time.Millisecond
	}
	deadline := time.Now().Add(timeout)

	var (
		lastTree protocol.UIHierarchyResult
		hasTree  bool
		lastErr  error
	)

	for {
		if ctx.Err() != nil {
			return nil, "", "", "", ctx.Err()
		}
		tree, dumpErr := r.ctrl.DumpUIHierarchy(ctx, workspaceID, serial)
		if dumpErr == nil {
			lastTree = tree
			hasTree = true
			node, matchedBy, locErr := LocateStepNode(tree, step)
			if locErr == nil && node != nil {
				return node, matchedBy, "", "", nil
			}
			lastErr = locErr
		} else {
			lastErr = dumpErr
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		wait := r.pollInterval
		if remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, "", "", "", ctx.Err()
		case <-timer.C:
		}
	}

	// Standard locating timed out -> capture screenshot once (used both for Phase 3 Healer and failure evidence)
	var shotB64 string
	if shot, sErr := r.ctrl.ExecuteAction(ctx, workspaceID, serial, protocol.AutomationActionPayload{
		Serial: serial,
		Action: protocol.AutomationActionScreenshot,
	}); sErr == nil {
		shotB64 = shot.ScreenshotBase64
	}

	healer := r.getHealer()
	if healer != nil && hasTree {
		healedNode, reason, hErr := healer.HealLocator(ctx, step, lastTree, shotB64)
		if hErr == nil && healedNode != nil {
			if strings.TrimSpace(reason) == "" {
				reason = "healed by LocatorHealer"
			}
			return healedNode, "healed", reason, shotB64, nil
		}
	}

	if lastErr == nil {
		lastErr = ErrElementNotFound
	}
	return nil, "", "", shotB64, lastErr
}

func hasStepElementTarget(step protocol.TestStep) bool {
	return step.Strategy != "" || strings.TrimSpace(step.Selector) != "" || strings.TrimSpace(step.ElementID) != "" || step.Target != nil
}

func resolveCoordinateStepPoint(step protocol.TestStep, devW, devH int) (int, int) {
	if step.Target != nil && (step.Target.NormX > 0 || step.Target.NormY > 0) {
		return scaleNormPoint(step.Target.NormX, step.Target.NormY, devW, devH)
	}
	if parts := strings.Split(strings.TrimSpace(step.Selector), ","); len(parts) == 2 {
		xVal, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		yVal, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil {
			if xVal <= 1.0 && yVal <= 1.0 {
				return scaleNormPoint(xVal, yVal, devW, devH)
			}
			return int(math.Round(xVal)), int(math.Round(yVal))
		}
	}
	return devW / 2, devH / 2
}

func scaleNormPoint(normX, normY float64, width, height int) (int, int) {
	x := int(math.Round(clamp01(normX) * float64(width)))
	y := int(math.Round(clamp01(normY) * float64(height)))
	return x, y
}

func boundsCenter(b protocol.UIBounds) (int, int) {
	return (b.Left + b.Right) / 2, (b.Top + b.Bottom) / 2
}

func dedupeSerials(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, exists := seen[s]; exists {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func randomAutoID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
