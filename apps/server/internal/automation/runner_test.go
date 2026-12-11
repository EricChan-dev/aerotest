package automation

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type mockDeviceController struct {
	mu          sync.Mutex
	devices     map[string]protocol.DeviceSnapshot
	dumpFn      func(serial string, call int) (protocol.UIHierarchyResult, error)
	dumpCounts  map[string]int
	actions     map[string][]protocol.AutomationActionPayload
	launched    map[string][]string
	stopped     map[string][]string
	screenshotB string
}

func newMockDeviceController() *mockDeviceController {
	return &mockDeviceController{
		devices:     make(map[string]protocol.DeviceSnapshot),
		dumpCounts:  make(map[string]int),
		actions:     make(map[string][]protocol.AutomationActionPayload),
		launched:    make(map[string][]string),
		stopped:     make(map[string][]string),
		screenshotB: "ZmFrZS1wbmctYmFzZTY0",
	}
}

func (m *mockDeviceController) GetDevice(_ context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[serial]
	if !ok || (workspaceID != "" && d.WorkspaceID != "" && d.WorkspaceID != workspaceID) {
		return protocol.DeviceSnapshot{}, fmt.Errorf("device %s not found", serial)
	}
	return d, nil
}

func (m *mockDeviceController) DumpUIHierarchy(_ context.Context, _, serial string) (protocol.UIHierarchyResult, error) {
	m.mu.Lock()
	m.dumpCounts[serial]++
	call := m.dumpCounts[serial]
	fn := m.dumpFn
	dev := m.devices[serial]
	m.mu.Unlock()

	if fn != nil {
		return fn(serial, call)
	}
	return protocol.UIHierarchyResult{
		Serial: serial,
		Width:  dev.Width,
		Height: dev.Height,
		Root: protocol.UINode{
			ClassName: "android.widget.FrameLayout",
			Enabled:   true,
			Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: dev.Width, Bottom: dev.Height},
		},
	}, nil
}

func (m *mockDeviceController) ExecuteAction(
	_ context.Context,
	_, serial string,
	action protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.actions[serial] = append(m.actions[serial], action)
	if action.Action == protocol.AutomationActionScreenshot {
		return protocol.AutomationActionResult{ScreenshotBase64: m.screenshotB}, nil
	}
	return protocol.AutomationActionResult{}, nil
}

func (m *mockDeviceController) LaunchApp(_ context.Context, _, serial, pkg string) error {
	m.mu.Lock()
	m.launched[serial] = append(m.launched[serial], pkg)
	m.mu.Unlock()
	return nil
}

func (m *mockDeviceController) StopApp(_ context.Context, _, serial, pkg string) error {
	m.mu.Lock()
	m.stopped[serial] = append(m.stopped[serial], pkg)
	m.mu.Unlock()
	return nil
}

