package automation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultStepTimeout          = 5000 * time.Millisecond
	DefaultIfExistsTapTimeout   = 1500 * time.Millisecond
	DefaultPollInterval         = 600 * time.Millisecond
	MaxIncludeCaseDepth         = 3
	MaxPopupDismissalsPerStep   = 2
	MaxPopupWatcherLabelRunes   = 24
	MaxExtractRegexPatternBytes = 2048
)

var (
	// ErrConcurrencyLimitExceeded indicates the workspace's max_concurrent_runs quota is saturated.
	ErrConcurrencyLimitExceeded = errors.New("automation: workspace concurrent run limit exceeded")

	varPlaceholderPattern = regexp.MustCompile(`\$\{([A-Za-z0-9_.-]+)\}`)
)

// DefaultPopupWatcherRules returns the built-in permission & promo dialog auto-dismissal rules
// covering Android, iOS, and HarmonyOS system/app popups in Chinese and English.
func DefaultPopupWatcherRules() []protocol.PopupWatcherRule {
	return []protocol.PopupWatcherRule{
		{ID: "pw_allow_cn", Name: "允许权限", MatchText: "允许", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_always_allow_cn", Name: "始终允许", MatchText: "始终允许", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_while_using_cn", Name: "仅在使用中允许", MatchText: "仅在使用中允许", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_skip_cn", Name: "跳过开屏/引导", MatchText: "跳过", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_got_it_cn", Name: "我知道了", MatchText: "我知道了", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_agree_cn", Name: "同意协议", MatchText: "同意", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_allow_en", Name: "Allow Permission", MatchText: "Allow", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_while_using_en", Name: "While using the app", MatchText: "While using the app", Action: protocol.AutomationActionTap, Enabled: true},
		{ID: "pw_skip_en", Name: "Skip Intro/Promo", MatchText: "Skip", Action: protocol.AutomationActionTap, Enabled: true},
	}
}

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
	Store                 store.Store
	Controller            DeviceController
	Healer                LocatorHealer
	PollInterval          time.Duration
	EnforceWorkspaceQuota bool
}

// Runner executes multi-step automation TestCases and multi-case TestSuites asynchronously across 1..N devices
// with Playwright-style auto-waiting, variable interpolation/extraction, popup auto-dismissal, and AI self-healing.
type Runner struct {
	store        store.Store
	ctrl         DeviceController
	pollInterval time.Duration

	mu           sync.RWMutex
	healer       LocatorHealer
	enforceQuota bool
	activeRuns   map[string]int
	closing      bool
	closeCtx     context.Context
	cancelFn     context.CancelFunc
	wg           sync.WaitGroup
}

// NewRunner constructs a new automation TestCase & TestSuite playback Runner.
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
		enforceQuota: cfg.EnforceWorkspaceQuota,
		activeRuns:   make(map[string]int),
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

// SetEnforceWorkspaceQuota enables or disables atomic workspace max_concurrent_runs quota enforcement.
func (r *Runner) SetEnforceWorkspaceQuota(enabled bool) {
	r.mu.Lock()
	r.enforceQuota = enabled
	r.mu.Unlock()
}

