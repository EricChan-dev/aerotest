package harness

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	maxSessionsPerWorkspace = 100
	subscriberBufferSize    = 64
	defaultExportProjectID  = "proj_default"
	defaultWaitTimeout      = 30 * time.Minute
)

var (
	ErrSessionNotFound = errors.New("harness: session not found")
	ErrDeviceBusy      = errors.New("harness: device is busy and leased by another user")
	ErrDeviceOffline   = errors.New("harness: device is offline")
	ErrInvalidRequest  = errors.New("harness: invalid request")
	ErrInvalidState    = errors.New("harness: invalid session state transition")
)

// DeviceOps abstracts physical device inspection, lease management, UI dump, screenshots,
// action execution, and logcat crash reading for the Agentic Harness Engine.
type DeviceOps interface {
	GetDevice(ctx context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error)
	AcquireHeadlessLease(ctx context.Context, workspaceID, serial, ownerUserID, ownerName, ownerRole string) (sessionID string, err error)
	ReleaseHeadlessLease(ctx context.Context, sessionID string) error
	DumpUI(ctx context.Context, workspaceID, serial string) (protocol.UIHierarchyResult, error)
	CaptureScreenshotBase64(ctx context.Context, workspaceID, serial string) (string, error)
	ExecuteStep(ctx context.Context, workspaceID, serial string, step protocol.TestStep) (string, error)
	ReadRecentErrorLogs(ctx context.Context, workspaceID, serial string, maxLines int) ([]string, error)
}

// EngineConfig configures the AeroTest Agentic Harness Execution Engine.
type EngineConfig struct {
	Store         store.Store
	DeviceOps     DeviceOps
	Plugins       *plugins.Registry
	MCPConnectors *mcp.ConnectorManager
	AIClient      *ai.Client
	StepTimeout   time.Duration
	WaitTimeout   time.Duration
	StepDelay     time.Duration
}

// StartSessionRequest specifies parameters for launching an autonomous Agentic Harness session.
type StartSessionRequest struct {
	WorkspaceID      string   `json:"workspaceId,omitempty"`
	ProjectID        string   `json:"projectId,omitempty"`
	PrimarySerial    string   `json:"primarySerial"`
	SecondarySerials []string `json:"secondarySerials,omitempty"`
	PresetID         string   `json:"presetId,omitempty"`
	Goal             string   `json:"goal"`
	MaxSteps         int      `json:"maxSteps,omitempty"`
	CallerUserID     string   `json:"-"`
	CallerName       string   `json:"-"`
	CallerRole       string   `json:"-"`
}

type sessionRuntime struct {
	mu             sync.Mutex
	session        protocol.HarnessSession
	seq            int64
	cancel         context.CancelFunc
	wakeupCh       chan struct{}
	acquiredLease  bool
	leaseSessionID string
	loopTracker    *LoopTracker
	visitedRefs    map[string]bool
	subs           map[uint64]chan protocol.HarnessEvent
	nextSubID      uint64
}

// Engine orchestrates autonomous Agentic Harness sessions with SSE event streaming,
// human-in-the-loop pause/steer/resume, safety guardrails, plugin hooks, and TestCase export.
type Engine struct {
	store         store.Store
	ops           DeviceOps
	plugins       *plugins.Registry
	mcpConnectors *mcp.ConnectorManager
	aiClient      *ai.Client
	stepTimeout   time.Duration
	waitTimeout   time.Duration
	stepDelay     time.Duration

	mu          sync.RWMutex
	byWorkspace map[string][]*sessionRuntime
	byKey       map[string]*sessionRuntime

	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup
}

// NewEngine constructs a new Agentic Harness Execution Engine.
func NewEngine(cfg EngineConfig) *Engine {
	aiClient := cfg.AIClient
	if aiClient == nil {
		aiClient = ai.NewClient(nil)
	}
	waitTimeout := cfg.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultWaitTimeout
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &Engine{
		store:         cfg.Store,
		ops:           cfg.DeviceOps,
		plugins:       cfg.Plugins,
		mcpConnectors: cfg.MCPConnectors,
		aiClient:      aiClient,
		stepTimeout:   ClampStepTimeout(cfg.StepTimeout),
		waitTimeout:   waitTimeout,
		stepDelay:     cfg.StepDelay,
		byWorkspace:   make(map[string][]*sessionRuntime),
		byKey:         make(map[string]*sessionRuntime),
		baseCtx:       baseCtx,
		baseCancel:    baseCancel,
	}
}

// Close cancels all running Harness sessions and waits for background goroutines to exit cleanly.
func (e *Engine) Close() {
	e.baseCancel()
	e.mu.RLock()
	rts := make([]*sessionRuntime, 0, len(e.byKey))
	for _, rt := range e.byKey {
		rts = append(rts, rt)
	}
	e.mu.RUnlock()

	for _, rt := range rts {
		rt.mu.Lock()
		if rt.cancel != nil {
			rt.cancel()
		}
		signalWakeup(rt.wakeupCh)
		rt.mu.Unlock()
	}
	e.wg.Wait()
}

// ListPresets returns all built-in Harness presets merged with enabled plugin-contributed presets.
func (e *Engine) ListPresets(ctx context.Context, workspaceID string) ([]protocol.HarnessPreset, error) {
	wsID := normalizeWorkspace(workspaceID)
	out := BuiltInPresets()
	if e.plugins != nil {
		pluginPresets, err := e.plugins.ListActivePresets(ctx, wsID)
		if err != nil {
			return nil, err
		}
		out = append(out, pluginPresets...)
	}
	return out, nil
}

