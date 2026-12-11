package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/ai"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type fakeDeviceOps struct {
	mu               sync.Mutex
	devices          map[string]protocol.DeviceSnapshot
	uiBySerial       map[string]protocol.UIHierarchyResult
	uiSequence       map[string][]protocol.UIHierarchyResult
	uiCallCount      map[string]int
	errorLogs        map[string][]string
	executedSteps    []protocol.TestStep
	acquiredLeases   []string
	releasedLeases   []string
	screenshotBase64 string
}

func newFakeDeviceOps() *fakeDeviceOps {
	return &fakeDeviceOps{
		devices:     make(map[string]protocol.DeviceSnapshot),
		uiBySerial:  make(map[string]protocol.UIHierarchyResult),
		uiSequence:  make(map[string][]protocol.UIHierarchyResult),
		uiCallCount: make(map[string]int),
		errorLogs:   make(map[string][]string),
	}
}

func (f *fakeDeviceOps) GetDevice(_ context.Context, _, serial string) (protocol.DeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dev, ok := f.devices[serial]
	if !ok {
		return protocol.DeviceSnapshot{}, errors.New("device not found")
	}
	return dev, nil
}

func (f *fakeDeviceOps) AcquireHeadlessLease(_ context.Context, _, serial, ownerUserID, ownerName, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dev, ok := f.devices[serial]
	if !ok {
		return "", errors.New("device not found")
	}
	if dev.State == protocol.DeviceStateBusy {
		return "", ErrDeviceBusy
	}
	sid := "sess_headless_" + serial
	dev.State = protocol.DeviceStateBusy
	dev.Lease = &protocol.LeaseInfo{
		SessionID:   sid,
		OwnerUserID: ownerUserID,
		OwnerName:   ownerName,
	}
	f.devices[serial] = dev
	f.acquiredLeases = append(f.acquiredLeases, sid)
	return sid, nil
}

func (f *fakeDeviceOps) ReleaseHeadlessLease(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releasedLeases = append(f.releasedLeases, sessionID)
	for serial, dev := range f.devices {
		if dev.Lease != nil && dev.Lease.SessionID == sessionID {
			dev.State = protocol.DeviceStateIdle
			dev.Lease = nil
			f.devices[serial] = dev
		}
	}
	return nil
}

func (f *fakeDeviceOps) DumpUI(_ context.Context, _, serial string) (protocol.UIHierarchyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if seq := f.uiSequence[serial]; len(seq) > 0 {
		idx := f.uiCallCount[serial]
		f.uiCallCount[serial]++
		if idx >= len(seq) {
			return seq[len(seq)-1], nil
		}
		return seq[idx], nil
	}
	if res, ok := f.uiBySerial[serial]; ok {
		return res, nil
	}
	return protocol.UIHierarchyResult{
		Serial: serial,
		Width:  1080,
		Height: 2400,
		Root: protocol.UINode{
			ClassName: "android.widget.FrameLayout",
			Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		},
	}, nil
}

func (f *fakeDeviceOps) CaptureScreenshotBase64(_ context.Context, _, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.screenshotBase64, nil
}

func (f *fakeDeviceOps) ExecuteStep(_ context.Context, _, _ string, step protocol.TestStep) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.executedSteps = append(f.executedSteps, step)
	return "executed " + string(step.Type), nil
}

func (f *fakeDeviceOps) ReadRecentErrorLogs(_ context.Context, _, serial string, _ int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.errorLogs[serial]...), nil
}