// ActiveDeviceRuns returns the number of currently executing device workers in workspaceID.
func (r *Runner) ActiveDeviceRuns(workspaceID string) int {
	ws := normalizeRunnerWorkspace(workspaceID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeRuns[ws]
}

func (r *Runner) reserveConcurrencySlots(ctx context.Context, workspaceID string, slots int) (func(), error) {
	if slots <= 0 {
		return func() {}, nil
	}
	wsID := normalizeRunnerWorkspace(workspaceID)

	var maxConc int
	r.mu.RLock()
	enforce := r.enforceQuota
	r.mu.RUnlock()

	if enforce && r.store != nil {
		if wsRec, err := r.store.GetWorkspace(ctx, wsID); err == nil && wsRec.MaxConcurrentRuns > 0 {
			maxConc = wsRec.MaxConcurrentRuns
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return nil, errors.New("automation: runner is shutting down")
	}
	cur := r.activeRuns[wsID]
	if enforce && maxConc > 0 && cur+slots > maxConc {
		return nil, fmt.Errorf("%w: workspace %q allows %d concurrent device runs (active=%d, requested=%d)",
			ErrConcurrencyLimitExceeded, wsID, maxConc, cur, slots)
	}
	r.activeRuns[wsID] = cur + slots

	var once sync.Once
	release := func() {
		once.Do(func() {
			r.mu.Lock()
			rem := r.activeRuns[wsID] - slots
			if rem <= 0 {
				delete(r.activeRuns, wsID)
			} else {
				r.activeRuns[wsID] = rem
			}
			r.mu.Unlock()
		})
	}
	return release, nil
}

func (r *Runner) releaseSingleSlot(workspaceID string) {
	wsID := normalizeRunnerWorkspace(workspaceID)
	r.mu.Lock()
	rem := r.activeRuns[wsID] - 1
	if rem <= 0 {
		delete(r.activeRuns, wsID)
	} else {
		r.activeRuns[wsID] = rem
	}
	r.mu.Unlock()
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

// StartRunInWorkspace validates workspace-scoped TestCase and devices, expands sub-cases,
// persists initial RUNNING TestRuns, and spawns per-device workers.
func (r *Runner) StartRunInWorkspace(
	ctx context.Context,
	workspaceID, caseID string,
	deviceSerials []string,
) ([]protocol.TestRun, error) {
	if r.store == nil || r.ctrl == nil {
		return nil, errors.New("automation: Runner store and controller must not be nil")
	}
	workspaceID = normalizeRunnerWorkspace(workspaceID)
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

	expandedSteps, err := r.expandTestCaseSteps(ctx, workspaceID, tc)
	if err != nil {
		return nil, err
	}
	tc.Steps = expandedSteps

	proj := r.loadProjectOrDefault(ctx, workspaceID, tc.ProjectID)

	devs := make([]protocol.DeviceSnapshot, 0, len(serials))
	for _, ser := range serials {
		d, dErr := r.ctrl.GetDevice(ctx, workspaceID, ser)
		if dErr != nil {
			return nil, dErr
		}
		devs = append(devs, d)
	}

	releaseAll, err := r.reserveConcurrencySlots(ctx, workspaceID, len(devs))
	if err != nil {
		return nil, err
	}

	now := time.Now().UnixMilli()
	created := make([]protocol.TestRun, 0, len(devs))
	for _, dev := range devs {
		runID, idErr := randomAutoID("run_", 10)
		if idErr != nil {
			releaseAll()
			return nil, idErr
		}
		model := strings.TrimSpace(dev.Model)
		if model == "" {
			model = dev.Serial
		}
		run := protocol.TestRun{
			ID:           runID,
			WorkspaceID:  workspaceID,
			ProjectID:    normalizeRunnerProjectID(tc.ProjectID),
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
			releaseAll()
			return nil, err
		}
		created = append(created, run)
	}

	bgBaseCtx := r.buildDetachedWorkerContext(ctx, workspaceID)

	for i := range created {
		runCopy := created[i]
		devCopy := devs[i]
		tcCopy := tc
		projCopy := proj

		r.mu.Lock()
		if r.closing {
			r.mu.Unlock()
			r.releaseSingleSlot(workspaceID)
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
			defer r.releaseSingleSlot(workspaceID)
			r.executeDeviceRunWithEnv(bgBaseCtx, tcCopy, devCopy, runCopy, &projCopy, nil)
		}()
	}

	return created, nil
}

func (r *Runner) buildDetachedWorkerContext(reqCtx context.Context, workspaceID string) context.Context {
	bgBaseCtx := r.closeCtx
	if p, ok := auth.PrincipalFromContext(reqCtx); ok {
		p.WorkspaceID = workspaceID
		bgBaseCtx = auth.ContextWithPrincipal(bgBaseCtx, p)
	} else {
		bgBaseCtx = auth.ContextWithPrincipal(bgBaseCtx, auth.Principal{
			WorkspaceID: workspaceID,
		})
	}
	return bgBaseCtx
}

func (r *Runner) loadProjectOrDefault(ctx context.Context, workspaceID, projectID string) protocol.Project {
	projID := normalizeRunnerProjectID(projectID)
	if r.store != nil {
		if p, err := r.store.GetProject(ctx, workspaceID, projID); err == nil {
			return p
		}
	}
	return protocol.Project{
		ID:          projID,
		WorkspaceID: workspaceID,
	}
}

// expandTestCaseSteps recursively expands StepIncludeCase steps within (workspaceID, tc.ProjectID)
// up to MaxIncludeCaseDepth (3), detecting cycles and missing references cleanly.
func (r *Runner) expandTestCaseSteps(
	ctx context.Context,
	workspaceID string,
	tc protocol.TestCase,
) ([]protocol.TestStep, error) {
	projectID := normalizeRunnerProjectID(tc.ProjectID)
	ancestors := []string{strings.TrimSpace(tc.ID)}

	expanded, err := r.expandStepsRecursive(ctx, workspaceID, projectID, tc.Steps, ancestors, 0, "")
	if err != nil {
		return nil, err
	}

	usedIDs := make(map[string]int, len(expanded))
	for i := range expanded {
		expanded[i].Order = i + 1
		baseID := strings.TrimSpace(expanded[i].ID)
		if baseID == "" {
			baseID = fmt.Sprintf("step_%d", i+1)
		}
		usedIDs[baseID]++
		if usedIDs[baseID] > 1 {
			expanded[i].ID = fmt.Sprintf("%s_%d", baseID, i+1)
		} else {
			expanded[i].ID = baseID
		}
	}
	return expanded, nil
}

func (r *Runner) expandStepsRecursive(
	ctx context.Context,
	workspaceID, projectID string,
	rawSteps []protocol.TestStep,
	ancestors []string,
	depth int,
	namePrefix string,
) ([]protocol.TestStep, error) {
	ordered := make([]protocol.TestStep, len(rawSteps))
	copy(ordered, rawSteps)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Order < ordered[j].Order
	})

	out := make([]protocol.TestStep, 0, len(ordered))
	for i, step := range ordered {
		stepName := strings.TrimSpace(step.Name)
		if step.Type != protocol.StepIncludeCase {
			cp := cloneTestStep(step)
			if stepName == "" {
				stepName = fmt.Sprintf("Step %d (%s)", i+1, step.Type)
			}
			if namePrefix != "" {
				cp.Name = fmt.Sprintf("[%s] %s", namePrefix, stepName)
			} else {
				cp.Name = stepName
			}
			out = append(out, cp)
			continue
		}

		refID := firstNonEmpty(step.RefCaseID, step.Selector)
		if refID == "" {
			return nil, fmt.Errorf("automation: includeCase step %q requires non-empty refCaseId", firstNonEmpty(step.Name, step.ID))
		}
		if slices.Contains(ancestors, refID) {
			chain := append(append([]string(nil), ancestors...), refID)
			return nil, fmt.Errorf("automation: includeCase cycle detected (%s)", strings.Join(chain, " -> "))
		}
		nextDepth := depth + 1
		if nextDepth > MaxIncludeCaseDepth {
			return nil, fmt.Errorf("automation: includeCase max nesting depth (%d) exceeded when including %q", MaxIncludeCaseDepth, refID)
		}
		if r.store == nil {
			return nil, errors.New("automation: store is required to resolve includeCase")
		}

		subTC, err := r.store.GetTestCase(ctx, workspaceID, refID)
		if err != nil {
			return nil, fmt.Errorf("automation: includeCase referenced case %q not found: %w", refID, err)
		}
		if normalizeRunnerProjectID(subTC.ProjectID) != projectID {
			return nil, fmt.Errorf("automation: includeCase referenced case %q belongs to different project %q (expected %q)",
				refID, subTC.ProjectID, projectID)
		}

		subLabel := firstNonEmpty(stepName, subTC.Name, subTC.ID)
		nextPrefix := subLabel
		if namePrefix != "" {
			nextPrefix = namePrefix + " / " + subLabel
		}
		nextAncestors := append(append([]string(nil), ancestors...), refID)
		subExpanded, err := r.expandStepsRecursive(ctx, workspaceID, projectID, subTC.Steps, nextAncestors, nextDepth, nextPrefix)
		if err != nil {
			return nil, err
		}
		out = append(out, subExpanded...)
	}
	return out, nil
}

func cloneTestStep(step protocol.TestStep) protocol.TestStep {
	cp := step
	if step.Target != nil {
		t := *step.Target
		cp.Target = &t
	}
	return cp
}

func initRuntimeVars(proj protocol.Project, tc protocol.TestCase, dev protocol.DeviceSnapshot, sharedVars map[string]string) map[string]string {
	vars := make(map[string]string, len(proj.Variables)+len(sharedVars)+4)
	vars["DEVICE_SERIAL"] = dev.Serial
	vars["DEVICE_MODEL"] = firstNonEmpty(dev.Model, dev.Serial)
	vars["PROJECT_ID"] = normalizeRunnerProjectID(firstNonEmpty(tc.ProjectID, proj.ID))
	vars["CASE_ID"] = tc.ID

	for k, v := range proj.Variables {
		key := strings.TrimSpace(k)
		if key != "" {
			vars[key] = v
		}
	}
	for k, v := range sharedVars {
		key := strings.TrimSpace(k)
		if key != "" && key != "CASE_ID" {
			vars[key] = v
		}
	}
	return vars
}

func interpolateString(raw string, vars map[string]string) string {
	if !strings.Contains(raw, "${") {
		return raw
	}
	return varPlaceholderPattern.ReplaceAllStringFunc(raw, func(match string) string {
		key := match[2 : len(match)-1]
		if val, ok := vars[key]; ok {
			return val
		}
		if key == "TIMESTAMP" {
			return strconv.FormatInt(time.Now().UnixMilli(), 10)
		}
		return match
	})
}

func interpolateStep(step protocol.TestStep, vars map[string]string) protocol.TestStep {
	out := cloneTestStep(step)
	out.Selector = interpolateString(out.Selector, vars)
	out.Text = interpolateString(out.Text, vars)
	out.PackageName = interpolateString(out.PackageName, vars)
	if out.Target != nil {
		out.Target.PackageName = interpolateString(out.Target.PackageName, vars)
		out.Target.ResourceID = interpolateString(out.Target.ResourceID, vars)
		out.Target.ResourceIDTail = interpolateString(out.Target.ResourceIDTail, vars)
		out.Target.Text = interpolateString(out.Target.Text, vars)
		out.Target.ContentDesc = interpolateString(out.Target.ContentDesc, vars)
		if out.Target.ResourceIDTail == "" && out.Target.ResourceID != "" {
			out.Target.ResourceIDTail = protocol.ExtractResourceIDTail(out.Target.ResourceID)
		}
	}
	return out
}

func filterEnabledWatchers(rules []protocol.PopupWatcherRule) []protocol.PopupWatcherRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]protocol.PopupWatcherRule, 0, len(rules))
	for _, r := range rules {
		if r.Enabled && strings.TrimSpace(r.MatchText) != "" {
			out = append(out, r)
		}
	}
	return out
}