// StartSession validates the device lease coexistence rule, creates a new HarnessSession,
// and launches the asynchronous Sense-Think-Act execution loop.
func (e *Engine) StartSession(ctx context.Context, req StartSessionRequest) (protocol.HarnessSession, error) {
	if e.ops == nil {
		return protocol.HarnessSession{}, errors.New("harness: device operations provider is not configured")
	}
	wsID := normalizeWorkspace(req.WorkspaceID)
	primary := strings.TrimSpace(req.PrimarySerial)
	if primary == "" {
		return protocol.HarnessSession{}, fmt.Errorf("%w: primarySerial is required", ErrInvalidRequest)
	}

	presetID := strings.TrimSpace(req.PresetID)
	goal := strings.TrimSpace(req.Goal)
	maxSteps := req.MaxSteps

	if presetID != "" {
		presets, _ := e.ListPresets(ctx, wsID)
		for _, p := range presets {
			if p.ID == presetID {
				if goal == "" {
					goal = strings.TrimSpace(p.Prompt)
				}
				if maxSteps <= 0 && p.SuggestedMaxSteps > 0 {
					maxSteps = p.SuggestedMaxSteps
				}
				break
			}
		}
	}
	if goal == "" {
		return protocol.HarnessSession{}, fmt.Errorf("%w: goal or valid presetId is required", ErrInvalidRequest)
	}
	maxSteps = ClampMaxSteps(maxSteps)

	// Lease coexistence rule:
	// - IDLE -> acquire headless lease (released on finish)
	// - BUSY & same OwnerUserID -> reuse live viewing lease (NOT released on finish)
	// - BUSY & different OwnerUserID -> ErrDeviceBusy
	dev, err := e.ops.GetDevice(ctx, wsID, primary)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	if dev.State == protocol.DeviceStateOffline {
		return protocol.HarnessSession{}, ErrDeviceOffline
	}

	var acquiredNew bool
	var leaseSessionID string
	callerID := strings.TrimSpace(req.CallerUserID)
	callerName := strings.TrimSpace(req.CallerName)
	if callerName == "" {
		callerName = callerID
	}

	if dev.State == protocol.DeviceStateBusy {
		ownerID := ""
		if dev.Lease != nil {
			ownerID = strings.TrimSpace(dev.Lease.OwnerUserID)
		}
		if callerID == "" || ownerID == "" || ownerID != callerID {
			return protocol.HarnessSession{}, ErrDeviceBusy
		}
		// Reuse caller's existing live viewing lease; do NOT release on finish.
		acquiredNew = false
	} else {
		sid, lErr := e.ops.AcquireHeadlessLease(ctx, wsID, primary, callerID, callerName, req.CallerRole)
		if lErr != nil {
			return protocol.HarnessSession{}, lErr
		}
		acquiredNew = true
		leaseSessionID = sid
	}

	nowMs := time.Now().UnixMilli()
	sessionID := newHarnessID("harn_")
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = defaultExportProjectID
	}
	plannerMode := resolvePlannerMode(ctx, e.store, wsID)

	secondaries := make([]string, 0, len(req.SecondarySerials))
	for _, s := range req.SecondarySerials {
		trimmed := strings.TrimSpace(s)
		if trimmed != "" && trimmed != primary {
			secondaries = append(secondaries, trimmed)
		}
	}

	sess := protocol.HarnessSession{
		ID:               sessionID,
		WorkspaceID:      wsID,
		ProjectID:        projectID,
		PrimarySerial:    primary,
		SecondarySerials: secondaries,
		PresetID:         presetID,
		Goal:             goal,
		Status:           protocol.HarnessStatusRunning,
		MaxSteps:         maxSteps,
		CurrentStep:      0,
		PlannerMode:      plannerMode,
		Messages: []protocol.HarnessMessage{
			{
				Role:      "user",
				Content:   goal,
				Timestamp: nowMs,
			},
		},
		Steps:     []protocol.HarnessStep{},
		CreatedBy: callerName,
		StartedAt: nowMs,
		UpdatedAt: nowMs,
	}

	runCtx, cancel := context.WithCancel(e.baseCtx)
	rt := &sessionRuntime{
		session:        sess,
		cancel:         cancel,
		wakeupCh:       make(chan struct{}, 1),
		acquiredLease:  acquiredNew,
		leaseSessionID: leaseSessionID,
		loopTracker:    NewLoopTracker(),
		visitedRefs:    make(map[string]bool),
		subs:           make(map[uint64]chan protocol.HarnessEvent),
	}

	e.mu.Lock()
	e.byKey[sessionKey(wsID, sessionID)] = rt
	list := append(e.byWorkspace[wsID], rt)
	if len(list) > maxSessionsPerWorkspace {
		evictIdx := 0
		for i, cand := range list {
			cand.mu.Lock()
			term := isTerminalStatus(cand.session.Status)
			cand.mu.Unlock()
			if term {
				evictIdx = i
				break
			}
		}
		evicted := list[evictIdx]
		evicted.mu.Lock()
		evID := evicted.session.ID
		if !isTerminalStatus(evicted.session.Status) {
			if evicted.cancel != nil {
				evicted.cancel()
			}
			signalWakeup(evicted.wakeupCh)
		}
		evicted.mu.Unlock()
		delete(e.byKey, sessionKey(wsID, evID))
		list = append(list[:evictIdx], list[evictIdx+1:]...)
	}
	e.byWorkspace[wsID] = list
	e.mu.Unlock()

	e.fireHookAsync(wsID, protocol.HookOnTaskStart, map[string]any{
		"sessionId":     sessionID,
		"primarySerial": primary,
		"presetId":      presetID,
		"goal":          goal,
	})

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.runSessionLoop(runCtx, rt)
	}()

	return cloneSession(sess), nil
}