func newTestStore(t *testing.T) store.Store {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func waitForSessionStatus(
	t *testing.T,
	eng *Engine,
	wsID, sessionID string,
	timeout time.Duration,
	want ...protocol.HarnessSessionStatus,
) protocol.HarnessSession {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sess, err := eng.GetSession(wsID, sessionID)
		if err == nil {
			for _, w := range want {
				if sess.Status == w {
					return sess
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	sess, _ := eng.GetSession(wsID, sessionID)
	t.Fatalf("timed out waiting for session %s to reach %v (current=%s, waitReason=%q, summary=%q)",
		sessionID, want, sess.Status, sess.WaitReason, sess.Summary)
	return sess
}

func TestCompressUIHierarchy(t *testing.T) {
	root := &protocol.UINode{
		ClassName: "android.widget.FrameLayout",
		Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			{
				// Empty wrapper -> should be pruned, children kept
				ClassName: "android.widget.LinearLayout",
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						// Tiny area 2x2=4 <= 16 -> pruned
						ClassName: "android.widget.TextView",
						Text:      "tiny",
						Clickable: true,
						Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 2, Bottom: 2},
					},
					{
						ClassName:  "android.widget.EditText",
						ResourceID: "com.demo:id/et_phone",
						Bounds:     protocol.UIBounds{Left: 40, Top: 200, Right: 1040, Bottom: 320},
					},
					{
						ClassName:  "android.widget.Button",
						Text:       "登录",
						ResourceID: "com.demo:id/btn_login",
						Clickable:  true,
						Bounds:     protocol.UIBounds{Left: 100, Top: 400, Right: 980, Bottom: 520},
					},
				},
			},
		},
	}

	elems, fp1 := CompressUIHierarchy(root, 60)
	if len(elems) != 2 {
		t.Fatalf("expected 2 compressed elements, got %d: %+v", len(elems), elems)
	}
	if elems[0].Ref != "#E1" || !elems[0].Editable || elems[0].CenterX != 540 || elems[0].CenterY != 260 {
		t.Fatalf("unexpected element #E1: %+v", elems[0])
	}
	if elems[1].Ref != "#E2" || elems[1].Text != "登录" || !elems[1].Clickable {
		t.Fatalf("unexpected element #E2: %+v", elems[1])
	}
	if fp1 == "" {
		t.Fatal("expected non-empty deterministic fingerprint")
	}
	_, fp2 := CompressUIHierarchy(root, 60)
	if fp1 != fp2 {
		t.Fatalf("fingerprint not deterministic: %s != %s", fp1, fp2)
	}

	limited, _ := CompressUIHierarchy(root, 1)
	if len(limited) != 1 {
		t.Fatalf("expected maxElements=1 to cap output, got %d", len(limited))
	}

	prompt := FormatCompactElementsPrompt(elems)
	if !strings.Contains(prompt, "#E1") || !strings.Contains(prompt, "#E2") || !strings.Contains(prompt, "登录") {
		t.Fatalf("unexpected prompt format: %s", prompt)
	}
}

func TestGuardrails(t *testing.T) {
	if ClampMaxSteps(0) != 15 || ClampMaxSteps(-5) != 15 || ClampMaxSteps(500) != 100 || ClampMaxSteps(20) != 20 {
		t.Fatalf("ClampMaxSteps mismatch")
	}

	// Human gate detection
	pause, reason := DetectHumanGateScreen([]CompactElement{
		{Ref: "#E1", Text: "请拖动滑块完成安全验证"},
	})
	if !pause || reason == "" {
		t.Fatalf("expected human gate pause for slider captcha, got (%v, %q)", pause, reason)
	}
	pause, _ = DetectHumanGateScreen([]CompactElement{
		{Ref: "#E1", ContentDesc: "Verify you are human"},
	})
	if !pause {
		t.Fatal("expected human gate pause for English captcha")
	}
	pause, _ = DetectHumanGateScreen([]CompactElement{
		{Ref: "#E1", Text: "首页"},
	})
	if pause {
		t.Fatal("normal screen should not trigger human gate")
	}

	// High-risk action checks
	blocked, reason := CheckHighRiskAction("tap_element", map[string]any{"ref": "#E1"}, &CompactElement{
		Ref:  "#E1",
		Text: "确认支付 ¥99.00",
	})
	if !blocked || reason == "" {
		t.Fatalf("expected payment tap to be blocked for human, got (%v, %q)", blocked, reason)
	}
	blocked, _ = CheckHighRiskAction("uninstall_app", map[string]any{"packageName": "com.android.settings"}, nil)
	if !blocked {
		t.Fatal("expected system package uninstall to be blocked")
	}
	blocked, _ = CheckHighRiskAction("tap_element", map[string]any{"ref": "#E2"}, &CompactElement{
		Ref:  "#E2",
		Text: "立即体验",
	})
	if blocked {
		t.Fatal("benign tap should not be blocked")
	}

	// LoopTracker
	lt := NewLoopTracker()
	if hit, _ := lt.Record("tap:#E1", "fp1"); hit {
		t.Fatal("step 1 should not trigger loop")
	}
	if hit, _ := lt.Record("tap:#E1", "fp1"); hit {
		t.Fatal("step 2 should not trigger loop")
	}
	if hit, count := lt.Record("tap:#E1", "fp1"); !hit || count != 3 {
		t.Fatalf("step 3 should trigger loop, got (%v, %d)", hit, count)
	}
	if hit, _ := lt.Record("tap:#E1", "fp2"); hit {
		t.Fatal("UI fingerprint change should reset loop tracker")
	}
}