func (r *Runner) executeDeviceRun(
	ctx context.Context,
	tc protocol.TestCase,
	dev protocol.DeviceSnapshot,
	run protocol.TestRun,
) {
	r.executeDeviceRunWithEnv(ctx, tc, dev, run, nil, nil)
}

func (r *Runner) executeDeviceRunWithEnv(
	ctx context.Context,
	tc protocol.TestCase,
	dev protocol.DeviceSnapshot,
	run protocol.TestRun,
	preloadedProj *protocol.Project,
	sharedVars map[string]string,
) protocol.TestRun {
	var proj protocol.Project
	if preloadedProj != nil {
		proj = *preloadedProj
	} else {
		proj = r.loadProjectOrDefault(ctx, run.WorkspaceID, firstNonEmpty(tc.ProjectID, run.ProjectID))
	}

	// Expand any unexpanded includeCase steps if executeDeviceRun was invoked directly in tests.
	hasInclude := false
	for _, st := range tc.Steps {
		if st.Type == protocol.StepIncludeCase {
			hasInclude = true
			break
		}
	}
	if hasInclude {
		expanded, err := r.expandTestCaseSteps(ctx, run.WorkspaceID, tc)
		if err != nil {
			run.TotalSteps = 1
			run.FailedSteps = 1
			run.Steps = []protocol.StepRunResult{{
				StepID: "include_expand_error",
				Order:  1,
				Name:   "Expand includeCase",
				Type:   protocol.StepIncludeCase,
				Status: protocol.StepStatusFail,
				Error:  err.Error(),
			}}
			run.Status = protocol.TestRunStatusFailed
			run.FinishedAt = time.Now().UnixMilli()
			if r.store != nil {
				_ = r.store.UpdateTestRun(context.Background(), run)
			}
			return run
		}
		tc.Steps = expanded
		run.TotalSteps = len(tc.Steps)
	}

	vars := initRuntimeVars(proj, tc, dev, sharedVars)
	enabledWatchers := filterEnabledWatchers(proj.PopupWatchers)

	results := make([]protocol.StepRunResult, 0, len(tc.Steps))
	aborted := false
	optionalSkippedSteps := 0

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
		step = interpolateStep(step, vars)
		if strings.TrimSpace(step.Name) == "" {
			step.Name = fmt.Sprintf("Step %d (%s)", idx+1, step.Type)
		}

		stepRes := r.executeSingleStep(ctx, run.WorkspaceID, dev, step, vars, enabledWatchers)
		results = append(results, stepRes)

		switch stepRes.Status {
		case protocol.StepStatusPass:
			run.PassedSteps++
		case protocol.StepStatusHealed:
			run.HealedSteps++
		case protocol.StepStatusSkipped:
			optionalSkippedSteps++
		case protocol.StepStatusFail:
			run.FailedSteps++
			if step.OnError != protocol.StepErrorContinue {
				aborted = true
			}
		}

		if stepRes.ExtractedVar != "" && sharedVars != nil {
			sharedVars[stepRes.ExtractedVar] = stepRes.ExtractedValue
		}

		run.Steps = results
		if r.store != nil {
			_ = r.store.UpdateTestRun(context.Background(), run)
		}
	}

	run.Steps = results
	run.FinishedAt = time.Now().UnixMilli()
	completedSteps := run.PassedSteps + run.HealedSteps + optionalSkippedSteps
	notAllCompleted := len(tc.Steps) == 0 || completedSteps < len(tc.Steps)
	if run.FailedSteps > 0 || (ctx.Err() != nil && notAllCompleted) {
		run.Status = protocol.TestRunStatusFailed
	} else {
		run.Status = protocol.TestRunStatusPassed
	}
	if r.store != nil {
		_ = r.store.UpdateTestRun(context.Background(), run)
	}
	return run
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
	vars map[string]string,
	enabledWatchers []protocol.PopupWatcherRule,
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
			locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultStepTimeout, true, enabledWatchers)
			res.DismissedPopups = locOut.dismissedPopups
			if locOut.err != nil {
				res.ScreenshotBase64 = locOut.shotB64
				return failStep(locOut.err, true)
			}
			startX, startY = boundsCenter(locOut.node.Bounds)
			cp := locOut.node.Bounds
			res.ResolvedBounds = &cp
			res.MatchedBy = locOut.matchedBy
			if locOut.healedReason != "" {
				res.Status = protocol.StepStatusHealed
				res.HealingReason = locOut.healedReason
				res.ScreenshotBase64 = locOut.shotB64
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
				locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultStepTimeout, true, enabledWatchers)
				res.DismissedPopups = locOut.dismissedPopups
				if locOut.err != nil {
					res.ScreenshotBase64 = locOut.shotB64
					return failStep(locOut.err, true)
				}
				cx, cy := boundsCenter(locOut.node.Bounds)
				if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
					Serial: dev.Serial,
					Action: protocol.AutomationActionTap,
					X:      cx,
					Y:      cy,
				}); err != nil {
					return failStep(err, true)
				}
				cp := locOut.node.Bounds
				res.ResolvedBounds = &cp
				res.MatchedBy = locOut.matchedBy
				if locOut.healedReason != "" {
					res.Status = protocol.StepStatusHealed
					res.HealingReason = locOut.healedReason
					res.ScreenshotBase64 = locOut.shotB64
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

		locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultStepTimeout, true, enabledWatchers)
		res.DismissedPopups = locOut.dismissedPopups
		if locOut.err != nil {
			res.ScreenshotBase64 = locOut.shotB64
			return failStep(locOut.err, true)
		}
		cx, cy := boundsCenter(locOut.node.Bounds)
		if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial:     dev.Serial,
			Action:     string(step.Type),
			X:          cx,
			Y:          cy,
			DurationMs: step.DurationMs,
		}); err != nil {
			return failStep(err, true)
		}
		cp := locOut.node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = locOut.matchedBy
		if locOut.healedReason != "" {
			res.Status = protocol.StepStatusHealed
			res.HealingReason = locOut.healedReason
			res.ScreenshotBase64 = locOut.shotB64
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepIfExistsTap:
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
			res.DurationMs = time.Since(t0).Milliseconds()
			return res
		}

		locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultIfExistsTapTimeout, false, nil)
		if locOut.err != nil {
			if ctx.Err() != nil {
				return failStep(ctx.Err(), false)
			}
			res.Status = protocol.StepStatusSkipped
			res.DurationMs = time.Since(t0).Milliseconds()
			return res
		}
		cx, cy := boundsCenter(locOut.node.Bounds)
		if _, err := r.ctrl.ExecuteAction(ctx, workspaceID, dev.Serial, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionTap,
			X:      cx,
			Y:      cy,
		}); err != nil {
			return failStep(err, true)
		}
		cp := locOut.node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = locOut.matchedBy
		res.Status = protocol.StepStatusPass
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepExtractText:
		saveAs := strings.TrimSpace(step.SaveAs)
		if saveAs == "" {
			return failStep(errors.New("automation: extractText step requires non-empty saveAs variable name"), false)
		}
		var compiledPattern *regexp.Regexp
		if step.ExtractPattern != "" {
			if len(step.ExtractPattern) > MaxExtractRegexPatternBytes {
				return failStep(fmt.Errorf("automation: extractPattern exceeds %d bytes limit", MaxExtractRegexPatternBytes), false)
			}
			re, reErr := regexp.Compile(step.ExtractPattern)
			if reErr != nil {
				return failStep(fmt.Errorf("automation: invalid extractPattern regex %q: %w", step.ExtractPattern, reErr), false)
			}
			compiledPattern = re
		}

		locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultStepTimeout, true, enabledWatchers)
		res.DismissedPopups = locOut.dismissedPopups
		if locOut.err != nil {
			res.ScreenshotBase64 = locOut.shotB64
			return failStep(locOut.err, true)
		}

		cp := locOut.node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = locOut.matchedBy
		if locOut.healedReason != "" {
			res.Status = protocol.StepStatusHealed
			res.HealingReason = locOut.healedReason
			res.ScreenshotBase64 = locOut.shotB64
		}

		rawVal := strings.TrimSpace(locOut.node.Text)
		if rawVal == "" {
			rawVal = strings.TrimSpace(locOut.node.ContentDesc)
		}
		extracted := rawVal
		if compiledPattern != nil {
			m := compiledPattern.FindStringSubmatch(rawVal)
			if len(m) == 0 {
				return failStep(fmt.Errorf("automation: extractPattern %q did not match node text %q", step.ExtractPattern, rawVal), true)
			}
			if len(m) > 1 {
				extracted = m[1]
			} else {
				extracted = m[0]
			}
		}

		if vars != nil {
			vars[saveAs] = extracted
		}
		res.ExtractedVar = saveAs
		res.ExtractedValue = extracted
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	case protocol.StepAssertExists, protocol.StepAssertTextContains:
		locOut := r.waitForNodeWithWatchers(ctx, workspaceID, dev.Serial, step, DefaultStepTimeout, true, enabledWatchers)
		res.DismissedPopups = locOut.dismissedPopups
		if locOut.err != nil {
			res.ScreenshotBase64 = locOut.shotB64
			return failStep(locOut.err, true)
		}
		cp := locOut.node.Bounds
		res.ResolvedBounds = &cp
		res.MatchedBy = locOut.matchedBy
		if locOut.healedReason != "" {
			res.Status = protocol.StepStatusHealed
			res.HealingReason = locOut.healedReason
			res.ScreenshotBase64 = locOut.shotB64
		}
		res.DurationMs = time.Since(t0).Milliseconds()
		return res

	default:
		return failStep(fmt.Errorf("automation: unsupported step type %q", step.Type), false)
	}
}