// GetSession returns a thread-safe snapshot of a HarnessSession.
func (e *Engine) GetSession(workspaceID, sessionID string) (protocol.HarnessSession, error) {
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return cloneSession(rt.session), nil
}

// ListSessions returns up to limit sessions for workspaceID ordered newest first.
func (e *Engine) ListSessions(workspaceID string, limit int) []protocol.HarnessSession {
	wsID := normalizeWorkspace(workspaceID)
	if limit <= 0 || limit > maxSessionsPerWorkspace {
		limit = maxSessionsPerWorkspace
	}
	e.mu.RLock()
	rts := append([]*sessionRuntime(nil), e.byWorkspace[wsID]...)
	e.mu.RUnlock()

	out := make([]protocol.HarnessSession, 0, min(len(rts), limit))
	for i := len(rts) - 1; i >= 0 && len(out) < limit; i-- {
		rts[i].mu.Lock()
		out = append(out, cloneSession(rts[i].session))
		rts[i].mu.Unlock()
	}
	return out
}

// PauseSession pauses a running HarnessSession.
func (e *Engine) PauseSession(workspaceID, sessionID string) (protocol.HarnessSession, error) {
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if isTerminalStatus(rt.session.Status) {
		return protocol.HarnessSession{}, fmt.Errorf("%w: session is already %s", ErrInvalidState, rt.session.Status)
	}
	rt.session.Status = protocol.HarnessStatusPaused
	rt.session.UpdatedAt = time.Now().UnixMilli()
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.paused", &snap, nil, "会话已暂停")
	return snap, nil
}

// ResumeSession resumes a PAUSED or WAITING_HUMAN HarnessSession.
func (e *Engine) ResumeSession(workspaceID, sessionID string) (protocol.HarnessSession, error) {
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if isTerminalStatus(rt.session.Status) {
		return protocol.HarnessSession{}, fmt.Errorf("%w: session is already %s", ErrInvalidState, rt.session.Status)
	}
	rt.session.Status = protocol.HarnessStatusRunning
	rt.session.WaitReason = ""
	rt.session.UpdatedAt = time.Now().UnixMilli()
	rt.loopTracker.Reset()
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.resumed", &snap, nil, "会话已恢复执行")
	signalWakeup(rt.wakeupCh)
	return snap, nil
}

// SteerSession appends a live human instruction to the session and optionally auto-resumes it.
func (e *Engine) SteerSession(workspaceID, sessionID, instruction string, autoResume bool) (protocol.HarnessSession, error) {
	text := strings.TrimSpace(instruction)
	if text == "" {
		return protocol.HarnessSession{}, fmt.Errorf("%w: instruction must not be empty", ErrInvalidRequest)
	}
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if isTerminalStatus(rt.session.Status) {
		return protocol.HarnessSession{}, fmt.Errorf("%w: cannot steer finished session (%s)", ErrInvalidState, rt.session.Status)
	}
	nowMs := time.Now().UnixMilli()
	rt.session.Messages = append(rt.session.Messages, protocol.HarnessMessage{
		Role:      "user",
		Content:   text,
		Timestamp: nowMs,
	})
	rt.session.UpdatedAt = nowMs
	rt.loopTracker.Reset()
	if autoResume && (rt.session.Status == protocol.HarnessStatusPaused || rt.session.Status == protocol.HarnessStatusWaitingHuman) {
		rt.session.Status = protocol.HarnessStatusRunning
		rt.session.WaitReason = ""
	}
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.steered", &snap, nil, text)
	signalWakeup(rt.wakeupCh)
	return snap, nil
}

// CancelSession cancels an active HarnessSession cleanly.
func (e *Engine) CancelSession(workspaceID, sessionID string) (protocol.HarnessSession, error) {
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessSession{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !isTerminalStatus(rt.session.Status) {
		nowMs := time.Now().UnixMilli()
		rt.session.Status = protocol.HarnessStatusCancelled
		rt.session.WaitReason = ""
		if rt.session.Summary == "" {
			rt.session.Summary = "会话已由人工取消"
		}
		rt.session.UpdatedAt = nowMs
		rt.session.FinishedAt = nowMs
		if rt.cancel != nil {
			rt.cancel()
		}
		snap := cloneSession(rt.session)
		rt.broadcastLocked("session.cancelled", &snap, nil, "会话已取消")
		signalWakeup(rt.wakeupCh)
		return snap, nil
	}
	return cloneSession(rt.session), nil
}

// SubscribeEvents registers a buffered SSE subscriber and returns an immediate session.snapshot event.
func (e *Engine) SubscribeEvents(
	workspaceID, sessionID string,
) (protocol.HarnessEvent, <-chan protocol.HarnessEvent, func(), error) {
	rt, err := e.lookupRuntime(workspaceID, sessionID)
	if err != nil {
		return protocol.HarnessEvent{}, nil, nil, err
	}
	rt.mu.Lock()
	rt.nextSubID++
	subID := rt.nextSubID
	ch := make(chan protocol.HarnessEvent, subscriberBufferSize)
	rt.subs[subID] = ch
	snap := cloneSession(rt.session)
	initial := protocol.HarnessEvent{
		Seq:       rt.seq,
		Type:      "session.snapshot",
		Timestamp: time.Now().UnixMilli(),
		Session:   &snap,
	}
	rt.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			rt.mu.Lock()
			delete(rt.subs, subID)
			rt.mu.Unlock()
		})
	}
	return initial, ch, unsub, nil
}