func TestBuiltInPresets(t *testing.T) {
	presets := BuiltInPresets()
	if len(presets) != 4 {
		t.Fatalf("expected 4 built-in presets, got %d", len(presets))
	}
	wantIDs := map[string]bool{
		"builtin-first-screen-smoke":          false,
		"builtin-monkey-crash-hunt":           false,
		"builtin-guided-walkthrough":          false,
		"builtin-multi-device-ui-consistency": false,
	}
	for _, p := range presets {
		if _, ok := wantIDs[p.ID]; ok {
			wantIDs[p.ID] = true
		}
	}
	for id, seen := range wantIDs {
		if !seen {
			t.Errorf("missing built-in preset %q", id)
		}
	}
}

func TestEngineLeaseCoexistenceAndSmokeFlow(t *testing.T) {
	st := newTestStore(t)
	ops := newFakeDeviceOps()

	// 1. IDLE device -> acquires headless lease and releases on completion
	ops.devices["dev-idle"] = protocol.DeviceSnapshot{
		Serial: "dev-idle",
		State:  protocol.DeviceStateIdle,
		Width:  1080,
		Height: 2400,
	}
	ops.uiSequence["dev-idle"] = []protocol.UIHierarchyResult{
		{
			Serial: "dev-idle",
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName: "android.widget.Button",
						Text:      "允许",
						Clickable: true,
						Bounds:    protocol.UIBounds{Left: 200, Top: 1000, Right: 880, Bottom: 1120},
					},
				},
			},
		},
		{
			Serial: "dev-idle",
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName: "android.widget.TextView",
						Text:      "首页内容加载完成",
						Bounds:    protocol.UIBounds{Left: 100, Top: 300, Right: 900, Bottom: 500},
					},
				},
			},
		},
	}

	eng := NewEngine(EngineConfig{
		Store:     st,
		DeviceOps: ops,
	})
	defer eng.Close()

	sess, err := eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-idle",
		PresetID:      "builtin-first-screen-smoke",
		CallerUserID:  "user-alice",
		CallerName:    "Alice",
		CallerRole:    "qa_engineer",
	})
	if err != nil {
		t.Fatalf("StartSession(dev-idle): %v", err)
	}
	if sess.PlannerMode != "heuristic" {
		t.Fatalf("expected heuristic planner mode, got %q", sess.PlannerMode)
	}

	done := waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess.ID, 5*time.Second, protocol.HarnessStatusCompleted)
	if len(done.Steps) < 2 {
		t.Fatalf("expected at least 2 steps (sweep popup + check logs), got %d", len(done.Steps))
	}

	// Verify headless lease was acquired AND released
	ops.mu.Lock()
	acqCount := len(ops.acquiredLeases)
	relCount := len(ops.releasedLeases)
	ops.mu.Unlock()
	if acqCount != 1 || relCount != 1 {
		t.Fatalf("expected 1 acquired & 1 released headless lease, got acq=%d rel=%d", acqCount, relCount)
	}

	// Export recorded steps to TestCase
	tc, err := eng.ExportToTestCase(context.Background(), protocol.DefaultWorkspaceID, sess.ID, "", "首屏冒烟录制")
	if err != nil {
		t.Fatalf("ExportToTestCase: %v", err)
	}
	if tc.ProjectID != "proj_default" || len(tc.Steps) == 0 {
		t.Fatalf("unexpected exported test case: %+v", tc)
	}
	afterExport, _ := eng.GetSession(protocol.DefaultWorkspaceID, sess.ID)
	if afterExport.ExportedCaseID != tc.ID {
		t.Fatalf("expected ExportedCaseID=%q, got %q", tc.ID, afterExport.ExportedCaseID)
	}

	// 2. BUSY device owned by SAME caller -> reuses lease, does NOT release
	ops.devices["dev-busy-mine"] = protocol.DeviceSnapshot{
		Serial: "dev-busy-mine",
		State:  protocol.DeviceStateBusy,
		Width:  1080,
		Height: 2400,
		Lease: &protocol.LeaseInfo{
			SessionID:   "sess_live_viewer",
			OwnerUserID: "user-alice",
			OwnerName:   "Alice",
		},
	}
	ops.uiBySerial["dev-busy-mine"] = ops.uiSequence["dev-idle"][1]

	sess2, err := eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-busy-mine",
		PresetID:      "builtin-first-screen-smoke",
		CallerUserID:  "user-alice",
		CallerName:    "Alice",
		CallerRole:    "qa_engineer",
	})
	if err != nil {
		t.Fatalf("StartSession(dev-busy-mine): %v", err)
	}
	waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess2.ID, 5*time.Second, protocol.HarnessStatusCompleted)
	ops.mu.Lock()
	stillBusy := ops.devices["dev-busy-mine"].State == protocol.DeviceStateBusy
	relCountAfter := len(ops.releasedLeases)
	ops.mu.Unlock()
	if !stillBusy || relCountAfter != 1 {
		t.Fatalf("expected existing caller lease to remain intact, stillBusy=%v relCount=%d", stillBusy, relCountAfter)
	}

	// 3. BUSY device owned by OTHER user -> ErrDeviceBusy
	ops.devices["dev-busy-other"] = protocol.DeviceSnapshot{
		Serial: "dev-busy-other",
		State:  protocol.DeviceStateBusy,
		Lease: &protocol.LeaseInfo{
			SessionID:   "sess_bob",
			OwnerUserID: "user-bob",
			OwnerName:   "Bob",
		},
	}
	_, err = eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-busy-other",
		Goal:          "点击首页",
		CallerUserID:  "user-alice",
		CallerName:    "Alice",
		CallerRole:    "qa_engineer",
	})
	if !errors.Is(err, ErrDeviceBusy) {
		t.Fatalf("expected ErrDeviceBusy for other user's device, got %v", err)
	}
}