func TestRunner_AutoWaitingSelfHealingAndFailureAbortScreenshot(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "runner.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctrl := newMockDeviceController()
	const serial = "Qin2Pro1911000823"
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:      serial,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Model:       "Qin 2 Pro",
		Width:       576,
		Height:      1440,
		State:       protocol.DeviceStateIdle,
	}

	// Element appears only on the 3rd UI dump poll (verifying Playwright-style auto-waiting!),
	// while the renamed checkout button triggers Phase 3 LocatorHealer self-healing.
	ctrl.dumpFn = func(ser string, call int) (protocol.UIHierarchyResult, error) {
		children := []protocol.UINode{}
		if call >= 3 {
			children = append(children, protocol.UINode{
				ClassName:  "android.widget.Button",
				ResourceID: "com.shop:id/btn_delayed",
				Text:       "下一步",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 100, Top: 800, Right: 476, Bottom: 900},
			})
			children = append(children, protocol.UINode{
				ClassName:  "android.widget.Button",
				ResourceID: "com.shop:id/btn_pay_v2",
				Text:       "确认付款",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 80, Top: 1200, Right: 496, Bottom: 1300},
			})
		}
		return protocol.UIHierarchyResult{
			Serial: ser,
			Width:  576,
			Height: 1440,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
				Children:  children,
			},
		}, nil
	}

	// Persist a SavedElement to verify ElementID resolution in Runner
	if err := st.UpsertElement(ctx, protocol.SavedElement{
		ID:          "el_next",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "下一步按钮",
		Strategy:    protocol.LocatorID,
		Selector:    "com.shop:id/btn_delayed",
	}); err != nil {
		t.Fatal(err)
	}

	// Case 1: Passes with auto-waiting + self-healing
	tcPass := protocol.TestCase{
		ID:          "tc_auto_heal",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "自动等待与自愈回放",
		Steps: []protocol.TestStep{
			{ID: "s1", Order: 1, Name: "Launch Shop", Type: protocol.StepLaunchApp, PackageName: "com.shop"},
			{ID: "s2", Order: 2, Name: "Auto-wait Next", Type: protocol.StepTap, ElementID: "el_next", TimeoutMs: 500},
			{ID: "s3", Order: 3, Name: "Healed Pay", Type: protocol.StepTap, Strategy: protocol.LocatorID, Selector: "com.shop:id/btn_pay_old_v1", TimeoutMs: 80},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tcPass); err != nil {
		t.Fatal(err)
	}

	runner := NewRunner(RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		PollInterval: 20 * time.Millisecond,
	})
	defer runner.Close()

	runner.SetHealer(stubLocatorHealer{
		healedNode: &protocol.UINode{
			ClassName:  "android.widget.Button",
			ResourceID: "com.shop:id/btn_pay_v2",
			Text:       "确认付款",
			Clickable:  true,
			Enabled:    true,
			Bounds:     protocol.UIBounds{Left: 80, Top: 1200, Right: 496, Bottom: 1300},
		},
		reason: "Healed old #btn_pay_old_v1 -> #btn_pay_v2",
	})

	// Cancel caller HTTP request ctx immediately after StartRun returns to prove async worker survives HTTP response end!
	reqCtx, reqCancel := context.WithCancel(ctx)
	runs, err := runner.StartRun(reqCtx, "tc_auto_heal", []string{serial})
	reqCancel()
	if err != nil || len(runs) != 1 {
		t.Fatalf("StartRun(tc_auto_heal) = %+v, err=%v", runs, err)
	}

	finishedRun := waitRunFinished(t, st, runs[0].ID, 3*time.Second)
	if finishedRun.Status != protocol.TestRunStatusPassed {
		t.Fatalf("expected PASSED run, got %+v", finishedRun)
	}
	if finishedRun.PassedSteps != 2 || finishedRun.HealedSteps != 1 || finishedRun.FailedSteps != 0 {
		t.Fatalf("unexpected step counters: %+v", finishedRun)
	}
	if finishedRun.Steps[2].Status != protocol.StepStatusHealed || finishedRun.Steps[2].HealingReason == "" {
		t.Fatalf("expected step 3 HEALED, got %+v", finishedRun.Steps[2])
	}

	// Case 2: Failure without healer captures failure screenshot and skips subsequent steps on OnError="abort"
	runner.SetHealer(nil)
	tcFail := protocol.TestCase{
		ID:          "tc_abort_shot",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "失败自动截图与中断策略",
		Steps: []protocol.TestStep{
			{ID: "f1", Order: 1, Name: "Missing Element", Type: protocol.StepAssertExists, Strategy: protocol.LocatorID, Selector: "com.shop:id/never_exists", TimeoutMs: 60, OnError: protocol.StepErrorAbort},
			{ID: "f2", Order: 2, Name: "Should Skip", Type: protocol.StepKeyEvent, KeyCode: 3},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tcFail); err != nil {
		t.Fatal(err)
	}
	failRuns, err := runner.StartRun(ctx, "tc_abort_shot", []string{serial})
	if err != nil {
		t.Fatal(err)
	}
	gotFail := waitRunFinished(t, st, failRuns[0].ID, 3*time.Second)
	if gotFail.Status != protocol.TestRunStatusFailed || gotFail.FailedSteps != 1 {
		t.Fatalf("expected FAILED run, got %+v", gotFail)
	}
	if gotFail.Steps[0].Status != protocol.StepStatusFail || gotFail.Steps[0].ScreenshotBase64 != ctrl.screenshotB {
		t.Fatalf("expected automatic failure screenshot on failed step, got %+v", gotFail.Steps[0])
	}
	if gotFail.Steps[1].Status != protocol.StepStatusSkipped {
		t.Fatalf("expected step 2 SKIPPED after abort, got %+v", gotFail.Steps[1])
	}
}

