package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/automation"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type fakeAIDeviceController struct {
	mu          sync.Mutex
	devices     map[string]protocol.DeviceSnapshot
	trees       map[string]protocol.UIHierarchyResult
	actions     map[string][]protocol.AutomationActionPayload
	launched    map[string][]string
	screenshotB string
}

func newFakeAIDeviceController() *fakeAIDeviceController {
	return &fakeAIDeviceController{
		devices:     make(map[string]protocol.DeviceSnapshot),
		trees:       make(map[string]protocol.UIHierarchyResult),
		actions:     make(map[string][]protocol.AutomationActionPayload),
		launched:    make(map[string][]string),
		screenshotB: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
	}
}

func (f *fakeAIDeviceController) GetDevice(_ context.Context, workspaceID, serial string) (protocol.DeviceSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[serial]
	if !ok || (workspaceID != "" && d.WorkspaceID != "" && d.WorkspaceID != workspaceID) {
		return protocol.DeviceSnapshot{}, fmt.Errorf("device %s not found", serial)
	}
	return d, nil
}

func (f *fakeAIDeviceController) DumpUIHierarchy(_ context.Context, _, serial string) (protocol.UIHierarchyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tree, ok := f.trees[serial]
	if !ok {
		return protocol.UIHierarchyResult{}, fmt.Errorf("no ui tree for %s", serial)
	}
	return tree, nil
}

func (f *fakeAIDeviceController) ExecuteAction(
	_ context.Context,
	_, serial string,
	action protocol.AutomationActionPayload,
) (protocol.AutomationActionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions[serial] = append(f.actions[serial], action)
	if action.Action == protocol.AutomationActionScreenshot {
		return protocol.AutomationActionResult{ScreenshotBase64: f.screenshotB}, nil
	}
	return protocol.AutomationActionResult{}, nil
}

func (f *fakeAIDeviceController) LaunchApp(_ context.Context, _, serial, pkg string) error {
	f.mu.Lock()
	f.launched[serial] = append(f.launched[serial], pkg)
	f.mu.Unlock()
	return nil
}

func (f *fakeAIDeviceController) StopApp(_ context.Context, _, _, _ string) error {
	return nil
}

type recordingCreditMeter struct {
	mu       sync.Mutex
	features []string
	denyErr  error
}

func (m *recordingCreditMeter) ConsumeAICredit(_ context.Context, _, feature string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.denyErr != nil {
		return m.denyErr
	}
	m.features = append(m.features, feature)
	return nil
}

func buildDemoLoginTree(serial string) protocol.UIHierarchyResult {
	root := protocol.UINode{
		ClassName:   "android.widget.FrameLayout",
		PackageName: "com.shop.app",
		Enabled:     true,
		Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			{
				ClassName:   "android.widget.EditText",
				PackageName: "com.shop.app",
				ResourceID:  "com.shop.app:id/et_username",
				ContentDesc: "用户名输入框",
				Focusable:   true,
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 80, Top: 500, Right: 1000, Bottom: 640},
			},
			{
				ClassName:   "android.widget.EditText",
				PackageName: "com.shop.app",
				ResourceID:  "com.shop.app:id/et_password",
				ContentDesc: "密码输入框",
				Focusable:   true,
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 80, Top: 700, Right: 1000, Bottom: 840},
			},
			{
				ClassName:   "android.widget.Button",
				PackageName: "com.shop.app",
				ResourceID:  "com.shop.app:id/submit_signin",
				Text:        "立即登录",
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 80, Top: 960, Right: 1000, Bottom: 1120},
			},
			{
				ClassName:   "android.widget.Button",
				PackageName: "com.shop.app",
				ResourceID:  "com.shop.app:id/dialog_confirm_v2",
				Text:        "确定",
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 560, Top: 1400, Right: 960, Bottom: 1540},
			},
		},
	}
	agentcore.PopulateNodeLocators(&root)
	return protocol.UIHierarchyResult{
		Serial: serial,
		Width:  1080,
		Height: 2400,
		Root:   root,
	}
}