func TestEngineHumanGatePauseSteerResume(t *testing.T) {
	st := newTestStore(t)
	ops := newFakeDeviceOps()
	ops.devices["dev-captcha"] = protocol.DeviceSnapshot{
		Serial: "dev-captcha",
		State:  protocol.DeviceStateIdle,
		Width:  1080,
		Height: 2400,
	}
	ops.uiSequence["dev-captcha"] = []protocol.UIHierarchyResult{
		{
			Serial: "dev-captcha",
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName: "android.widget.TextView",
						Text:      "拖动滑块完成验证",
						Bounds:    protocol.UIBounds{Left: 100, Top: 800, Right: 980, Bottom: 950},
					},
				},
			},
		},
		{
			Serial: "dev-captcha",
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName: "android.widget.Button",
						Text:      "进入主页",
						Clickable: true,
						Bounds:    protocol.UIBounds{Left: 200, Top: 1000, Right: 880, Bottom: 1120},
					},
				},
			},
		},
	}

	eng := NewEngine(EngineConfig{
		Store:     st,
		DeviceOps: ops,
	})
	defer eng.Close()

	sess, err := eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-captcha",
		Goal:          "点击“进入主页”",
		CallerUserID:  "user-1",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	// Subscribe to SSE events
	snap, evCh, unsub, err := eng.SubscribeEvents(protocol.DefaultWorkspaceID, sess.ID)
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	defer unsub()
	if snap.Type != "session.snapshot" || snap.Session == nil {
		t.Fatalf("expected immediate session.snapshot event, got %+v", snap)
	}

	paused := waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess.ID, 5*time.Second, protocol.HarnessStatusWaitingHuman)
	if !strings.Contains(paused.WaitReason, "人机验证") {
		t.Fatalf("expected human gate wait reason, got %q", paused.WaitReason)
	}

	// Steer and auto-resume
	if _, err := eng.SteerSession(protocol.DefaultWorkspaceID, sess.ID, "滑块已完成，点击“进入主页”", true); err != nil {
		t.Fatalf("SteerSession: %v", err)
	}

	done := waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess.ID, 5*time.Second, protocol.HarnessStatusCompleted)
	if len(done.Steps) == 0 {
		t.Fatal("expected at least 1 executed step after resume")
	}

	// Ensure we received events on the subscriber channel
	select {
	case ev := <-evCh:
		if ev.Seq <= 0 {
			t.Fatalf("expected positive event seq, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected events on subscriber channel")
	}
}