type locateWaitOutcome struct {
	node            *protocol.UINode
	matchedBy       string
	healedReason    string
	shotB64         string
	dismissedPopups []string
	err             error
}

func (r *Runner) waitForNodeWithWatchers(
	ctx context.Context,
	workspaceID, serial string,
	step protocol.TestStep,
	defaultTimeout time.Duration,
	allowHeal bool,
	enabledWatchers []protocol.PopupWatcherRule,
) locateWaitOutcome {
	timeout := defaultTimeout
	if timeout <= 0 {
		timeout = DefaultStepTimeout
	}
	if step.TimeoutMs > 0 {
		timeout = time.Duration(step.TimeoutMs) * time.Millisecond
	}
	deadline := time.Now().Add(timeout)

	var (
		lastTree        protocol.UIHierarchyResult
		hasTree         bool
		lastErr         error
		dismissedPopups []string
	)

	for {
		if ctx.Err() != nil {
			return locateWaitOutcome{dismissedPopups: dismissedPopups, err: ctx.Err()}
		}
		tree, dumpErr := r.ctrl.DumpUIHierarchy(ctx, workspaceID, serial)
		if dumpErr == nil {
			lastTree = tree
			hasTree = true
			node, matchedBy, locErr := LocateStepNode(tree, step)
			if locErr == nil && node != nil {
				return locateWaitOutcome{
					node:            node,
					matchedBy:       matchedBy,
					dismissedPopups: dismissedPopups,
				}
			}
			lastErr = locErr

			// Target node not found in current tree: check Popup Watchers (max 2 dismissals per step).
			if len(enabledWatchers) > 0 && len(dismissedPopups) < MaxPopupDismissalsPerStep {
				if popupNode, matchedRule, matchedLabel := findPopupWatcherTarget(tree, enabledWatchers); popupNode != nil {
					dismissStart := time.Now()
					cx, cy := boundsCenter(popupNode.Bounds)
					_, tapErr := r.ctrl.ExecuteAction(ctx, workspaceID, serial, protocol.AutomationActionPayload{
						Serial: serial,
						Action: protocol.AutomationActionTap,
						X:      cx,
						Y:      cy,
					})
					if tapErr == nil {
						ruleName := firstNonEmpty(matchedRule.Name, matchedRule.MatchText)
						dismissedPopups = append(dismissedPopups, fmt.Sprintf("%s (%s)", ruleName, matchedLabel))

						settleWait := min(250*time.Millisecond, r.pollInterval)
						timer := time.NewTimer(settleWait)
						select {
						case <-ctx.Done():
							timer.Stop()
							return locateWaitOutcome{dismissedPopups: dismissedPopups, err: ctx.Err()}
						case <-timer.C:
						}
						// Do not penalize the step's locator timeout budget for dismissing an unexpected popup.
						deadline = deadline.Add(time.Since(dismissStart))
						continue
					}
				}
			}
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
			return locateWaitOutcome{dismissedPopups: dismissedPopups, err: ctx.Err()}
		case <-timer.C:
		}
	}

	if !allowHeal {
		if lastErr == nil {
			lastErr = ErrElementNotFound
		}
		return locateWaitOutcome{
			dismissedPopups: dismissedPopups,
			err:             lastErr,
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
			return locateWaitOutcome{
				node:            healedNode,
				matchedBy:       "healed",
				healedReason:    reason,
				shotB64:         shotB64,
				dismissedPopups: dismissedPopups,
			}
		}
	}

	if lastErr == nil {
		lastErr = ErrElementNotFound
	}
	return locateWaitOutcome{
		shotB64:         shotB64,
		dismissedPopups: dismissedPopups,
		err:             lastErr,
	}
}