func TestAIConfig_MaskingClearPresetsSSRFAndCreditMeter(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ai-cfg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := NewService(ServiceConfig{Store: st})

	// 1. Default config enables self-healing and has no API key
	defCfg, err := svc.GetConfig(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	if !defCfg.EnableSelfHealing || defCfg.HasAPIKey || defCfg.Provider != protocol.AIProviderOpenAI {
		t.Fatalf("unexpected default AIConfig: %+v", defCfg)
	}

	// 2. Save DeepSeek preset with API key -> masked on read (`sk-****1234`), never echoes raw secret
	saved, err := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderDeepSeek,
		APIKey:            "sk-deepseek-prod-9988771234",
		EnableSelfHealing: true,
	})
	if err != nil {
		t.Fatalf("UpdateConfig(deepseek): %v", err)
	}
	if !saved.HasAPIKey || saved.APIKeyMasked != "sk-****1234" || strings.Contains(saved.APIKeyMasked, "998877") {
		t.Fatalf("expected masked sk-****1234, got %+v", saved)
	}
	if saved.BaseURL != "https://api.deepseek.com/v1" || saved.Model != "deepseek-chat" {
		t.Fatalf("unexpected deepseek preset defaults: %+v", saved)
	}

	// 3. Empty APIKey keeps existing key
	kept, err := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderQwen,
		APIKey:            "",
		EnableSelfHealing: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !kept.HasAPIKey || kept.APIKeyMasked != "sk-****1234" || kept.EnableSelfHealing {
		t.Fatalf("expected existing key kept and self-healing false, got %+v", kept)
	}
	if kept.BaseURL != "https://dashscope.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("unexpected qwen default baseUrl: %s", kept.BaseURL)
	}

	// 4. "__CLEAR__" clears stored APIKey
	cleared, err := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderGemini,
		APIKey:            protocol.AIClearAPIKeySentinel,
		EnableSelfHealing: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleared.HasAPIKey || cleared.APIKeyMasked != "" || cleared.BaseURL != "https://generativelanguage.googleapis.com/v1beta/openai" {
		t.Fatalf("expected cleared key and gemini preset URL, got %+v", cleared)
	}

	// 5. SSRF block on link-local 169.254.0.0/16 and cloud metadata hosts
	for _, blockedURL := range []string{
		"http://169.254.169.254/latest/meta-data",
		"http://[fe80::1]:8080/v1",
		"https://metadata.google.internal/v1",
		"https://user:secret@gateway.internal/v1",
	} {
		if _, sErr := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
			Provider: protocol.AIProviderCustom,
			BaseURL:  blockedURL,
			Model:    "qwen2.5-coder",
		}); sErr == nil || !errors.Is(sErr, ErrInvalidInput) {
			t.Fatalf("expected SSRF ErrInvalidInput for %q, got %v", blockedURL, sErr)
		}
	}

	// 6. CreditMeter quota rejection propagates cleanly
	quotaErr := errors.New("cloud: monthly AI credit quota exceeded")
	meter := &recordingCreditMeter{denyErr: quotaErr}
	svc.SetCreditMeter(meter)
	if _, qErr := svc.DiagnoseLogs(ctx, protocol.DefaultWorkspaceID, protocol.AILogDiagnosisRequest{
		Source: "logcat",
		Logs:   "E/AndroidRuntime: FATAL EXCEPTION: main",
	}); !errors.Is(qErr, quotaErr) {
		t.Fatalf("expected CreditMeter quotaErr, got %v", qErr)
	}
}