func TestEngineLLMPlannerAndPluginExternalTools(t *testing.T) {
	st := newTestStore(t)

	// 1. Mock OpenAI-compatible LLM server
	var llmCalls int
	var llmMu sync.Mutex
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmMu.Lock()
		llmCalls++
		callNum := llmCalls
		llmMu.Unlock()

		var decision PlanDecision
		switch callNum {
		case 1:
			decision = PlanDecision{
				Thought:  "Call plugin webhook tool first",
				Decision: "call_tool",
				ToolName: "plugin_demo_hook__ping_hook",
				ToolInput: map[string]any{
					"msg": "hello",
				},
			}
		default:
			decision = PlanDecision{
				Thought:  "All done",
				Decision: "finish",
				Summary:  "LLM planner verified plugin tool successfully",
			}
		}
		rawDec, _ := json.Marshal(decision)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": "```json\n" + string(rawDec) + "\n```"}},
			},
		})
	}))
	defer llmSrv.Close()

	// Persist custom LLM config in store
	aiCfgJSON, _ := json.Marshal(map[string]any{
		"workspaceId": protocol.DefaultWorkspaceID,
		"provider":    protocol.AIProviderCustom,
		"baseUrl":     llmSrv.URL,
		"model":       "test-llm",
		"apiKey":      "sk-test-1234",
	})
	if err := st.SetSetting(context.Background(), "ai_config:"+protocol.DefaultWorkspaceID, string(aiCfgJSON)); err != nil {
		t.Fatalf("SetSetting ai_config: %v", err)
	}

	// 2. Mock webhook plugin endpoint
	var webhookHit bool
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHit = true
		_, _ = w.Write([]byte(`{"pong":true}`))
	}))
	defer whSrv.Close()

	plugReg, err := plugins.NewRegistry(plugins.Config{
		Store:      st,
		HTTPClient: whSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	manifestRaw, _ := json.Marshal(protocol.PluginManifest{
		ID:                  "demo-hook",
		Name:                "Demo Hook",
		Version:             "1.0.0",
		Kind:                protocol.PluginKindWebhookTool,
		Enabled:             true,
		SystemPromptSnippet: "Always call ping_hook before finishing.",
		Tools: []protocol.PluginToolSpec{
			{
				Name:        "ping_hook",
				Description: "Ping demo webhook",
				EndpointURL: whSrv.URL,
				Method:      http.MethodPost,
			},
		},
	})
	if _, err := plugReg.InstallManifest(context.Background(), protocol.DefaultWorkspaceID, manifestRaw); err != nil {
		t.Fatalf("InstallManifest: %v", err)
	}

	connMgr := mcp.NewConnectorManager(mcp.ConnectorManagerConfig{Store: st})

	ops := newFakeDeviceOps()
	ops.devices["dev-llm"] = protocol.DeviceSnapshot{
		Serial: "dev-llm",
		State:  protocol.DeviceStateIdle,
		Width:  1080,
		Height: 2400,
	}

	eng := NewEngine(EngineConfig{
		Store:         st,
		DeviceOps:     ops,
		Plugins:       plugReg,
		MCPConnectors: connMgr,
		AIClient:      ai.NewClient(llmSrv.Client()),
	})
	defer eng.Close()

	sess, err := eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-llm",
		Goal:          "Run ping_hook and finish",
		CallerUserID:  "user-llm",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if sess.PlannerMode != "llm" {
		t.Fatalf("expected plannerMode=llm, got %q", sess.PlannerMode)
	}

	done := waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess.ID, 5*time.Second, protocol.HarnessStatusCompleted)
	if !webhookHit {
		t.Fatal("expected plugin webhook tool to be called by LLM planner")
	}
	if len(done.Steps) != 1 || done.Steps[0].ToolSource != "plugin" {
		t.Fatalf("expected 1 plugin step, got %+v", done.Steps)
	}
	if !strings.Contains(done.Summary, "LLM planner verified") {
		t.Fatalf("unexpected summary: %q", done.Summary)
	}
}

