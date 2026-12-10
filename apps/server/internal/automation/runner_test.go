package automation

import (
	"context"
	"fmt"
	"path/filepath"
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