func TestAIService_OfflineHeuristicSuite_AllFourCapabilities(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ai-offline.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const serial = "Qin2Pro1911000823"
	ctrl := newFakeAIDeviceController()
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:         serial,
		WorkspaceID:    protocol.DefaultWorkspaceID,
		Platform:       protocol.PlatformAndroid,
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "12",
		SDKInt:         31,
		Width:          1080,
		Height:         2400,
		State:          protocol.DeviceStateIdle,
	}
	ctrl.trees[serial] = buildDemoLoginTree(serial)

	meter := &recordingCreditMeter{}
	svc := NewService(ServiceConfig{
		Store:       st,
		Controller:  ctrl,
		CreditMeter: meter,
	})

	// 1) Offline Heuristic Case Generation with Live UI Hierarchy binding
	genResp, err := svc.GenerateTestCase(ctx, protocol.DefaultWorkspaceID, protocol.AIGenerateCaseRequest{
		Name:   "商城账号登录冒烟",
		Serial: serial,
		Prompt: `1. 唤醒屏幕
2. 启动 com.shop.app
3. 在用户名输入框输入 "alice@aerotest.dev"
4. 在密码输入框输入 "Pass1234"
5. 点击立即登录按钮
6. 等待 1.5s
7. 断言页面包含 "欢迎"
8. 截图`,
	})
	if err != nil {
		t.Fatalf("GenerateTestCase(offline) error: %v", err)
	}
	if genResp.EngineUsed != protocol.AIEngineHeuristicDOM {
		t.Fatalf("EngineUsed = %q, want %q", genResp.EngineUsed, protocol.AIEngineHeuristicDOM)
	}
	if len(genResp.TestCase.Steps) != 8 {
		t.Fatalf("expected 8 generated steps, got %d: %+v", len(genResp.TestCase.Steps), genResp.TestCase.Steps)
	}
	if genResp.TestCase.Steps[0].Type != protocol.StepKeyEvent || genResp.TestCase.Steps[0].KeyCode != 224 {
		t.Fatalf("step 1 want keyEvent(224), got %+v", genResp.TestCase.Steps[0])
	}
	if genResp.TestCase.Steps[1].Type != protocol.StepLaunchApp || genResp.TestCase.Steps[1].PackageName != "com.shop.app" {
		t.Fatalf("step 2 want launchApp(com.shop.app), got %+v", genResp.TestCase.Steps[1])
	}
	if genResp.TestCase.Steps[2].Type != protocol.StepInputText ||
		genResp.TestCase.Steps[2].Selector != "com.shop.app:id/et_username" ||
		genResp.TestCase.Steps[2].Text != "alice@aerotest.dev" {
		t.Fatalf("step 3 want bound #et_username inputText, got %+v", genResp.TestCase.Steps[2])
	}
	if genResp.TestCase.Steps[4].Type != protocol.StepTap ||
		genResp.TestCase.Steps[4].Selector != "com.shop.app:id/submit_signin" ||
		genResp.TestCase.Steps[4].Target == nil ||
		genResp.TestCase.Steps[4].Target.SemanticFingerprint == "" {
		t.Fatalf("step 5 want live-bound #submit_signin tap with semanticFingerprint, got %+v", genResp.TestCase.Steps[4])
	}

	// 2) Offline Heuristic Locator Self-Healing wired into automation.Runner!
	// Step 1 uses broken `com.shop.app:id/btn_login` -> heals to `com.shop.app:id/submit_signin` ("立即登录")
	// Step 2 uses broken `com.shop.app:id/btn_ok` -> heals to `com.shop.app:id/dialog_confirm_v2` ("确定")
	brokenTC := protocol.TestCase{
		ID:          "tc_broken_selectors",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "改版控件离线语义自愈回放",
		Steps: []protocol.TestStep{
			{
				ID:        "s1",
				Order:     1,
				Name:      "Tap Legacy Login",
				Type:      protocol.StepTap,
				Strategy:  protocol.LocatorID,
				Selector:  "com.shop.app:id/btn_login",
				TimeoutMs: 50,
			},
			{
				ID:        "s2",
				Order:     2,
				Name:      "Tap Legacy OK",
				Type:      protocol.StepTap,
				Strategy:  protocol.LocatorID,
				Selector:  "com.shop.app:id/btn_ok",
				TimeoutMs: 50,
			},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, brokenTC); err != nil {
		t.Fatal(err)
	}

	runner := automation.NewRunner(automation.RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		Healer:       svc,
		PollInterval: 15 * time.Millisecond,
	})
	defer runner.Close()

	runs, err := runner.StartRun(ctx, brokenTC.ID, []string{serial})
	if err != nil || len(runs) != 1 {
		t.Fatalf("runner.StartRun: %v", err)
	}
	healedRun := waitForTestRunDone(t, st, runs[0].ID)
	if healedRun.Status != protocol.TestRunStatusPassed || healedRun.HealedSteps != 2 || healedRun.FailedSteps != 0 {
		t.Fatalf("expected PASSED with 2 HEALED steps, got %+v", healedRun)
	}
	for idx, stRes := range healedRun.Steps {
		if stRes.Status != protocol.StepStatusHealed || !strings.Contains(stRes.HealingReason, protocol.AIEngineHeuristicSelfHeal) {
			t.Fatalf("step %d expected HEALED via heuristic_self_heal, got %+v", idx+1, stRes)
		}
	}

	// Verify disabling EnableSelfHealing causes unhealable step to FAIL cleanly
	if _, err := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderOpenAI,
		EnableSelfHealing: false,
	}); err != nil {
		t.Fatal(err)
	}
	noHealRuns, err := runner.StartRun(ctx, brokenTC.ID, []string{serial})
	if err != nil {
		t.Fatal(err)
	}
	failedRun := waitForTestRunDone(t, st, noHealRuns[0].ID)
	if failedRun.Status != protocol.TestRunStatusFailed || failedRun.HealedSteps != 0 {
		t.Fatalf("expected FAILED when EnableSelfHealing==false, got %+v", failedRun)
	}

	// 3) Offline TestRun Failure Analysis persisting AISummary in SQLite
	analysis, err := svc.AnalyzeTestRun(ctx, protocol.DefaultWorkspaceID, failedRun.ID)
	if err != nil {
		t.Fatalf("AnalyzeTestRun(offline): %v", err)
	}
	if analysis.EngineUsed != protocol.AIEngineHeuristicRules || analysis.Summary == "" || analysis.RootCause == "" || len(analysis.Recommendations) == 0 {
		t.Fatalf("unexpected offline run analysis: %+v", analysis)
	}
	reloadedRun, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, failedRun.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reloadedRun.AISummary, analysis.Summary) {
		t.Fatalf("expected TestRun.AISummary persisted in SQLite, got %q", reloadedRun.AISummary)
	}

	// 4) Offline Expert Logcat / Sidecar Diagnostics across key mobile signatures
	logCases := []struct {
		name         string
		logs         string
		wantSeverity string
		wantCategory string
	}{
		{
			name:         "Android FATAL EXCEPTION",
			logs:         "12-10 17:01:02.111 E/AndroidRuntime(12345): FATAL EXCEPTION: main\njava.lang.NullPointerException: Attempt to invoke virtual method on a null object reference\n\tat com.shop.app.CheckoutActivity.onPayClick(CheckoutActivity.kt:88)",
			wantSeverity: protocol.AISeverityCritical,
			wantCategory: "APP_CRASH",
		},
		{
			name:         "Android ANR",
			logs:         "12-10 17:02:00.000 E/ActivityManager(1002): ANR in com.shop.app (com.shop.app/.MainActivity)\nReason: Input dispatching timed out (Waiting to send non-key event)",
			wantSeverity: protocol.AISeverityCritical,
			wantCategory: "ANR_FREEZE",
		},
		{
			name:         "OutOfMemoryError",
			logs:         "java.lang.OutOfMemoryError: Failed to allocate a 67108876 byte allocation with 8388608 free bytes and 12MB until OOM",
			wantSeverity: protocol.AISeverityCritical,
			wantCategory: "MEMORY_OOM",
		},
		{
			name:         "MediaCodec Exception",
			logs:         "E/scrcpy: android.media.MediaCodec$CodecException: Error 0xfffffc0e",
			wantSeverity: protocol.AISeverityWarning,
			wantCategory: "MEDIA_CODEC",
		},
		{
			name:         "APK Install Failed",
			logs:         "adb: failed to install app-release.apk: Failure [INSTALL_FAILED_UPDATE_INCOMPATIBLE: Package com.shop.app signatures do not match]",
			wantSeverity: protocol.AISeverityWarning,
			wantCategory: "APK_INSTALL",
		},
		{
			name:         "SecurityException INJECT_EVENTS",
			logs:         "java.lang.SecurityException: Injecting to another application requires INJECT_EVENTS permission",
			wantSeverity: protocol.AISeverityWarning,
			wantCategory: "PERMISSION_DENIAL",
		},
		{
			name:         "ADB Unauthorized",
			logs:         "error: device unauthorized. Please check the confirmation dialog on your device. $ADB_VENDOR_KEYS is not set",
			wantSeverity: protocol.AISeverityCritical,
			wantCategory: "ADB_AUTH",
		},
		{
			name:         "iOS WDA usbmuxd",
			logs:         "usbmuxd connect :8100 WebDriverAgent connection refused: DeveloperDiskImage missing",
			wantSeverity: protocol.AISeverityCritical,
			wantCategory: "IOS_WDA_USBMUX",
		},
	}

	for _, tc := range logCases {
		diagResp, dErr := svc.DiagnoseLogs(ctx, protocol.DefaultWorkspaceID, protocol.AILogDiagnosisRequest{
			Source:      protocol.AILogSourceLogcat,
			DeviceModel: "Qin 2 Pro",
			Logs:        tc.logs,
		})
		if dErr != nil {
			t.Fatalf("DiagnoseLogs(%s) error: %v", tc.name, dErr)
		}
		if diagResp.EngineUsed != protocol.AIEngineHeuristicRules ||
			diagResp.Severity != tc.wantSeverity ||
			diagResp.Category != tc.wantCategory ||
			len(diagResp.Recommendations) == 0 {
			t.Fatalf("DiagnoseLogs(%s) unexpected result: %+v", tc.name, diagResp)
		}
	}
}