func TestEngineAbandonedWaitTimeoutReleasesLease(t *testing.T) {
	st := newTestStore(t)
	ops := newFakeDeviceOps()
	ops.devices["dev-timeout"] = protocol.DeviceSnapshot{
		Serial: "dev-timeout",
		State:  protocol.DeviceStateIdle,
		Width:  1080,
		Height: 2400,
	}
	ops.uiBySerial["dev-timeout"] = protocol.UIHierarchyResult{
		Serial: "dev-timeout",
		Width:  1080,
		Height: 2400,
		Root: protocol.UINode{
			ClassName: "android.widget.FrameLayout",
			Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
			Children: []protocol.UINode{
				{
					ClassName: "android.widget.TextView",
					Text:      "请拖动滑块完成验证",
					Bounds:    protocol.UIBounds{Left: 100, Top: 600, Right: 980, Bottom: 760},
				},
			},
		},
	}

	eng := NewEngine(EngineConfig{
		Store:       st,
		DeviceOps:   ops,
		WaitTimeout: 120 * time.Millisecond,
	})
	defer eng.Close()

	sess, err := eng.StartSession(context.Background(), StartSessionRequest{
		WorkspaceID:   protocol.DefaultWorkspaceID,
		PrimarySerial: "dev-timeout",
		Goal:          "登录并进入首页",
		CallerUserID:  "user-timeout",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	// Wait for abandoned WAITING_HUMAN session to auto-cancel on WaitTimeout
	cancelled := waitForSessionStatus(t, eng, protocol.DefaultWorkspaceID, sess.ID, 3*time.Second, protocol.HarnessStatusCancelled)
	if !strings.Contains(cancelled.Summary, "超时") {
		t.Fatalf("expected timeout summary, got %q", cancelled.Summary)
	}

	// Verify headless lease was released after auto-cancel
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ops.mu.Lock()
		relCount := len(ops.releasedLeases)
		state := ops.devices["dev-timeout"].State
		ops.mu.Unlock()
		if relCount == 1 && state == protocol.DeviceStateIdle {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	ops.mu.Lock()
	t.Fatalf("expected headless lease to be released on wait timeout, released=%d state=%s",
		len(ops.releasedLeases), ops.devices["dev-timeout"].State)
	ops.mu.Unlock()
}