func TestRunner_CanceledRunAlwaysMarksFailedNeverPassedOrStuckRunning(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "runner-cancel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctrl := newMockDeviceController()
	const serial = "Qin2Pro1911000823"
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:      serial,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Model:       "Qin 2 Pro",
		Width:       576,
		Height:      1440,
		State:       protocol.DeviceStateIdle,
	}

	step1Done := make(chan struct{})
	blockStep2 := make(chan struct{})
	ctrl.dumpFn = func(ser string, call int) (protocol.UIHierarchyResult, error) {
		if call == 1 {
			return protocol.UIHierarchyResult{
				Serial: ser,
				Width:  576,
				Height: 1440,
				Root: protocol.UINode{
					ClassName:  "android.widget.Button",
					ResourceID: "com.shop:id/btn_step1",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 10, Top: 10, Right: 100, Bottom: 80},
				},
			}, nil
		}
		select {
		case <-step1Done:
		default:
			close(step1Done)
		}
		<-blockStep2
		return protocol.UIHierarchyResult{}, fmt.Errorf("aborted")
	}

	tc := protocol.TestCase{
		ID:          "tc_cancel_midflight",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "取消回放状态校验",
		Steps: []protocol.TestStep{
			{ID: "c1", Order: 1, Name: "Step 1 Pass", Type: protocol.StepTap, Strategy: protocol.LocatorID, Selector: "com.shop:id/btn_step1", TimeoutMs: 500},
			{ID: "c2", Order: 2, Name: "Step 2 Canceled", Type: protocol.StepWaitMs, DurationMs: 5000},
			{ID: "c3", Order: 3, Name: "Step 3 Skipped", Type: protocol.StepKeyEvent, KeyCode: 3},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatal(err)
	}

	runner := NewRunner(RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		PollInterval: 20 * time.Millisecond,
	})

	runs, err := runner.StartRun(ctx, tc.ID, []string{serial})
	if err != nil || len(runs) != 1 {
		t.Fatalf("StartRun error=%v runs=%+v", err, runs)
	}

	// Also verify executeDeviceRun directly when ctx is already canceled before step 1 starts (0 FailedSteps, all Skipped!)
	preCanceledCtx, preCancel := context.WithCancel(ctx)
	preCancel()
	preRun := protocol.TestRun{
		ID:           "run_precanceled",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		ProjectID:    protocol.DefaultProjectID,
		CaseID:       tc.ID,
		CaseName:     tc.Name,
		DeviceSerial: serial,
		Status:       protocol.TestRunStatusRunning,
		TotalSteps:   len(tc.Steps),
		StartedAt:    time.Now().UnixMilli(),
	}
	if err := st.CreateTestRun(ctx, preRun); err != nil {
		t.Fatal(err)
	}
	runner.executeDeviceRun(preCanceledCtx, tc, ctrl.devices[serial], preRun)
	gotPre, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, preRun.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotPre.Status != protocol.TestRunStatusFailed {
		t.Fatalf("expected pre-canceled run (all steps SKIPPED, 0 FailedSteps) to be FAILED, got %q (%+v)", gotPre.Status, gotPre)
	}

	// Close runner while live run is waiting in Step 2 (StepWaitMs) -> must settle as FAILED, never RUNNING or PASSED
	close(blockStep2)
	_ = runner.Close()

	gotLive, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotLive.Status != protocol.TestRunStatusFailed {
		t.Fatalf("expected canceled in-flight run to settle as FAILED, got %q (%+v)", gotLive.Status, gotLive)
	}
}

