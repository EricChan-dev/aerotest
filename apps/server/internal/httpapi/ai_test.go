package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestPhase3_AI_ModeServerAdminGuard_And_ModeLocalOpenConfig(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// --- Part 1: ModeServer enforces Admin-only on PUT /api/v1/ai/config and never echoes raw APIKey ---
	tmpServer := t.TempDir()
	stSrv, err := store.OpenSQLite(filepath.Join(tmpServer, "ai-modeserver.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stSrv.Close()

	authSrv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         stSrv,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := authSrv.IssueToken(auth.Principal{
		UserID:      "usr_admin",
		Username:    "admin",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	qaTok, err := authSrv.IssueToken(auth.Principal{
		UserID:      "usr_qa",
		Username:    "qa_user",
		Role:        "qa_engineer",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	hSrv, _ := hub.NewHub(ctx, hub.Config{Store: stSrv})
	rSrv := relay.NewManager(relay.ManagerConfig{})
	defer rSrv.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.3.0",
		Auth:    authSrv,
		Hub:     hSrv,
		Relay:   rSrv,
		Store:   stSrv,
		HomeDir: tmpServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer apiSrv.Close()

	tsSrv := httptest.NewServer(apiSrv)
	defer tsSrv.Close()

	sendReq := func(ts *httptest.Server, tok, method, path string, body any) (int, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, raw
	}

	// Non-admin PUT /api/v1/ai/config in ModeServer -> 403 Forbidden
	code, _ := sendReq(tsSrv, qaTok, http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider":          "deepseek",
		"apiKey":            "sk-qa-forbidden-0000",
		"enableSelfHealing": true,
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-admin PUT /api/v1/ai/config in ModeServer, got %d", code)
	}

	// Admin PUT /api/v1/ai/config -> 200 OK, raw API key never echoed!
	const secretAPIKey = "sk-topsecret-never-echo-9999"
	code, putRaw := sendReq(tsSrv, adminTok, http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider":          "deepseek",
		"model":             "deepseek-chat",
		"apiKey":            secretAPIKey,
		"enableSelfHealing": true,
	})
	if code != http.StatusOK {
		t.Fatalf("admin PUT /api/v1/ai/config status=%d body=%s", code, string(putRaw))
	}
	if strings.Contains(string(putRaw), secretAPIKey) || strings.Contains(string(putRaw), "never-echo") {
		t.Fatalf("SECURITY LEAK: raw API key echoed in PUT /api/v1/ai/config response: %s", string(putRaw))
	}

	// QA Engineer GET /api/v1/ai/config -> 200 OK with masked key
	code, getRaw := sendReq(tsSrv, qaTok, http.MethodGet, "/api/v1/ai/config", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/ai/config status=%d body=%s", code, string(getRaw))
	}
	if strings.Contains(string(getRaw), secretAPIKey) {
		t.Fatalf("SECURITY LEAK: raw API key echoed in GET /api/v1/ai/config response: %s", string(getRaw))
	}
	var gotCfg protocol.AIConfig
	_ = json.Unmarshal(getRaw, &gotCfg)
	if !gotCfg.HasAPIKey || gotCfg.APIKeyMasked != "sk-****9999" || gotCfg.Provider != protocol.AIProviderDeepSeek {
		t.Fatalf("unexpected GET /api/v1/ai/config payload: %+v", gotCfg)
	}

	// SSRF link-local 169.254.0.0/16 baseUrl -> 400 Bad Request
	ssrfCode, _ := sendReq(tsSrv, adminTok, http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider": "custom",
		"baseUrl":  "http://169.254.169.254/v1",
		"model":    "local",
	})
	if ssrfCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on link-local SSRF baseUrl, got %d", ssrfCode)
	}

	// --- Part 2: ModeLocal allows non-admin / local user on PUT /api/v1/ai/config ---
	tmpLocal := t.TempDir()
	stLoc, err := store.OpenSQLite(filepath.Join(tmpLocal, "ai-modelocal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stLoc.Close()

	authLoc, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: stLoc,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	memberTok, _ := authLoc.IssueToken(auth.Principal{
		UserID:      "usr_member",
		Username:    "member",
		Role:        "member",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	hLoc, _ := hub.NewHub(ctx, hub.Config{Store: stLoc})
	rLoc := relay.NewManager(relay.ManagerConfig{})
	defer rLoc.Close()

	apiLoc, err := httpapi.NewServer(httpapi.Config{
		Version: "0.3.0",
		Auth:    authLoc,
		Hub:     hLoc,
		Relay:   rLoc,
		Store:   stLoc,
		HomeDir: tmpLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer apiLoc.Close()

	tsLoc := httptest.NewServer(apiLoc)
	defer tsLoc.Close()

	locCode, locBody := sendReq(tsLoc, memberTok, http.MethodPut, "/api/v1/ai/config", map[string]any{
		"provider":          "qwen",
		"apiKey":            "sk-local-user-4321",
		"enableSelfHealing": true,
	})
	if locCode != http.StatusOK || strings.Contains(string(locBody), "sk-local-user-4321") {
		t.Fatalf("ModeLocal PUT /api/v1/ai/config expected 200 masked, got %d body=%s", locCode, string(locBody))
	}
}

func TestPhase3_AI_E2E_GenerateCase_AutoRunnerSelfHeal_AnalyzeRun_And_DiagnoseLogs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpHome := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpHome, "ai-e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store: st,
		Mode:  auth.ModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	srv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.3.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   rMgr,
		Store:   st,
		HomeDir: tmpHome,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	if !srv.Runner().HasHealer() {
		t.Fatal("expected httpapi.NewServer to wire Runner().SetHealer(aiSvc) automatically")
	}

	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Boot embedded Agent with live UI tree containing renamed `#submit_signin` ("立即登录")
	const serial = "AI_Device_576"
	fakeADB := newPhase2FakeADB(buildTinyJPEG(t, 32, 32))
	fakeADB.devices[serial] = protocol.DeviceSnapshot{
		Serial:         serial,
		Platform:       protocol.PlatformAndroid,
		Brand:          "Qin",
		Model:          "Qin 2 Pro",
		AndroidVersion: "12",
		SDKInt:         31,
		Width:          576,
		Height:         1440,
		Battery:        92,
	}
	uiRoot := protocol.UINode{
		ClassName:   "android.widget.FrameLayout",
		PackageName: "com.demo.shop",
		Enabled:     true,
		Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
		Children: []protocol.UINode{
			{
				ClassName:   "android.widget.EditText",
				PackageName: "com.demo.shop",
				ResourceID:  "com.demo.shop:id/et_account",
				ContentDesc: "账号输入框",
				Clickable:   true,
				Focusable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 48, Top: 400, Right: 528, Bottom: 500},
			},
			{
				ClassName:   "android.widget.Button",
				PackageName: "com.demo.shop",
				ResourceID:  "com.demo.shop:id/submit_signin",
				Text:        "立即登录",
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 48, Top: 720, Right: 528, Bottom: 820},
			},
		},
	}
	agentcore.PopulateNodeLocators(&uiRoot)
	fakeADB.trees[serial] = protocol.UIHierarchyResult{
		Serial: serial,
		Width:  576,
		Height: 1440,
		Root:   uiRoot,
	}

	bridge := relay.NewLocalMemoryBridge(h, rMgr)
	defer bridge.Close()
	rt, err := agentcore.NewRuntime(agentcore.Config{
		Embedded: true,
		HomeDir:  tmpHome,
		Bridge:   bridge,
		ADB:      fakeADB,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rtCtx, rtCancel := context.WithCancel(ctx)
	defer rtCancel()
	go func() { _ = rt.Run(rtCtx) }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(h.ListDevices(protocol.DefaultWorkspaceID)) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	doJSON := func(method, path string, reqBody any, wantStatus int, out any) {
		t.Helper()
		var rdr io.Reader
		if reqBody != nil {
			b, _ := json.Marshal(reqBody)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		if reqBody != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s err: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s status=%d, want %d; body=%s", method, path, resp.StatusCode, wantStatus, string(raw))
		}
		if out != nil && len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("unmarshal %s %s: %v (raw=%s)", method, path, err, string(raw))
			}
		}
	}

	// 1. POST /api/v1/ai/generate-case (Offline heuristic_dom + live device UI tree!)
	var genResp protocol.AIGenerateCaseResponse
	doJSON(http.MethodPost, "/api/v1/ai/generate-case", protocol.AIGenerateCaseRequest{
		Name:   "AI 实时控件树生成登录用例",
		Serial: serial,
		Prompt: `启动 com.demo.shop，在账号输入框输入 "tester01"，点击立即登录按钮`,
	}, http.StatusOK, &genResp)

	if genResp.EngineUsed != protocol.AIEngineHeuristicDOM || len(genResp.TestCase.Steps) != 3 {
		t.Fatalf("unexpected POST /api/v1/ai/generate-case response: %+v", genResp)
	}
	if genResp.TestCase.Steps[1].Selector != "com.demo.shop:id/et_account" ||
		genResp.TestCase.Steps[2].Selector != "com.demo.shop:id/submit_signin" {
		t.Fatalf("expected live UI tree locators bound in generated steps, got %+v", genResp.TestCase.Steps)
	}

	// 2. Verify auto-wired Runner().SetHealer(aiSvc) heals broken `#btn_login` -> `#submit_signin` over HTTP playback!
	var legacyTC protocol.TestCase
	doJSON(http.MethodPost, "/api/v1/test-cases", map[string]any{
		"name": "旧版登录 ID 自愈验证",
		"steps": []map[string]any{
			{
				"order":     1,
				"name":      "点击旧版 #btn_login",
				"type":      "tap",
				"strategy":  "id",
				"selector":  "com.demo.shop:id/btn_login",
				"timeoutMs": 120,
			},
		},
	}, http.StatusCreated, &legacyTC)

	var runStart struct {
		Runs []protocol.TestRun `json:"runs"`
	}
	doJSON(http.MethodPost, "/api/v1/test-cases/"+legacyTC.ID+"/run", map[string]any{
		"serials": []string{serial},
	}, http.StatusCreated, &runStart)

	var finishedRun protocol.TestRun
	pollDeadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(pollDeadline) {
		doJSON(http.MethodGet, "/api/v1/test-runs/"+runStart.Runs[0].ID, nil, http.StatusOK, &finishedRun)
		if finishedRun.Status != protocol.TestRunStatusRunning {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finishedRun.Status != protocol.TestRunStatusPassed || finishedRun.HealedSteps != 1 {
		t.Fatalf("expected auto-wired AI healer to heal run to PASSED (HealedSteps=1), got %+v", finishedRun)
	}
	if finishedRun.Steps[0].Status != protocol.StepStatusHealed {
		t.Fatalf("expected step status HEALED, got %+v", finishedRun.Steps[0])
	}

	// 3. POST /api/v1/test-runs/{id}/ai-analyze -> persists aiSummary on TestRun!
	var analysisResp protocol.AIRunAnalysisResponse
	doJSON(http.MethodPost, "/api/v1/test-runs/"+finishedRun.ID+"/ai-analyze", nil, http.StatusOK, &analysisResp)
	if analysisResp.RunID != finishedRun.ID || analysisResp.Summary == "" || len(analysisResp.Recommendations) == 0 {
		t.Fatalf("unexpected POST /api/v1/test-runs/%s/ai-analyze response: %+v", finishedRun.ID, analysisResp)
	}
	var updatedRun protocol.TestRun
	doJSON(http.MethodGet, "/api/v1/test-runs/"+finishedRun.ID, nil, http.StatusOK, &updatedRun)
	if !strings.Contains(updatedRun.AISummary, analysisResp.Summary) {
		t.Fatalf("expected persisted aiSummary on GET /api/v1/test-runs/%s, got %q", finishedRun.ID, updatedRun.AISummary)
	}
	doJSON(http.MethodPost, "/api/v1/test-runs/run_does_not_exist/ai-analyze", nil, http.StatusNotFound, nil)

	// 4. POST /api/v1/ai/diagnose-logs (both heuristic_rules and configured mock LLM gateway)
	var logDiag protocol.AILogDiagnosisResponse
	doJSON(http.MethodPost, "/api/v1/ai/diagnose-logs", protocol.AILogDiagnosisRequest{
		Source:      protocol.AILogSourceLogcat,
		DeviceModel: "Qin 2 Pro",
		Logs:        "E/AndroidRuntime(9911): FATAL EXCEPTION: main\njava.lang.IllegalStateException: Fragment not attached to activity\n\tat com.demo.shop.HomeFragment.refresh(HomeFragment.kt:42)",
	}, http.StatusOK, &logDiag)
	if logDiag.EngineUsed != protocol.AIEngineHeuristicRules || logDiag.Severity != protocol.AISeverityCritical || logDiag.Category != "APP_CRASH" {
		t.Fatalf("unexpected heuristic POST /api/v1/ai/diagnose-logs: %+v", logDiag)
	}

	// Empty logs -> 400 Bad Request
	doJSON(http.MethodPost, "/api/v1/ai/diagnose-logs", protocol.AILogDiagnosisRequest{
		Source: "logcat",
		Logs:   "   ",
	}, http.StatusBadRequest, nil)

	// Switch workspace AI config to Mock OpenAI Gateway via PUT /api/v1/ai/config and verify EngineUsed == "llm"
	mockGateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"role":    "assistant",
						"content": `{"summary":"网关大模型诊断：ANR 主线程死锁","rootCause":"主线程等待数据库写锁超时","severity":"critical","category":"ANR_FREEZE","recommendations":["拆分 SQLite 长事务至 IO 线程"]}`,
					},
				},
			},
		})
	}))
	defer mockGateway.Close()

	doJSON(http.MethodPut, "/api/v1/ai/config", protocol.AIConfigUpdateRequest{
		Provider:          protocol.AIProviderCustom,
		BaseURL:           mockGateway.URL + "/v1",
		Model:             "qwen2.5-72b-instruct",
		EnableSelfHealing: true,
	}, http.StatusOK, nil)

	var llmDiag protocol.AILogDiagnosisResponse
	doJSON(http.MethodPost, "/api/v1/ai/diagnose-logs", protocol.AILogDiagnosisRequest{
		Source: "logcat",
		Logs:   "ANR in com.demo.shop (Reason: Input dispatching timed out)",
	}, http.StatusOK, &llmDiag)
	if llmDiag.EngineUsed != protocol.AIEngineLLM || llmDiag.Category != "ANR_FREEZE" {
		t.Fatalf("expected EngineUsed=='llm' after configuring custom gateway, got %+v", llmDiag)
	}
}