func findPopupWatcherTarget(
	tree protocol.UIHierarchyResult,
	rules []protocol.PopupWatcherRule,
) (*protocol.UINode, protocol.PopupWatcherRule, string) {
	w, h := tree.Width, tree.Height
	if w <= 0 || h <= 0 {
		iw, ih := inferTreeDimensions(&tree.Root)
		if w <= 0 {
			w = iw
		}
		if h <= 0 {
			h = ih
		}
	}
	screenArea := float64(w * h)

	var (
		foundNode  *protocol.UINode
		foundRule  protocol.PopupWatcherRule
		foundLabel string
	)

	var walk func(n *protocol.UINode, ancestors []*protocol.UINode)
	walk = func(n *protocol.UINode, ancestors []*protocol.UINode) {
		if n == nil || foundNode != nil {
			return
		}
		if n.Enabled && n.ClassName != "hierarchy" && hasNonZeroBounds(n.Bounds) {
			hasClickableAnc, promotableParent := findClickableAncestors(ancestors, screenArea)
			if n.Clickable || (promotableParent != nil && hasClickableAnc) {
				for _, candLabel := range []string{strings.TrimSpace(n.Text), strings.TrimSpace(n.ContentDesc)} {
					if candLabel == "" || len([]rune(candLabel)) > MaxPopupWatcherLabelRunes {
						continue
					}
					for _, rule := range rules {
						if !rule.Enabled {
							continue
						}
						if matchesPopupWatcherLabel(candLabel, rule.MatchText) {
							target := n
							if !target.Clickable && promotableParent != nil {
								target = promotableParent
							}
							cp := *target
							foundNode = &cp
							foundRule = rule
							foundLabel = candLabel
							return
						}
					}
				}
			}
		}

		nextAnc := append(ancestors, n)
		for i := range n.Children {
			walk(&n.Children[i], nextAnc)
			if foundNode != nil {
				return
			}
		}
	}

	walk(&tree.Root, nil)
	return foundNode, foundRule, foundLabel
}