func waitRunFinished(t *testing.T, st store.Store, runID string, timeout time.Duration) protocol.TestRun {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		run, err := st.GetTestRun(context.Background(), protocol.DefaultWorkspaceID, runID)
		if err == nil && run.Status != protocol.TestRunStatusRunning {
			return run
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for TestRun %s to finish", runID)
	return protocol.TestRun{}
}

func waitSuiteRunFinished(t *testing.T, st store.Store, suiteRunID string, timeout time.Duration) protocol.TestSuiteRun {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sr, err := st.GetTestSuiteRun(context.Background(), protocol.DefaultWorkspaceID, suiteRunID)
		if err == nil && sr.Status != protocol.TestRunStatusRunning {
			return sr
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for TestSuiteRun %s to finish", suiteRunID)
	return protocol.TestSuiteRun{}
}

func TestRunner_VariablesExtractTextIncludeCaseCycleIfExistsTapAndPopupWatchers(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "runner-v020.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctrl := newMockDeviceController()
	const serial = "HM_NEXT_DEV_01"
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:      serial,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Platform:    protocol.PlatformHarmonyOS,
		Model:       "Mate 60 Pro",
		Width:       1080,
		Height:      2400,
		State:       protocol.DeviceStateIdle,
	}

	// Configure project with Variables + DefaultPopupWatcherRules()
	proj := protocol.Project{
		ID:            "proj_vars_popup",
		WorkspaceID:   protocol.DefaultWorkspaceID,
		Name:          "变量提取与弹窗守护专项",
		Variables:     map[string]string{"APP_PKG": "com.aerotest.shop", "LOGIN_USER": "qa_lead"},
		PopupWatchers: DefaultPopupWatcherRules(),
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}

	// 1. Cycle detection test: A -> B -> A must return a clear cycle error before starting!
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_cycle_a",
		ProjectID: proj.ID,
		Name:      "Cycle A",
		Steps:     []protocol.TestStep{{ID: "a1", Order: 1, Type: protocol.StepIncludeCase, RefCaseID: "tc_cycle_b"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_cycle_b",
		ProjectID: proj.ID,
		Name:      "Cycle B",
		Steps:     []protocol.TestStep{{ID: "b1", Order: 1, Type: protocol.StepIncludeCase, RefCaseID: "tc_cycle_a"}},
	}); err != nil {
		t.Fatal(err)
	}

	runner := NewRunner(RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		PollInterval: 15 * time.Millisecond,
	})
	defer runner.Close()

	if _, err := runner.StartRun(ctx, "tc_cycle_a", []string{serial}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected includeCase cycle error on A -> B -> A, got %v", err)
	}

	// 2. Sub-case tc_sub_login: launches ${APP_PKG} and inputs ${LOGIN_USER}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_sub_login",
		ProjectID: proj.ID,
		Name:      "公共登录",
		Steps: []protocol.TestStep{
			{ID: "sub1", Order: 1, Name: "启动商城", Type: protocol.StepLaunchApp, PackageName: "${APP_PKG}"},
			{ID: "sub2", Order: 2, Name: "输入账号", Type: protocol.StepInputText, Strategy: protocol.LocatorID, Selector: "${APP_PKG}:id/et_user", Text: "${LOGIN_USER}"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate an unexpected permission dialog ("允许") blocking the screen on the first dump when locating order summary,
	// plus an optional promo close button ("关闭红包") present for ifExistsTap #1 and absent for ifExistsTap #2.
	var (
		stateMu          sync.Mutex
		permissionShown  = true
		promoBannerShown = true
	)

	ctrl.dumpFn = func(ser string, _ int) (protocol.UIHierarchyResult, error) {
		stateMu.Lock()
		perm := permissionShown
		promo := promoBannerShown
		stateMu.Unlock()

		var children []protocol.UINode
		if perm {
			// Unexpected system permission dialog covers the screen!
			children = append(children, protocol.UINode{
				ClassName:  "android.widget.Button",
				ResourceID: "com.android.permissioncontroller:id/permission_allow_button",
				Text:       "允许",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 600, Top: 1300, Right: 900, Bottom: 1420}, // center (750, 1360)
			})
		} else {
			children = append(children,
				protocol.UINode{
					ClassName:  "android.widget.EditText",
					ResourceID: "com.aerotest.shop:id/et_user",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 100, Top: 400, Right: 980, Bottom: 500},
				},
				protocol.UINode{
					ClassName:  "android.widget.TextView",
					ResourceID: "com.aerotest.shop:id/tv_order_banner",
					Text:       "下单成功！订单号：ORD-20261211-8899，请妥善保存",
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 80, Top: 600, Right: 1000, Bottom: 700},
				},
				protocol.UINode{
					ClassName:  "android.widget.EditText",
					ResourceID: "com.aerotest.shop:id/et_search",
					Text:       "已填入: ORD-20261211-8899 (Mate 60 Pro)",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 100, Top: 800, Right: 980, Bottom: 900},
				},
			)
			if promo {
				children = append(children, protocol.UINode{
					ClassName:  "android.widget.ImageView",
					ContentDesc: "关闭红包",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 900, Top: 200, Right: 1000, Bottom: 300}, // center (950, 250)
				})
			}
		}

		return protocol.UIHierarchyResult{
			Serial: ser,
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children:  children,
			},
		}, nil
	}

	// Hook ExecuteAction: when PopupWatcher taps (750, 1360), dismiss the permission dialog!
	// When ifExistsTap taps (950, 250), dismiss the promo banner!
	origExec := ctrl.ExecuteAction
	_ = origExec
	// Wrap via custom dump/action state synchronization: check actions inside dumpFn!
	ctrl.dumpFn = func(ser string, _ int) (protocol.UIHierarchyResult, error) {
		ctrl.mu.Lock()
		acts := append([]protocol.AutomationActionPayload(nil), ctrl.actions[ser]...)
		ctrl.mu.Unlock()

		stateMu.Lock()
		for _, a := range acts {
			if a.Action == protocol.AutomationActionTap && a.X == 750 && a.Y == 1360 {
				permissionShown = false
			}
			if a.Action == protocol.AutomationActionTap && a.X == 950 && a.Y == 250 {
				promoBannerShown = false
			}
		}
		perm := permissionShown
		promo := promoBannerShown
		stateMu.Unlock()

		var children []protocol.UINode
		if perm {
			children = append(children, protocol.UINode{
				ClassName:  "android.widget.Button",
				ResourceID: "com.android.permissioncontroller:id/permission_allow_button",
				Text:       "允许",
				Clickable:  true,
				Enabled:    true,
				Bounds:     protocol.UIBounds{Left: 600, Top: 1300, Right: 900, Bottom: 1420},
			})
		} else {
			children = append(children,
				protocol.UINode{
					ClassName:  "android.widget.EditText",
					ResourceID: "com.aerotest.shop:id/et_user",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 100, Top: 400, Right: 980, Bottom: 500},
				},
				protocol.UINode{
					ClassName:  "android.widget.TextView",
					ResourceID: "com.aerotest.shop:id/tv_order_banner",
					Text:       "下单成功！订单号：ORD-20261211-8899，请妥善保存",
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 80, Top: 600, Right: 1000, Bottom: 700},
				},
				protocol.UINode{
					ClassName:  "android.widget.EditText",
					ResourceID: "com.aerotest.shop:id/et_search",
					Text:       "已填入: ORD-20261211-8899 (Mate 60 Pro)",
					Clickable:  true,
					Enabled:    true,
					Bounds:     protocol.UIBounds{Left: 100, Top: 800, Right: 980, Bottom: 900},
				},
			)
			if promo {
				children = append(children, protocol.UINode{
					ClassName:   "android.widget.ImageView",
					ContentDesc: "关闭红包",
					Clickable:   true,
					Enabled:     true,
					Bounds:      protocol.UIBounds{Left: 900, Top: 200, Right: 1000, Bottom: 300},
				})
			}
		}

		return protocol.UIHierarchyResult{
			Serial: ser,
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children:  children,
			},
		}, nil
	}

	mainCase := protocol.TestCase{
		ID:        "tc_main_order",
		ProjectID: proj.ID,
		Name:      "下单提取单号与二次查询",
		Steps: []protocol.TestStep{
			{ID: "m1", Order: 1, Name: "前置: 登录", Type: protocol.StepIncludeCase, RefCaseID: "tc_sub_login"},
			{ID: "m2", Order: 2, Name: "可选关闭首屏红包(存在)", Type: protocol.StepIfExistsTap, Strategy: protocol.LocatorAccessibilityID, Selector: "关闭红包", TimeoutMs: 120},
			{ID: "m3", Order: 3, Name: "可选关闭二次广告(不存在跳过)", Type: protocol.StepIfExistsTap, Strategy: protocol.LocatorText, Selector: "不存在的广告弹窗", TimeoutMs: 60},
			{
				ID:             "m4",
				Order:          4,
				Name:           "提取订单号",
				Type:           protocol.StepExtractText,
				Strategy:       protocol.LocatorID,
				Selector:       "${APP_PKG}:id/tv_order_banner",
				ExtractPattern: `订单号：(ORD-[0-9-]+)`,
				SaveAs:         "ORDER_NO",
			},
			{
				ID:       "m5",
				Order:    5,
				Name:     "使用提取变量输入查询",
				Type:     protocol.StepInputText,
				Strategy: protocol.LocatorID,
				Selector: "${APP_PKG}:id/et_search",
				Text:     "${ORDER_NO}_${DEVICE_SERIAL}",
			},
			{
				ID:       "m6",
				Order:    6,
				Name:     "断言包含提取单号与机型内置变量",
				Type:     protocol.StepAssertTextContains,
				Strategy: protocol.LocatorID,
				Selector: "${APP_PKG}:id/et_search",
				Text:     "${ORDER_NO} (${DEVICE_MODEL})",
			},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, mainCase); err != nil {
		t.Fatal(err)
	}

	runs, err := runner.StartRun(ctx, mainCase.ID, []string{serial})
	if err != nil || len(runs) != 1 {
		t.Fatalf("StartRun(tc_main_order) err=%v runs=%+v", err, runs)
	}
	got := waitRunFinished(t, st, runs[0].ID, 4*time.Second)
	if got.Status != protocol.TestRunStatusPassed {
		t.Fatalf("expected PASSED run, got status=%s steps=%+v", got.Status, got.Steps)
	}
	// 2 expanded steps from includeCase + 5 remaining steps = 7 steps total
	if len(got.Steps) != 7 {
		t.Fatalf("expected 7 expanded steps, got %d: %+v", len(got.Steps), got.Steps)
	}
	if got.Steps[1].Name != "[前置: 登录] 输入账号" {
		t.Fatalf("expected descriptive expanded step name '[前置: 登录] 输入账号', got %q", got.Steps[1].Name)
	}
	if len(got.Steps[1].DismissedPopups) != 1 || !strings.Contains(got.Steps[1].DismissedPopups[0], "允许") {
		t.Fatalf("expected step 2 to auto-dismiss '允许' popup via PopupWatcher, got %+v", got.Steps[1].DismissedPopups)
	}
	if got.Steps[2].Status != protocol.StepStatusPass {
		t.Fatalf("expected present ifExistsTap to PASS, got %+v", got.Steps[2])
	}
	if got.Steps[3].Status != protocol.StepStatusSkipped {
		t.Fatalf("expected absent ifExistsTap to be SKIPPED without failing case, got %+v", got.Steps[3])
	}
	if got.Steps[4].ExtractedVar != "ORDER_NO" || got.Steps[4].ExtractedValue != "ORD-20261211-8899" {
		t.Fatalf("unexpected extractText result: %+v", got.Steps[4])
	}

	// Verify interpolated LaunchApp package and InputText values reached DeviceController!
	ctrl.mu.Lock()
	launched := append([]string(nil), ctrl.launched[serial]...)
	actions := append([]protocol.AutomationActionPayload(nil), ctrl.actions[serial]...)
	ctrl.mu.Unlock()

	if len(launched) != 1 || launched[0] != "com.aerotest.shop" {
		t.Fatalf("expected interpolated LaunchApp 'com.aerotest.shop', got %+v", launched)
	}
	var inputTexts []string
	for _, a := range actions {
		if a.Action == protocol.AutomationActionInputText {
			inputTexts = append(inputTexts, a.Text)
		}
	}
	if len(inputTexts) != 2 || inputTexts[0] != "qa_lead" || inputTexts[1] != "ORD-20261211-8899_HM_NEXT_DEV_01" {
		t.Fatalf("expected interpolated inputTexts [qa_lead, ORD-20261211-8899_HM_NEXT_DEV_01], got %+v", inputTexts)
	}
}