// ExportToTestCase converts all recorded successful device steps in a HarnessSession into a
// persisted protocol.TestCase in Store and sets session.ExportedCaseID.
func (e *Engine) ExportToTestCase(
	ctx context.Context,
	workspaceID, sessionID, projectID, caseName string,
) (protocol.TestCase, error) {
	if e.store == nil {
		return protocol.TestCase{}, errors.New("harness: persistence store is not configured")
	}
	wsID := normalizeWorkspace(workspaceID)
	rt, err := e.lookupRuntime(wsID, sessionID)
	if err != nil {
		return protocol.TestCase{}, err
	}

	rt.mu.Lock()
	sessCopy := cloneSession(rt.session)
	rt.mu.Unlock()

	recorded := make([]protocol.TestStep, 0, len(sessCopy.Steps))
	for _, stp := range sessCopy.Steps {
		if stp.Status != "ok" || stp.RecordedStep == nil {
			continue
		}
		cp := *stp.RecordedStep
		if stp.RecordedStep.Target != nil {
			t := *stp.RecordedStep.Target
			cp.Target = &t
		}
		cp.Order = len(recorded) + 1
		if strings.TrimSpace(cp.ID) == "" {
			cp.ID = fmt.Sprintf("step_%d", cp.Order)
		}
		recorded = append(recorded, cp)
	}
	if len(recorded) == 0 {
		return protocol.TestCase{}, fmt.Errorf("%w: session has no recorded device steps to export", ErrInvalidRequest)
	}

	projID := strings.TrimSpace(projectID)
	if projID == "" {
		projID = strings.TrimSpace(sessCopy.ProjectID)
	}
	if projID == "" {
		projID = defaultExportProjectID
	}
	name := strings.TrimSpace(caseName)
	if name == "" {
		name = "Harness: " + truncatePromptField(sessCopy.Goal, 48)
	}

	nowMs := time.Now().UnixMilli()
	tc := protocol.TestCase{
		ID:          newHarnessID("case_"),
		WorkspaceID: wsID,
		ProjectID:   projID,
		Name:        name,
		Description: fmt.Sprintf("Exported from Agentic Harness session %s (%s)", sessCopy.ID, sessCopy.Goal),
		Platform:    "android",
		Tags:        []string{"harness", "ai-generated"},
		Steps:       recorded,
		CreatedAt:   nowMs,
		UpdatedAt:   nowMs,
	}
	if err := e.store.CreateOrUpdateTestCase(ctx, tc); err != nil {
		return protocol.TestCase{}, err
	}

	rt.mu.Lock()
	rt.session.ExportedCaseID = tc.ID
	rt.session.UpdatedAt = time.Now().UnixMilli()
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.updated", &snap, nil, "已导出为自动化测试用例 "+tc.ID)
	rt.mu.Unlock()

	return tc, nil
}

// --- Background Sense-Think-Act Execution Loop ---