func TestAIService_MockOpenAIGateway_MultimodalVisionAndAllFourCapabilities(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ai-llm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const serial = "Pixel8_AI_Test"
	ctrl := newFakeAIDeviceController()
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:      serial,
		WorkspaceID: protocol.DefaultWorkspaceID,
		Platform:    protocol.PlatformAndroid,
		Brand:       "Google",
		Model:       "Pixel 8 Pro",
		Width:       1080,
		Height:      2400,
		State:       protocol.DeviceStateIdle,
	}
	ctrl.trees[serial] = buildDemoLoginTree(serial)

	var (
		reqMu             sync.Mutex
		sawAuthHeader     string
		sawVisionModel    bool
		sawImageDataURI   bool
		healConfidenceVal = 0.94
	)

	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var combined strings.Builder
		for _, m := range payload.Messages {
			combined.Write(m.Content)
		}
		promptBlob := combined.String()

		reqMu.Lock()
		sawAuthHeader = r.Header.Get("Authorization")
		if payload.Model == "gpt-4o-vision" {
			sawVisionModel = true
		}
		if strings.Contains(promptBlob, "data:image/png;base64,") {
			sawImageDataURI = true
		}
		conf := healConfidenceVal
		reqMu.Unlock()

		var replyContent string
		switch {
		case strings.Contains(promptBlob, "自然语言测试意图"):
			// Wrap in ```json ... ``` markdown fence to verify ExtractJSON fence stripping!
			replyContent = "```json\n" + `{
  "name": "LLM 生成商城登录流",
  "description": "由 Mock DeepSeek/OpenAI 网关生成",
  "steps": [
    {"name": "输入账号", "type": "inputText", "strategy": "id", "selector": "com.shop.app:id/et_username", "text": "qa_lead"},
    {"name": "点击登录", "type": "tap", "strategy": "id", "selector": "com.shop.app:id/submit_signin"}
  ]
}` + "\n```"

		case strings.Contains(promptBlob, "视觉与语义定位自愈引擎"):
			// Candidate index 2 in buildDemoLoginTree is `com.shop.app:id/submit_signin` ("立即登录")
			replyContent = fmt.Sprintf("```json\n{\"candidateIndex\": 2, \"confidence\": %.2f, \"reason\": \"多模态视觉与控件语义确认 #submit_signin 即新版登录按钮\"}\n```", conf)

		case strings.Contains(promptBlob, "自动化测试报告诊断专家"):
			replyContent = `{"summary": "LLM 诊断：第 1 步支付按钮因弹窗遮挡定位超时", "rootCause": "升级引导弹窗拦截了底层结算按钮曝光", "recommendations": ["在进入结算页前增加弹窗关闭或自愈策略"]}`

		case strings.Contains(promptBlob, "真机云控排障专家"):
			replyContent = `{"summary": "LLM 诊断：CheckoutActivity 空指针崩溃", "rootCause": "onPayClick 第 88 行订单对象未初始化", "severity": "critical", "category": "APP_CRASH", "recommendations": ["在 CheckoutActivity.kt:88 增加 order != null 判空"]}`

		default:
			replyContent = `{"ok": true}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"role":    "assistant",
						"content": replyContent,
					},
				},
			},
		})
	}))
	defer mockLLM.Close()

	svc := NewService(ServiceConfig{
		Store:      st,
		Controller: ctrl,
		Client:     NewClient(mockLLM.Client()),
	})

	if _, err := svc.UpdateConfig(ctx, protocol.DefaultWorkspaceID, protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderCustom,
		BaseURL:           mockLLM.URL + "/v1",
		Model:             "deepseek-chat",
		VisionModel:       "gpt-4o-vision",
		APIKey:            "sk-live-mock-key-5678",
		EnableSelfHealing: true,
	}); err != nil {
		t.Fatalf("UpdateConfig(mockLLM): %v", err)
	}

	// 1) LLM Case Generation with live UI tree
	genResp, err := svc.GenerateTestCase(ctx, protocol.DefaultWorkspaceID, protocol.AIGenerateCaseRequest{
		Serial: serial,
		Prompt: "输入账号 qa_lead 并点击登录",
	})
	if err != nil {
		t.Fatalf("GenerateTestCase(LLM): %v", err)
	}
	if genResp.EngineUsed != protocol.AIEngineLLM || len(genResp.TestCase.Steps) != 2 {
		t.Fatalf("unexpected LLM generated case: %+v", genResp)
	}
	if genResp.TestCase.Steps[1].Target == nil || genResp.TestCase.Steps[1].Target.ResourceIDTail != "submit_signin" {
		t.Fatalf("expected live UINode SemanticTarget hydrated onto LLM step, got %+v", genResp.TestCase.Steps[1])
	}

	// 2) Multimodal Vision LLM Self-Healing during Runner playback -> produces "HEALED" step status!
	tc := protocol.TestCase{
		ID:          "tc_llm_vision_heal",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "多模态视觉自愈验证",
		Steps: []protocol.TestStep{
			{
				ID:        "v1",
				Order:     1,
				Name:      "Tap Obsolete Auth Button",
				Type:      protocol.StepTap,
				Strategy:  protocol.LocatorID,
				Selector:  "com.shop.app:id/obsolete_ totally_renamed_widget_xyz",
				TimeoutMs: 50,
			},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatal(err)
	}

	runner := automation.NewRunner(automation.RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		Healer:       svc,
		PollInterval: 15 * time.Millisecond,
	})
	defer runner.Close()

	runs, err := runner.StartRun(ctx, tc.ID, []string{serial})
	if err != nil {
		t.Fatal(err)
	}
	doneRun := waitForTestRunDone(t, st, runs[0].ID)
	if doneRun.Status != protocol.TestRunStatusPassed || doneRun.HealedSteps != 1 {
		t.Fatalf("expected PASSED with 1 LLM HEALED step, got %+v", doneRun)
	}
	if doneRun.Steps[0].Status != protocol.StepStatusHealed || !strings.Contains(doneRun.Steps[0].HealingReason, "[llm 94%]") {
		t.Fatalf("expected [llm 94%%] healing reason, got %+v", doneRun.Steps[0])
	}

	reqMu.Lock()
	gotAuth := sawAuthHeader
	gotVision := sawVisionModel
	gotImg := sawImageDataURI
	healConfidenceVal = 0.45 // Now drop confidence below 0.70 threshold
	reqMu.Unlock()

	if gotAuth != "Bearer sk-live-mock-key-5678" || !gotVision || !gotImg {
		t.Fatalf("expected Bearer header, VisionModel=gpt-4o-vision, and data:image/png;base64 payload; got auth=%q vision=%v img=%v", gotAuth, gotVision, gotImg)
	}

	// Verify low confidence (< 0.70) from LLM is strictly rejected without blind clicking!
	lowConfNode, _, lowConfErr := svc.HealLocator(ctx, tc.Steps[0], ctrl.trees[serial], ctrl.screenshotB)
	if lowConfErr == nil || lowConfNode != nil {
		t.Fatalf("expected low confidence (<0.70) LLM reply to reject healing, got node=%+v err=%v", lowConfNode, lowConfErr)
	}

	// 3) LLM TestRun Analysis persisting AISummary
	runAnalysis, err := svc.AnalyzeTestRun(ctx, protocol.DefaultWorkspaceID, doneRun.ID)
	if err != nil {
		t.Fatalf("AnalyzeTestRun(LLM): %v", err)
	}
	if runAnalysis.EngineUsed != protocol.AIEngineLLM || !strings.Contains(runAnalysis.Summary, "LLM 诊断") {
		t.Fatalf("unexpected LLM run analysis: %+v", runAnalysis)
	}
	persistedRun, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, doneRun.ID)
	if err != nil || !strings.Contains(persistedRun.AISummary, "LLM 诊断") {
		t.Fatalf("expected LLM AISummary persisted on TestRun, got %+v err=%v", persistedRun, err)
	}

	// 4) LLM Logcat Crash Diagnosis
	logDiag, err := svc.DiagnoseLogs(ctx, protocol.DefaultWorkspaceID, protocol.AILogDiagnosisRequest{
		Source:      protocol.AILogSourceLogcat,
		DeviceModel: "Pixel 8 Pro",
		Logs:        "E/AndroidRuntime: FATAL EXCEPTION: main\njava.lang.NullPointerException at CheckoutActivity.kt:88",
	})
	if err != nil {
		t.Fatalf("DiagnoseLogs(LLM): %v", err)
	}
	if logDiag.EngineUsed != protocol.AIEngineLLM || logDiag.Severity != protocol.AISeverityCritical || logDiag.Category != "APP_CRASH" {
		t.Fatalf("unexpected LLM log diagnosis: %+v", logDiag)
	}
}

type tenantRecordingCreditMeter struct {
	mu    sync.Mutex
	calls []string
}

func (m *tenantRecordingCreditMeter) ConsumeAICredit(_ context.Context, workspaceID, feature string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, workspaceID+":"+feature)
	return nil
}

func TestAnalyzeRunningRejectAndMultiTenantHealerBilling(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ai_polish.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctrl := newFakeAIDeviceController()
	meter := &tenantRecordingCreditMeter{}
	svc := NewService(ServiceConfig{
		Store:       st,
		Controller:  ctrl,
		CreditMeter: meter,
	})

	// 1. AnalyzeTestRun rejects RUNNING test runs with ErrRunStillRunning without consuming AI credits.
	runningRun := protocol.TestRun{
		ID:           "run_still_active",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		ProjectID:    protocol.DefaultProjectID,
		CaseID:       "tc_1",
		CaseName:     "执行中用例",
		DeviceSerial: "SER_1",
		DeviceModel:  "Pixel 8",
		Status:       protocol.TestRunStatusRunning,
		TotalSteps:   2,
		StartedAt:    time.Now().UnixMilli(),
	}
	if err := st.CreateTestRun(ctx, runningRun); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AnalyzeTestRun(ctx, protocol.DefaultWorkspaceID, runningRun.ID); !errors.Is(err, ErrRunStillRunning) {
		t.Fatalf("expected ErrRunStillRunning, got %v", err)
	}
	if len(meter.calls) != 0 {
		t.Fatalf("expected 0 credits consumed when run is still RUNNING, got %v", meter.calls)
	}

	// 2. StartRunInWorkspace injects WorkspaceID into background Principal even when caller ctx Principal had another WorkspaceID.
	tenantWS := "ws_tenant_alpha"
	serial := "TENANT_DEV_1"
	ctrl.devices[serial] = protocol.DeviceSnapshot{
		Serial:      serial,
		WorkspaceID: tenantWS,
		Brand:       "Google",
		Model:       "Pixel 9",
		Width:       1080,
		Height:      2400,
		State:       protocol.DeviceStateIdle,
	}
	ctrl.trees[serial] = buildDemoLoginTree(serial)

	tc := protocol.TestCase{
		ID:          "tc_tenant_heal",
		WorkspaceID: tenantWS,
		ProjectID:   protocol.DefaultProjectID,
		Name:        "多租户自愈计费校验",
		Platform:    protocol.PlatformAndroid,
		Steps: []protocol.TestStep{
			{
				ID:        "s1",
				Order:     1,
				Name:      "输入用户名自愈",
				Type:      protocol.StepTap,
				Strategy:  protocol.LocatorID,
				Selector:  "com.shop.app:id/et_username_legacy_broken",
				TimeoutMs: 50,
				Target: &protocol.SemanticTarget{
					ContentDesc: "用户名输入框",
					ResourceID:  "com.shop.app:id/et_username_legacy_broken",
				},
			},
		},
	}
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatal(err)
	}

	runner := automation.NewRunner(automation.RunnerConfig{
		Store:        st,
		Controller:   ctrl,
		Healer:       svc,
		PollInterval: 15 * time.Millisecond,
	})
	defer runner.Close()

	callerCtx := auth.ContextWithPrincipal(ctx, auth.Principal{
		UserID:      "u_admin",
		Username:    "admin",
		Role:        "super_admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	runs, err := runner.StartRunInWorkspace(callerCtx, tenantWS, tc.ID, []string{serial})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var done protocol.TestRun
	for time.Now().Before(deadline) {
		r, rErr := st.GetTestRun(ctx, tenantWS, runs[0].ID)
		if rErr == nil && r.Status != protocol.TestRunStatusRunning {
			done = r
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if done.Status != protocol.TestRunStatusPassed || done.HealedSteps != 1 {
		t.Fatalf("expected multi-tenant healed run PASSED, got %+v", done)
	}

	meter.mu.Lock()
	gotCalls := append([]string(nil), meter.calls...)
	meter.mu.Unlock()
	if len(gotCalls) != 1 || gotCalls[0] != tenantWS+":self_heal" {
		t.Fatalf("expected self_heal credit billed against %s, got %v", tenantWS, gotCalls)
	}
}

func waitForTestRunDone(t *testing.T, st store.Store, runID string) protocol.TestRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, err := st.GetTestRun(context.Background(), protocol.DefaultWorkspaceID, runID)
		if err == nil && r.Status != protocol.TestRunStatusRunning {
			return r
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for TestRun %s", runID)
	return protocol.TestRun{}
}