func TestRunner_TestSuiteSetupCasesTeardownAlwaysExecutesAndYAMLBundleRemappingAndHTMLReportXSS(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "suite-bundle-html.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctrl := newMockDeviceController()
	const devSerial = "Pixel8_<script>alert(1)</script>"
	ctrl.devices[devSerial] = protocol.DeviceSnapshot{
		Serial:      devSerial,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Model:       "Pixel 8 <img src=x onerror=alert(1)>",
		Width:       1080,
		Height:      2400,
		State:       protocol.DeviceStateIdle,
	}

	proj := protocol.Project{
		ID:            "proj_suite_orig",
		WorkspaceID:   protocol.DefaultWorkspaceID,
		Name:          "支付回归套件工程",
		Variables:     map[string]string{"PKG": "com.pay.demo"},
		PopupWatchers: DefaultPopupWatcherRules(),
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}

	if err := st.UpsertElement(ctx, protocol.SavedElement{
		ID:        "el_orig_btn",
		ProjectID: proj.ID,
		Name:      "结算按钮",
		Strategy:  protocol.LocatorID,
		Selector:  "com.pay.demo:id/btn_checkout",
	}); err != nil {
		t.Fatal(err)
	}

	// Setup case launches app; Business Case 1 uses includeCase + ElementID and passes; Business Case 2 fails; Teardown stops app!
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_setup_orig",
		ProjectID: proj.ID,
		Name:      "全局前置启动",
		Steps:     []protocol.TestStep{{ID: "s1", Order: 1, Name: "Launch", Type: protocol.StepLaunchApp, PackageName: "${PKG}"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_sub_helper",
		ProjectID: proj.ID,
		Name:      "公共校验子用例",
		Steps:     []protocol.TestStep{{ID: "h1", Order: 1, Name: "Tap Checkout", Type: protocol.StepTap, ElementID: "el_orig_btn"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_case_pass_orig",
		ProjectID: proj.ID,
		Name:      "业务用例1-通过",
		Steps:     []protocol.TestStep{{ID: "p1", Order: 1, Name: "调用公共子用例", Type: protocol.StepIncludeCase, RefCaseID: "tc_sub_helper"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_case_fail_orig",
		ProjectID: proj.ID,
		Name:      "业务用例2-断言失败 <b>XSS</b>",
		Steps: []protocol.TestStep{{
			ID:        "f1",
			Order:     1,
			Name:      "Missing <script>evil()</script>",
			Type:      protocol.StepAssertExists,
			Strategy:  protocol.LocatorID,
			Selector:  "com.pay.demo:id/missing_<script>",
			TimeoutMs: 40,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:        "tc_teardown_orig",
		ProjectID: proj.ID,
		Name:      "全局后置清理",
		Steps:     []protocol.TestStep{{ID: "t1", Order: 1, Name: "Stop App", Type: protocol.StepStopApp, PackageName: "${PKG}"}},
	}); err != nil {
		t.Fatal(err)
	}

	origSuite := protocol.TestSuite{
		ID:             "suite_orig",
		ProjectID:      proj.ID,
		Name:           "核心支付全链路套件 <script>suiteXSS()</script>",
		SetupCaseID:    "tc_setup_orig",
		CaseIDs:        []string{"tc_case_pass_orig", "tc_case_fail_orig"},
		TeardownCaseID: "tc_teardown_orig",
		WebhookToken:   "secret_live_token_should_not_export",
	}
	if err := st.CreateOrUpdateTestSuite(ctx, origSuite); err != nil {
		t.Fatal(err)
	}

	// 1. Export YAML bundle -> Import into same workspace -> verify every ID and reference is freshly remapped!
	yamlBytes, contentType, err := ExportProjectBundle(ctx, st, protocol.DefaultWorkspaceID, proj.ID, "yaml")
	if err != nil {
		t.Fatalf("ExportProjectBundle(yaml) error: %v", err)
	}
	if !strings.Contains(contentType, "yaml") {
		t.Fatalf("unexpected YAML contentType: %q", contentType)
	}
	if strings.Contains(string(yamlBytes), "secret_live_token_should_not_export") {
		t.Fatalf("exported YAML bundle leaked live WebhookToken!\n%s", string(yamlBytes))
	}

	imported, err := ImportProjectBundle(ctx, st, protocol.DefaultWorkspaceID, yamlBytes, "", "导入后的独立工程")
	if err != nil {
		t.Fatalf("ImportProjectBundle(yaml) error: %v", err)
	}
	if imported.Project.ID == proj.ID || imported.Project.Name != "导入后的独立工程" {
		t.Fatalf("expected fresh project ID & overridden name, got %+v", imported.Project)
	}
	if len(imported.Elements) != 1 || imported.Elements[0].ID == "el_orig_btn" {
		t.Fatalf("expected remapped Element ID, got %+v", imported.Elements)
	}
	newElID := imported.Elements[0].ID
	caseByName := make(map[string]protocol.TestCase, len(imported.Cases))
	for _, c := range imported.Cases {
		if c.ID == "tc_setup_orig" || c.ID == "tc_sub_helper" || c.ID == "tc_case_pass_orig" || c.ID == "tc_case_fail_orig" || c.ID == "tc_teardown_orig" {
			t.Fatalf("expected fresh TestCase ID, got unmapped %q", c.ID)
		}
		caseByName[c.Name] = c
	}
	if caseByName["公共校验子用例"].Steps[0].ElementID != newElID {
		t.Fatalf("expected TestStep.ElementID remapped to %q, got %+v", newElID, caseByName["公共校验子用例"].Steps[0])
	}
	if caseByName["业务用例1-通过"].Steps[0].RefCaseID != caseByName["公共校验子用例"].ID {
		t.Fatalf("expected includeCase RefCaseID remapped to %q, got %+v",
			caseByName["公共校验子用例"].ID, caseByName["业务用例1-通过"].Steps[0])
	}
	if len(imported.Suites) != 1 {
		t.Fatalf("expected 1 imported suite, got %+v", imported.Suites)
	}
	impSuite := imported.Suites[0]
	if impSuite.ID == origSuite.ID || len(impSuite.WebhookToken) != 32 || impSuite.WebhookToken == origSuite.WebhookToken {
		t.Fatalf("expected fresh Suite ID & 32-char hex WebhookToken, got %+v", impSuite)
	}
	if impSuite.SetupCaseID != caseByName["全局前置启动"].ID ||
		impSuite.TeardownCaseID != caseByName["全局后置清理"].ID ||
		len(impSuite.CaseIDs) != 2 ||
		impSuite.CaseIDs[0] != caseByName["业务用例1-通过"].ID ||
		impSuite.CaseIDs[1] != caseByName["业务用例2-断言失败 <b>XSS</b>"].ID {
		t.Fatalf("expected Suite Setup/CaseIDs/Teardown remapped, got %+v", impSuite)
	}

	// 2. Execute the IMPORTED TestSuite! Verify Setup -> Case 1 (PASS) -> Case 2 (FAIL) -> Teardown (STILL RUNS!).
	ctrl.dumpFn = func(ser string, _ int) (protocol.UIHierarchyResult, error) {
		return protocol.UIHierarchyResult{
			Serial: ser,
			Width:  1080,
			Height: 2400,
			Root: protocol.UINode{
				ClassName: "android.widget.FrameLayout",
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						ClassName:  "android.widget.Button",
						ResourceID: "com.pay.demo:id/btn_checkout",
						Text:       "去结算",
						Clickable:  true,
						Enabled:    true,
						Bounds:     protocol.UIBounds{Left: 200, Top: 1800, Right: 880, Bottom: 1950},
					},
				},
			},
		}, nil
	}

	runner := NewRunner(RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		PollInterval: 15 * time.Millisecond,
	})
	defer runner.Close()

	sr, err := runner.StartSuiteRunInWorkspace(ctx, protocol.DefaultWorkspaceID, impSuite.ID, []string{devSerial}, "webhook")
	if err != nil {
		t.Fatalf("StartSuiteRunInWorkspace error: %v", err)
	}
	finalSR := waitSuiteRunFinished(t, st, sr.ID, 5*time.Second)
	if finalSR.Status != protocol.TestRunStatusFailed {
		t.Fatalf("expected FAILED suite status due to Case 2 failure, got %+v", finalSR)
	}
	// Setup (PASS) + Case 1 (PASS) + Case 2 (FAIL) + Teardown (PASS) = 4 runs, 3 passed, 1 failed!
	if finalSR.TotalRuns != 4 || finalSR.PassedRuns != 3 || finalSR.FailedRuns != 1 || len(finalSR.RunIDs) != 4 {
		t.Fatalf("expected 4 sub-runs (3 passed, 1 failed including Teardown), got %+v", finalSR)
	}

	ctrl.mu.Lock()
	stoppedApps := append([]string(nil), ctrl.stopped[devSerial]...)
	ctrl.mu.Unlock()
	if len(stoppedApps) != 1 || stoppedApps[0] != "com.pay.demo" {
		t.Fatalf("expected Teardown StopApp('com.pay.demo') to execute despite Case 2 failure, got %+v", stoppedApps)
	}

	// 3. Render standalone HTML matrix report and verify XSS escaping + inline Base64 screenshot!
	htmlBytes, err := RenderSuiteRunHTML(ctx, st, protocol.DefaultWorkspaceID, finalSR.ID)
	if err != nil {
		t.Fatalf("RenderSuiteRunHTML error: %v", err)
	}
	htmlStr := string(htmlBytes)
	for _, forbiddenRaw := range []string{
		"<script>alert(1)</script>",
		"<img src=x onerror=alert(1)>",
		"<script>suiteXSS()</script>",
		"<script>evil()</script>",
		"#ZgotmplZ",
	} {
		if strings.Contains(htmlStr, forbiddenRaw) {
			t.Fatalf("HTML report contained unescaped XSS or broken template sanitization %q!", forbiddenRaw)
		}
	}
	if !strings.Contains(htmlStr, "&lt;script&gt;suiteXSS()&lt;/script&gt;") {
		t.Fatalf("expected escaped suite name in HTML report")
	}
	if !strings.Contains(htmlStr, "data:image/png;base64,"+ctrl.screenshotB) {
		t.Fatalf("expected valid inline Base64 failure screenshot in HTML report")
	}
}