func (e *Engine) runSessionLoop(ctx context.Context, rt *sessionRuntime) {
	defer func() {
		rt.mu.Lock()
		acq := rt.acquiredLease
		leaseID := rt.leaseSessionID
		wsID := rt.session.WorkspaceID
		sessID := rt.session.ID
		status := rt.session.Status
		summary := rt.session.Summary
		if !isTerminalStatus(status) {
			nowMs := time.Now().UnixMilli()
			if ctx.Err() != nil {
				rt.session.Status = protocol.HarnessStatusCancelled
				if rt.session.Summary == "" {
					rt.session.Summary = "会话已取消"
				}
			} else {
				rt.session.Status = protocol.HarnessStatusCompleted
				if rt.session.Summary == "" {
					rt.session.Summary = fmt.Sprintf("已达到最大步数 %d，任务自动结束。", rt.session.MaxSteps)
				}
			}
			rt.session.UpdatedAt = nowMs
			rt.session.FinishedAt = nowMs
			status = rt.session.Status
			summary = rt.session.Summary
			snap := cloneSession(rt.session)
			rt.broadcastLocked("session.finished", &snap, nil, summary)
		}
		rt.mu.Unlock()

		if acq && leaseID != "" {
			relCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = e.ops.ReleaseHeadlessLease(relCtx, leaseID)
			cancel()
		}

		e.fireHookAsync(wsID, protocol.HookAfterTaskComplete, map[string]any{
			"sessionId": sessID,
			"status":    string(status),
			"summary":   summary,
		})
	}()

	for {
		if !e.waitUntilRunnable(ctx, rt) {
			return
		}

		rt.mu.Lock()
		if rt.session.CurrentStep >= rt.session.MaxSteps {
			rt.mu.Unlock()
			return
		}
		stepIdx := rt.session.CurrentStep + 1
		wsID := rt.session.WorkspaceID
		primary := rt.session.PrimarySerial
		secondaries := append([]string(nil), rt.session.SecondarySerials...)
		presetID := rt.session.PresetID
		goal := rt.session.Goal
		maxSteps := rt.session.MaxSteps
		messages := append([]protocol.HarnessMessage(nil), rt.session.Messages...)
		history := append([]protocol.HarnessStep(nil), rt.session.Steps...)
		visitedCopy := make(map[string]bool, len(rt.visitedRefs))
		for k, v := range rt.visitedRefs {
			visitedCopy[k] = v
		}
		rt.mu.Unlock()

		stepCtx, stepCancel := context.WithTimeout(ctx, e.stepTimeout)

		// 1. SENSE: Dump UI hierarchy & compress
		uiRes, dumpErr := e.ops.DumpUI(stepCtx, wsID, primary)
		if dumpErr != nil {
			stepCancel()
			if ctx.Err() != nil {
				return
			}
			e.finishWithStatus(rt, protocol.HarnessStatusFailed, "抓取设备 UI 树失败: "+dumpErr.Error())
			return
		}
		elements, uiFP := CompressUIHierarchy(&uiRes.Root, DefaultMaxCompactElements)

		// Guardrail 1: Human gate screen detection (CAPTCHA / Biometric)
		if shouldPause, reason := DetectHumanGateScreen(elements); shouldPause {
			stepCancel()
			e.pauseForHuman(rt, reason)
			continue
		}

		// Collect active plugin snippets, plugin tools, and external MCP tools
		var (
			snippets      []string
			pluginTools   []plugins.ActivePluginTool
			externalTools []mcp.ResolvedExternalTool
		)
		if e.plugins != nil {
			snippets, _ = e.plugins.SystemPromptSnippets(stepCtx, wsID)
			pluginTools, _ = e.plugins.ListActiveTools(stepCtx, wsID, false)
		}
		if e.mcpConnectors != nil {
			externalTools, _ = e.mcpConnectors.ListActiveExternalTools(stepCtx, wsID)
		}

		// 2. THINK: Plan next step (LLM or Heuristic)
		decision, mode, planErr := PlanNextStep(stepCtx, e.store, e.aiClient, PlanInput{
			WorkspaceID:         wsID,
			PresetID:            presetID,
			Goal:                goal,
			PrimarySerial:       primary,
			SecondarySerials:    secondaries,
			StepIndex:           stepIdx,
			MaxSteps:            maxSteps,
			Elements:            elements,
			UIFingerprint:       uiFP,
			Messages:            messages,
			History:             history,
			PluginPromptSnippet: snippets,
			PluginTools:         pluginTools,
			ExternalTools:       externalTools,
			VisitedRefs:         visitedCopy,
		})
		if planErr != nil {
			stepCancel()
			if ctx.Err() != nil {
				return
			}
			e.finishWithStatus(rt, protocol.HarnessStatusFailed, "规划下一步决策失败: "+planErr.Error())
			return
		}

		rt.mu.Lock()
		rt.session.PlannerMode = mode
		rt.mu.Unlock()

		switch decision.Decision {
		case "request_human":
			stepCancel()
			reason := decision.WaitReason
			if reason == "" {
				reason = "Agent 请求人工接管确认当前界面"
			}
			e.pauseForHuman(rt, reason)
			continue

		case "finish":
			stepCancel()
			summary := decision.Summary
			if summary == "" {
				summary = decision.Thought
			}
			e.finishWithStatus(rt, protocol.HarnessStatusCompleted, summary)
			return
		}

		// Guardrail 2: High-risk action check
		var targetElem *CompactElement
		if rawRef, ok := decision.ToolInput["ref"]; ok {
			targetElem = FindElementByRef(elements, fmt.Sprint(rawRef))
		}
		if blocked, reason := CheckHighRiskAction(decision.ToolName, decision.ToolInput, targetElem); blocked {
			stepCancel()
			e.pauseForHuman(rt, reason)
			continue
		}

		// Guardrail 3: Loop-break detection
		actionSig := buildActionSignature(decision.ToolName, decision.ToolInput)
		rt.mu.Lock()
		loopHit, streak := rt.loopTracker.Record(actionSig, uiFP)
		rt.mu.Unlock()
		if loopHit {
			stepCancel()
			e.finishWithStatus(rt, protocol.HarnessStatusFailed,
				fmt.Sprintf("触发死循环保护：连续 %d 步执行相同操作 (%s) 后界面无变化，已安全中止。", streak, actionSig))
			return
		}

		// 3. ACT: Execute chosen tool
		startedAt := time.Now()
		toolOut, toolSource, recordedStep, crashDetected, execErr := e.executeDecisionTool(
			stepCtx, wsID, primary, secondaries, elements, uiRes.Width, uiRes.Height, decision,
		)
		shotB64, _ := e.ops.CaptureScreenshotBase64(stepCtx, wsID, primary)
		stepCancel()

		durationMs := time.Since(startedAt).Milliseconds()
		stepStatus := "ok"
		errStr := ""
		if execErr != nil {
			stepStatus = "error"
			errStr = execErr.Error()
			e.fireHookAsync(wsID, protocol.HookOnStepError, map[string]any{
				"sessionId": rt.session.ID,
				"stepIndex": stepIdx,
				"toolName":  decision.ToolName,
				"error":     errStr,
			})
		}
		if crashDetected {
			e.fireHookAsync(wsID, protocol.HookOnCrashDetected, map[string]any{
				"sessionId":     rt.session.ID,
				"primarySerial": primary,
				"stepIndex":     stepIdx,
				"output":        toolOut,
			})
		}

		stepRec := protocol.HarnessStep{
			Index:            stepIdx,
			Phase:            "act",
			Thought:          decision.Thought,
			ToolName:         decision.ToolName,
			ToolSource:       toolSource,
			ToolInput:        decision.ToolInput,
			ToolOutput:       toolOut,
			Status:           stepStatus,
			Error:            errStr,
			ScreenshotBase64: shotB64,
			RecordedStep:     recordedStep,
			StartedAt:        startedAt.UnixMilli(),
			DurationMs:       durationMs,
		}

		rt.mu.Lock()
		if targetElem != nil && stepStatus == "ok" {
			rt.visitedRefs[targetElem.Ref] = true
		}
		rt.session.CurrentStep = stepIdx
		rt.session.Steps = append(rt.session.Steps, stepRec)
		rt.session.UpdatedAt = time.Now().UnixMilli()
		snap := cloneSession(rt.session)
		stepCopy := stepRec
		rt.broadcastLocked("step.completed", &snap, &stepCopy, decision.Thought)
		rt.mu.Unlock()

		if e.stepDelay > 0 {
			timer := time.NewTimer(e.stepDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (e *Engine) waitUntilRunnable(ctx context.Context, rt *sessionRuntime) bool {
	for {
		if ctx.Err() != nil {
			return false
		}
		rt.mu.Lock()
		st := rt.session.Status
		rt.mu.Unlock()

		if isTerminalStatus(st) {
			return false
		}
		if st == protocol.HarnessStatusRunning {
			return true
		}
		timer := time.NewTimer(e.waitTimeout)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-rt.wakeupCh:
			timer.Stop()
		case <-timer.C:
			e.finishWithStatus(rt, protocol.HarnessStatusCancelled, "等待人工接管或恢复超时，已自动释放会话与设备租约")
			return false
		}
	}
}

func (e *Engine) pauseForHuman(rt *sessionRuntime, reason string) {
	rt.mu.Lock()
	if isTerminalStatus(rt.session.Status) {
		rt.mu.Unlock()
		return
	}
	rt.session.Status = protocol.HarnessStatusWaitingHuman
	rt.session.WaitReason = reason
	rt.session.UpdatedAt = time.Now().UnixMilli()
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.waiting_human", &snap, nil, reason)
	rt.mu.Unlock()
}

func (e *Engine) finishWithStatus(rt *sessionRuntime, status protocol.HarnessSessionStatus, summary string) {
	rt.mu.Lock()
	if isTerminalStatus(rt.session.Status) {
		rt.mu.Unlock()
		return
	}
	nowMs := time.Now().UnixMilli()
	rt.session.Status = status
	rt.session.WaitReason = ""
	rt.session.Summary = summary
	rt.session.UpdatedAt = nowMs
	rt.session.FinishedAt = nowMs
	snap := cloneSession(rt.session)
	rt.broadcastLocked("session.finished", &snap, nil, summary)
	rt.mu.Unlock()
}

func (e *Engine) executeDecisionTool(
	ctx context.Context,
	workspaceID, primarySerial string,
	secondarySerials []string,
	elements []CompactElement,
	screenW, screenH int,
	dec PlanDecision,
) (output string, source string, recorded *protocol.TestStep, crashDetected bool, err error) {
	tool := strings.TrimSpace(dec.ToolName)
	args := dec.ToolInput
	if args == nil {
		args = map[string]any{}
	}

	// 1. Plugin tool (plugin_<slug>__<tool>)
	if strings.HasPrefix(tool, plugins.PluginToolPrefix) {
		if e.plugins == nil {
			return "", "plugin", nil, false, errors.New("harness: plugin registry is not configured")
		}
		if _, hasSerial := args["serial"]; !hasSerial {
			args = cloneArgsMap(args)
			args["serial"] = primarySerial
		}
		stepExec := func(sCtx context.Context, wsID, serial string, stp protocol.TestStep) (string, error) {
			return e.ops.ExecuteStep(sCtx, wsID, serial, stp)
		}
		out, execErr := e.plugins.ExecuteQualifiedTool(ctx, workspaceID, tool, args, stepExec)
		return out, "plugin", nil, false, execErr
	}

	// 2. External MCP tool (ext_<slug>__<tool>)
	if strings.HasPrefix(tool, mcp.ExternalToolPrefix) {
		if e.mcpConnectors == nil {
			return "", "external_mcp", nil, false, errors.New("harness: external MCP connector manager is not configured")
		}
		out, execErr := e.mcpConnectors.CallExternalTool(ctx, workspaceID, tool, args)
		return out, "external_mcp", nil, false, execErr
	}

	// 3. Built-in Harness device tools
	if screenW <= 0 {
		screenW = 1080
	}
	if screenH <= 0 {
		screenH = 2400
	}

	switch tool {
	case "tap_element":
		ref := fmt.Sprint(args["ref"])
		el := FindElementByRef(elements, ref)
		if el == nil {
			return "", "builtin", nil, false, fmt.Errorf("element %q not found on current screen", ref)
		}
		step := buildTapStepFromElement(el, screenW, screenH)
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "tap_xy":
		x := parseFloatArg(args, "x", 0.5)
		y := parseFloatArg(args, "y", 0.5)
		normX, normY := normalizeCoords(x, y, screenW, screenH)
		step := protocol.TestStep{
			Name:     fmt.Sprintf("Tap (%.3f, %.3f)", normX, normY),
			Type:     protocol.StepTap,
			Strategy: protocol.LocatorCoordinates,
			Selector: fmt.Sprintf("%.4f,%.4f", normX, normY),
			Target: &protocol.SemanticTarget{
				NormX: normX,
				NormY: normY,
			},
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "input_text":
		text := strings.TrimSpace(fmt.Sprint(args["text"]))
		var target *protocol.SemanticTarget
		if rawRef, ok := args["ref"]; ok {
			if el := FindElementByRef(elements, fmt.Sprint(rawRef)); el != nil {
				target = semanticTargetFromElement(el, screenW, screenH)
			}
		}
		step := protocol.TestStep{
			Name:   "Input " + truncatePromptField(text, 24),
			Type:   protocol.StepInputText,
			Text:   text,
			Target: target,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "swipe":
		dir := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["direction"])))
		sx, sy, ex, ey := 0.5, 0.78, 0.5, 0.25
		switch dir {
		case "down":
			sx, sy, ex, ey = 0.5, 0.25, 0.5, 0.78
		case "left":
			sx, sy, ex, ey = 0.82, 0.5, 0.18, 0.5
		case "right":
			sx, sy, ex, ey = 0.18, 0.5, 0.82, 0.5
		default:
			dir = "up"
		}
		step := protocol.TestStep{
			Name:       "Swipe " + dir,
			Type:       protocol.StepSwipe,
			DurationMs: 350,
			Target: &protocol.SemanticTarget{
				NormX: sx,
				NormY: sy,
			},
			EndNormX: ex,
			EndNormY: ey,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "press_key":
		key := strings.ToLower(strings.TrimSpace(fmt.Sprint(args["key"])))
		keyCode := 4 // KEYCODE_BACK
		switch key {
		case "home":
			keyCode = 3
		case "enter":
			keyCode = 66
		default:
			key = "back"
		}
		step := protocol.TestStep{
			Name:    "Press " + key,
			Type:    protocol.StepKeyEvent,
			KeyCode: keyCode,
			Text:    key,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "launch_app":
		pkg := strings.TrimSpace(fmt.Sprint(args["packageName"]))
		step := protocol.TestStep{
			Name:        "Launch " + pkg,
			Type:        protocol.StepLaunchApp,
			PackageName: pkg,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "stop_app":
		pkg := strings.TrimSpace(fmt.Sprint(args["packageName"]))
		step := protocol.TestStep{
			Name:        "Stop " + pkg,
			Type:        protocol.StepStopApp,
			PackageName: pkg,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "wait_ms":
		dur := int(parseFloatArg(args, "durationMs", 500))
		if dur <= 0 {
			dur = 500
		} else if dur > 10000 {
			dur = 10000
		}
		step := protocol.TestStep{
			Name:       fmt.Sprintf("Wait %dms", dur),
			Type:       protocol.StepWaitMs,
			DurationMs: dur,
		}
		out, execErr := e.ops.ExecuteStep(ctx, workspaceID, primarySerial, step)
		if execErr != nil {
			return out, "builtin", nil, false, execErr
		}
		return out, "builtin", &step, false, nil

	case "read_crash_logs":
		lines := int(parseFloatArg(args, "lines", 100))
		if lines <= 0 {
			lines = 100
		}
		logLines, lErr := e.ops.ReadRecentErrorLogs(ctx, workspaceID, primarySerial, lines)
		if lErr != nil {
			return "", "builtin", nil, false, lErr
		}
		var fatal []string
		for _, ln := range logLines {
			low := strings.ToLower(ln)
			if strings.Contains(low, "fatal exception") ||
				strings.Contains(low, "anr in") ||
				strings.Contains(low, "sigsegv") ||
				strings.Contains(low, "sigabrt") ||
				strings.Contains(low, "crash") {
				fatal = append(fatal, ln)
			}
		}
		if len(fatal) > 0 {
			return fmt.Sprintf("检测到 %d 条疑似崩溃日志:\n%s", len(fatal), strings.Join(fatal[:min(len(fatal), 10)], "\n")), "builtin", nil, true, nil
		}
		return fmt.Sprintf("检查了 %d 条错误日志，未发现 Fatal Crash 或 ANR。", len(logLines)), "builtin", nil, false, nil

	case "check_secondary_devices":
		if len(secondarySerials) == 0 {
			return "未选择从控设备，仅主控设备在线。", "builtin", nil, false, nil
		}
		primaryAnchors := extractSemanticAnchors(elements)
		reports := make([]string, 0, len(secondarySerials))
		for _, sec := range secondarySerials {
			secUI, sErr := e.ops.DumpUI(ctx, workspaceID, sec)
			if sErr != nil {
				reports = append(reports, fmt.Sprintf("%s: UI 抓取失败 (%v)", sec, sErr))
				continue
			}
			secElems, _ := CompressUIHierarchy(&secUI.Root, DefaultMaxCompactElements)
			secAnchors := extractSemanticAnchors(secElems)
			missing := diffAnchors(primaryAnchors, secAnchors)
			if len(missing) == 0 {
				reports = append(reports, fmt.Sprintf("%s: 一致 (匹配 %d 个锚点)", sec, len(primaryAnchors)))
			} else {
				reports = append(reports, fmt.Sprintf("%s: 缺失 %d 个锚点 (%s)", sec, len(missing), strings.Join(missing[:min(len(missing), 5)], ", ")))
			}
		}
		return strings.Join(reports, "; "), "builtin", nil, false, nil

	default:
		return "", "builtin", nil, false, fmt.Errorf("harness: unknown tool %q", tool)
	}
}

func (e *Engine) lookupRuntime(workspaceID, sessionID string) (*sessionRuntime, error) {
	wsID := normalizeWorkspace(workspaceID)
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil, ErrSessionNotFound
	}
	e.mu.RLock()
	rt, ok := e.byKey[sessionKey(wsID, sid)]
	e.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return rt, nil
}

func (e *Engine) fireHookAsync(workspaceID string, event protocol.PluginHookEvent, payload map[string]any) {
	if e.plugins == nil {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		hCtx, cancel := context.WithTimeout(e.baseCtx, 10*time.Second)
		defer cancel()
		_ = e.plugins.DispatchHook(hCtx, workspaceID, event, payload)
	}()
}

func (rt *sessionRuntime) broadcastLocked(eventType string, sess *protocol.HarnessSession, step *protocol.HarnessStep, message string) {
	rt.seq++
	ev := protocol.HarnessEvent{
		Seq:       rt.seq,
		Type:      eventType,
		Timestamp: time.Now().UnixMilli(),
		Session:   sess,
		Step:      step,
		Message:   message,
	}
	for _, ch := range rt.subs {
		select {
		case ch <- ev:
		default:
			// Drop oldest queued event to avoid blocking the execution loop
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func isTerminalStatus(s protocol.HarnessSessionStatus) bool {
	return s == protocol.HarnessStatusCompleted ||
		s == protocol.HarnessStatusFailed ||
		s == protocol.HarnessStatusCancelled
}

func signalWakeup(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func normalizeWorkspace(ws string) string {
	trimmed := strings.TrimSpace(ws)
	if trimmed == "" {
		return protocol.DefaultWorkspaceID
	}
	return trimmed
}

func sessionKey(workspaceID, sessionID string) string {
	return workspaceID + "::" + sessionID
}

func newHarnessID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func cloneSession(s protocol.HarnessSession) protocol.HarnessSession {
	if len(s.SecondarySerials) > 0 {
		s.SecondarySerials = append([]string(nil), s.SecondarySerials...)
	}
	if len(s.Messages) > 0 {
		s.Messages = append([]protocol.HarnessMessage(nil), s.Messages...)
	}
	if len(s.Steps) > 0 {
		steps := make([]protocol.HarnessStep, len(s.Steps))
		for i, stp := range s.Steps {
			if stp.ToolInput != nil {
				stp.ToolInput = cloneArgsMap(stp.ToolInput)
			}
			if stp.RecordedStep != nil {
				cp := *stp.RecordedStep
				if stp.RecordedStep.Target != nil {
					t := *stp.RecordedStep.Target
					cp.Target = &t
				}
				stp.RecordedStep = &cp
			}
			steps[i] = stp
		}
		s.Steps = steps
	}
	return s
}

func cloneArgsMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func buildActionSignature(toolName string, input map[string]any) string {
	raw, _ := json.Marshal(input)
	return toolName + ":" + string(raw)
}

func buildTapStepFromElement(el *CompactElement, screenW, screenH int) protocol.TestStep {
	target := semanticTargetFromElement(el, screenW, screenH)
	strategy := protocol.LocatorCoordinates
	selector := fmt.Sprintf("%.4f,%.4f", target.NormX, target.NormY)
	label := firstNonEmptyText(el.Text, el.ContentDesc, protocol.ExtractResourceIDTail(el.ResourceID), el.Ref)

	switch {
	case el.ResourceID != "":
		strategy = protocol.LocatorID
		selector = el.ResourceID
	case el.ContentDesc != "":
		strategy = protocol.LocatorAccessibilityID
		selector = el.ContentDesc
	case el.Text != "":
		strategy = protocol.LocatorText
		selector = el.Text
	}

	return protocol.TestStep{
		Name:     "Tap " + truncatePromptField(label, 32),
		Type:     protocol.StepTap,
		Strategy: strategy,
		Selector: selector,
		Target:   target,
	}
}

func semanticTargetFromElement(el *CompactElement, screenW, screenH int) *protocol.SemanticTarget {
	normX := float64(el.CenterX) / float64(max(screenW, 1))
	normY := float64(el.CenterY) / float64(max(screenH, 1))
	return &protocol.SemanticTarget{
		Text:           el.Text,
		ResourceID:     el.ResourceID,
		ResourceIDTail: protocol.ExtractResourceIDTail(el.ResourceID),
		ContentDesc:    el.ContentDesc,
		ClassName:      el.ClassName,
		NormX:          math.Round(normX*10000) / 10000,
		NormY:          math.Round(normY*10000) / 10000,
	}
}

func normalizeCoords(x, y float64, w, h int) (float64, float64) {
	if x > 1 {
		x = x / float64(max(w, 1))
	}
	if y > 1 {
		y = y / float64(max(h, 1))
	}
	if x < 0 {
		x = 0
	} else if x > 1 {
		x = 1
	}
	if y < 0 {
		y = 0
	} else if y > 1 {
		y = 1
	}
	return math.Round(x*10000) / 10000, math.Round(y*10000) / 10000
}

func parseFloatArg(args map[string]any, key string, fallback float64) float64 {
	raw, ok := args[key]
	if !ok || raw == nil {
		return fallback
	}
	switch v := raw.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return fallback
}

func extractSemanticAnchors(elements []CompactElement) map[string]bool {
	anchors := make(map[string]bool)
	for _, el := range elements {
		if el.Text != "" {
			anchors["text:"+el.Text] = true
		}
		if tail := protocol.ExtractResourceIDTail(el.ResourceID); tail != "" {
			anchors["id:"+tail] = true
		}
	}
	return anchors
}

func diffAnchors(primary, secondary map[string]bool) []string {
	var missing []string
	for k := range primary {
		if !secondary[k] {
			missing = append(missing, k)
		}
	}
	return missing
}