func matchesPopupWatcherLabel(label, rawMatchText string) bool {
	label = strings.TrimSpace(label)
	matchText := strings.TrimSpace(rawMatchText)
	if label == "" || matchText == "" {
		return false
	}
	if strings.EqualFold(label, matchText) {
		return true
	}

	labelRunes := []rune(label)
	matchRunes := []rune(matchText)
	if len(labelRunes) <= len(matchRunes) {
		return false
	}
	if !strings.EqualFold(string(labelRunes[:len(matchRunes)]), matchText) {
		return false
	}

	nextRune := labelRunes[len(matchRunes)]
	// Prevent partial word false positives such as "Allow" matching "Allowance".
	if unicode.IsLetter(nextRune) {
		return false
	}
	rest := strings.TrimSpace(string(labelRunes[len(matchRunes):]))
	if len([]rune(rest)) > 8 {
		return false
	}
	return unicode.IsSpace(nextRune) || unicode.IsDigit(nextRune) ||
		nextRune == '(' || nextRune == '（' || nextRune == '|' || nextRune == ':' || nextRune == '-'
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

func normalizeRunnerWorkspace(ws string) string {
	ws = strings.TrimSpace(ws)
	if ws == "" {
		return protocol.DefaultWorkspaceID
	}
	return ws
}

func normalizeRunnerProjectID(projID string) string {
	projID = strings.TrimSpace(projID)
	if projID == "" {
		return protocol.DefaultProjectID
	}
	return projID
}

func randomAutoID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
