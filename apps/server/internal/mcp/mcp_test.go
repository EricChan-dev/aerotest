package mcp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func makeLargeScreenshotPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 18, G: 95, B: 190, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func sampleBankingUIHierarchy(serial string) protocol.UIHierarchyResult {
	root := protocol.UINode{
		ID:          "0",
		ClassName:   "hierarchy",
		PackageName: "com.aerotest.bank",
		Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			{
				// Empty outer FrameLayout wrapper container -> must be pruned in compact mode!
				ID:          "0.0",
				ClassName:   "android.widget.FrameLayout",
				PackageName: "com.aerotest.bank",
				Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
				Children: []protocol.UINode{
					{
						// Empty inner LinearLayout wrapper container -> must be pruned in compact mode!
						ID:          "0.0.0",
						ClassName:   "android.widget.LinearLayout",
						PackageName: "com.aerotest.bank",
						Bounds:      protocol.UIBounds{Left: 0, Top: 100, Right: 1080, Bottom: 1800},
						Children: []protocol.UINode{
							{
								ID:          "0.0.0.0",
								ClassName:   "android.widget.EditText",
								PackageName: "com.aerotest.bank",
								ResourceID:  "com.aerotest.bank:id/et_phone",
								Text:        "请输入手机号",
								Clickable:   true,
								Focusable:   true,
								Enabled:     true,
								Bounds:      protocol.UIBounds{Left: 80, Top: 400, Right: 1000, Bottom: 540},
							},
							{
								ID:          "0.0.0.1",
								ClassName:   "android.widget.Button",
								PackageName: "com.aerotest.bank",
								ResourceID:  "com.aerotest.bank:id/btn_login",
								Text:        "立即登录",
								ContentDesc: "登录按钮",
								Clickable:   true,
								Enabled:     true,
								Bounds:      protocol.UIBounds{Left: 80, Top: 700, Right: 1000, Bottom: 840},
							},
						},
					},
				},
			},
		},
	}
	agentcore.PopulateNodeLocators(&root)
	return protocol.UIHierarchyResult{
		Serial:      serial,
		WindowTitle: "com.aerotest.bank/.LoginActivity",
		Width:       1080,
		Height:      2400,
		DumpSource:  protocol.UIDumpSourceUIAutomator,
		CapturedAt:  time.Now().UnixMilli(),
		Root:        root,
	}
}

func TestAeroTestMCPServer_EndToEndFlowAll15ToolsRBACAndStdioProxy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp-e2e.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	qaTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_qa_mcp",
		Username:    "qa_agent",
		Role:        string(protocol.RoleQAEngineer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	viewerTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_viewer_mcp",
		Username:    "readonly_viewer",
		Role:        string(protocol.RoleViewer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer h.Close()

	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   relayMgr,
		Store:   st,
		HomeDir: tmpDir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	const serial = "BANK-PIXEL-01"
	shotPNG := makeLargeScreenshotPNG(t, 1440, 3200)
	shotB64 := base64.StdEncoding.EncodeToString(shotPNG)
	uiTree := sampleBankingUIHierarchy(serial)

	var (
		actMu           sync.Mutex
		recordedActions []protocol.AutomationActionPayload
		launchedPkgs    []string
		installedPaths  []string
		pushedPayloads  []protocol.FilePushPayload
	)

	agentSender := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		switch env.Type {
		case protocol.CtrlUIDump:
			return protocol.NewControlAckData(uiTree)

		case protocol.CtrlLogcatDump:
			return protocol.NewControlAckData(protocol.LogcatDumpResult{
				Lines: []string{
					"12-11 12:00:01.100  2000  2000 I MainActivity: page opened",
					"12-11 12:00:02.250  2000  2000 E AndroidRuntime: FATAL EXCEPTION: main",
					"12-11 12:00:02.251  2000  2000 E AndroidRuntime: java.lang.IllegalStateException: OTP required",
					"12-11 12:00:03.000  2000  2000 D NetworkPool: heartbeat ok",
				},
			})

		case protocol.CtrlAppInstall:
			pl, dErr := protocol.DecodeControlPayload[protocol.AppInstallPayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			actMu.Lock()
			installedPaths = append(installedPaths, pl.LocalPath)
			actMu.Unlock()
			return protocol.ControlAckPayload{OK: true}, nil

		case protocol.CtrlAppLaunch:
			pl, dErr := protocol.DecodeControlPayload[protocol.AppPackagePayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			actMu.Lock()
			launchedPkgs = append(launchedPkgs, pl.PackageName)
			actMu.Unlock()
			return protocol.ControlAckPayload{OK: true}, nil

		case protocol.CtrlFilePush:
			pl, dErr := protocol.DecodeControlPayload[protocol.FilePushPayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			actMu.Lock()
			pushedPayloads = append(pushedPayloads, pl)
			actMu.Unlock()
			return protocol.NewControlAckData(protocol.FilePushResult{
				RemotePath: pl.TargetDir + "/" + pl.FileName,
				SizeBytes:  18,
			})

		case protocol.CtrlAutomationAction:
			pl, dErr := protocol.DecodeControlPayload[protocol.AutomationActionPayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			if pl.Action == protocol.AutomationActionScreenshot {
				return protocol.NewControlAckData(protocol.AutomationActionResult{
					ScreenshotBase64: shotB64,
				})
			}
			actMu.Lock()
			recordedActions = append(recordedActions, pl)
			actMu.Unlock()
			return protocol.ControlAckPayload{OK: true}, nil

		default:
			return protocol.ControlAckPayload{OK: true}, nil
		}
	}

	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID:          "agent-mcp-1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "MCP Test Agent",
		Embedded:    true,
	}, []protocol.DeviceSnapshot{
		{
			Serial:       serial,
			WorkspaceID:  protocol.DefaultWorkspaceID,
			Platform:     protocol.PlatformAndroid,
			Brand:        "google",
			Model:        "Pixel 9 Pro",
			OSVersion:    "Android 15",
			Width:        1080,
			Height:       2400,
			Battery:      100,
			BatteryTempC: 42.6,
			FlagSecure:   true,
		},
	}, agentSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	postMCP := func(token string, rpcPayload map[string]any) (int, mcp.RPCResponse) {
		t.Helper()
		raw, _ := json.Marshal(rpcPayload)
		req, rErr := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/mcp", bytes.NewReader(raw))
		if rErr != nil {
			t.Fatal(rErr)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		respBytes, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		var rpcResp mcp.RPCResponse
		if len(bytes.TrimSpace(respBytes)) > 0 {
			if uErr := json.Unmarshal(respBytes, &rpcResp); uErr != nil {
				t.Fatalf("unmarshal JSON-RPC response (%s): %v", string(respBytes), uErr)
			}
		}
		return resp.StatusCode, rpcResp
	}

	callTool := func(token, name string, args map[string]any) (int, mcp.ToolCallResult, *mcp.RPCError) {
		t.Helper()
		status, rpcResp := postMCP(token, map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
		if rpcResp.Error != nil {
			return status, mcp.ToolCallResult{}, rpcResp.Error
		}
		resBytes, _ := json.Marshal(rpcResp.Result)
		var toolRes mcp.ToolCallResult
		if err := json.Unmarshal(resBytes, &toolRes); err != nil {
			t.Fatalf("unmarshal ToolCallResult for %s: %v", name, err)
		}
		return status, toolRes, nil
	}

	// 1. initialize (2025-03-26) + notifications/initialized (202 Accepted) + ping + tools/list (15 tools!)
	statusInit, initResp := postMCP(qaTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      "init-1",
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"clientInfo":      map[string]any{"name": "claude-code", "version": "1.0.0"},
		},
	})
	if statusInit != http.StatusOK || initResp.Error != nil {
		t.Fatalf("initialize failed: status=%d resp=%+v", statusInit, initResp)
	}
	initMap, _ := initResp.Result.(map[string]any)
	if initMap["protocolVersion"] != "2025-03-26" {
		t.Fatalf("expected negotiated protocolVersion 2025-03-26, got %v", initMap["protocolVersion"])
	}

	statusNotif, _ := postMCP(qaTok, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	if statusNotif != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for notifications/initialized, got %d", statusNotif)
	}

	statusList, listResp := postMCP(viewerTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	if statusList != http.StatusOK || listResp.Error != nil {
		t.Fatalf("tools/list failed: status=%d resp=%+v", statusList, listResp)
	}
	listRaw, _ := json.Marshal(listResp.Result)
	var parsedTools struct {
		Tools []mcp.ToolDefinition `json:"tools"`
	}
	if err := json.Unmarshal(listRaw, &parsedTools); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(parsedTools.Tools) != 15 {
		t.Fatalf("expected exactly 15 standard MCP tools, got %d", len(parsedTools.Tools))
	}

	// 2. list_devices (allowed for viewer!) -> verifies healthAlert="high_temp" and flagSecure=true
	_, devListRes, rpcErr := callTool(viewerTok, "list_devices", map[string]any{"platform": "android"})
	if rpcErr != nil || devListRes.IsError {
		t.Fatalf("list_devices failed: rpcErr=%+v res=%+v", rpcErr, devListRes)
	}
	if !strings.Contains(devListRes.Content[0].Text, `"healthAlert": "high_temp"`) ||
		!strings.Contains(devListRes.Content[0].Text, `"flagSecure": true`) {
		t.Fatalf("list_devices missing healthAlert or flagSecure: %s", devListRes.Content[0].Text)
	}

	// 3. RBAC check: viewer calling mutating tool `tap` must receive HTTP 403 Forbidden + JSON-RPC error!
	statusForbidden, _, forbiddenErr := callTool(viewerTok, "tap", map[string]any{
		"serial": serial,
		"text":   "立即登录",
	})
	if statusForbidden != http.StatusForbidden || forbiddenErr == nil {
		t.Fatalf("expected viewer tap to fail with HTTP 403 JSON-RPC error, got status=%d err=%+v", statusForbidden, forbiddenErr)
	}

	// 4. acquire_device_lease -> acquires lease & resets MCP Action Trace
	_, leaseRes, rpcErr := callTool(qaTok, "acquire_device_lease", map[string]any{"serial": serial})
	if rpcErr != nil || leaseRes.IsError {
		t.Fatalf("acquire_device_lease failed: err=%+v res=%+v", rpcErr, leaseRes)
	}
	var leaseData struct {
		SessionID string `json:"sessionId"`
		LeaseID   string `json:"leaseId"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	}
	_ = json.Unmarshal([]byte(leaseRes.Content[0].Text), &leaseData)
	if leaseData.SessionID == "" || leaseData.Width != 1080 || leaseData.Height != 2400 {
		t.Fatalf("unexpected acquire_device_lease response: %+v", leaseData)
	}

	// 5. capture_screenshot -> returns resized <=1080px JPEG image block + resolution & FLAG_SECURE summary text
	_, shotRes, rpcErr := callTool(qaTok, "capture_screenshot", map[string]any{"serial": serial})
	if rpcErr != nil || shotRes.IsError || len(shotRes.Content) != 2 {
		t.Fatalf("capture_screenshot failed: err=%+v res=%+v", rpcErr, shotRes)
	}
	if shotRes.Content[0].Type != "image" || shotRes.Content[0].MIMEType != "image/jpeg" {
		t.Fatalf("expected first content block to be image/jpeg, got %+v", shotRes.Content[0])
	}
	decodedShot, err := base64.StdEncoding.DecodeString(shotRes.Content[0].Data)
	if err != nil {
		t.Fatalf("decode screenshot base64: %v", err)
	}
	shotCfg, err := jpeg.DecodeConfig(bytes.NewReader(decodedShot))
	if err != nil || shotCfg.Height != 1080 {
		t.Fatalf("expected 1440x3200 screenshot resized to max height 1080 JPEG, got %dx%d err=%v", shotCfg.Width, shotCfg.Height, err)
	}
	if !strings.Contains(shotRes.Content[1].Text, "1080x2400") || !strings.Contains(shotRes.Content[1].Text, "FLAG_SECURE") {
		t.Fatalf("unexpected screenshot summary text: %s", shotRes.Content[1].Text)
	}

	// 6. dump_ui_hierarchy (compact=true) -> prunes FrameLayout & LinearLayout wrappers down to 2 semantic nodes!
	_, hierRes, rpcErr := callTool(qaTok, "dump_ui_hierarchy", map[string]any{"serial": serial})
	if rpcErr != nil || hierRes.IsError {
		t.Fatalf("dump_ui_hierarchy failed: err=%+v res=%+v", rpcErr, hierRes)
	}
	var compactTree mcp.CompactUIHierarchy
	if err := json.Unmarshal([]byte(hierRes.Content[0].Text), &compactTree); err != nil {
		t.Fatalf("decode CompactUIHierarchy: %v", err)
	}
	if compactTree.ReturnedNodes != 2 || len(compactTree.Nodes) != 2 {
		t.Fatalf("expected empty FrameLayout/LinearLayout pruned leaving 2 top-level compact nodes, got %+v", compactTree)
	}
	if compactTree.Nodes[1].Center != [2]int{540, 770} || !compactTree.Nodes[1].Clickable {
		t.Fatalf("unexpected compact button node bounds/center: %+v", compactTree.Nodes[1])
	}

	// 7. read_device_logs (errorsOnly=true) -> filters down to the 2 FATAL/Exception lines
	_, logRes, rpcErr := callTool(qaTok, "read_device_logs", map[string]any{
		"serial":     serial,
		"errorsOnly": true,
	})
	if rpcErr != nil || logRes.IsError {
		t.Fatalf("read_device_logs failed: err=%+v res=%+v", rpcErr, logRes)
	}
	if !strings.Contains(logRes.Content[0].Text, "FATAL EXCEPTION") || strings.Contains(logRes.Content[0].Text, "heartbeat ok") {
		t.Fatalf("expected errorsOnly filter to keep crash lines and exclude debug heartbeat: %s", logRes.Content[0].Text)
	}

	// 8. install_app + launch_app + push_file
	apkPath := filepath.Join(tmpDir, "bank-sit.apk")
	if err := os.WriteFile(apkPath, []byte("FAKE_APK_PAYLOAD"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, instRes, err := callTool(qaTok, "install_app", map[string]any{"serial": serial, "filePath": apkPath}); err != nil || instRes.IsError {
		t.Fatalf("install_app failed: err=%+v res=%+v", err, instRes)
	}
	if _, launchRes, err := callTool(qaTok, "launch_app", map[string]any{"serial": serial, "packageName": "com.aerotest.bank"}); err != nil || launchRes.IsError {
		t.Fatalf("launch_app failed: err=%+v res=%+v", err, launchRes)
	}
	qrPath := filepath.Join(tmpDir, "qrcode.png")
	if err := os.WriteFile(qrPath, []byte("FAKE_QR_IMAGE_DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, pushRes, err := callTool(qaTok, "push_file", map[string]any{"serial": serial, "filePath": qrPath}); err != nil || pushRes.IsError {
		t.Fatalf("push_file failed: err=%+v res=%+v", err, pushRes)
	}

	// 9. input_text (with resourceId pre-tap + Chinese text) + semantic tap (by text) + swipe + press_key
	if _, inRes, err := callTool(qaTok, "input_text", map[string]any{
		"serial":     serial,
		"resourceId": "com.aerotest.bank:id/et_phone",
		"text":       "测试账号13800138000",
	}); err != nil || inRes.IsError {
		t.Fatalf("input_text failed: err=%+v res=%+v", err, inRes)
	}
	if _, tapRes, err := callTool(qaTok, "tap", map[string]any{
		"serial": serial,
		"text":   "立即登录",
	}); err != nil || tapRes.IsError {
		t.Fatalf("semantic tap failed: err=%+v res=%+v", err, tapRes)
	}
	if _, swRes, err := callTool(qaTok, "swipe", map[string]any{
		"serial":     serial,
		"startX":     540,
		"startY":     1800,
		"endX":       540,
		"endY":       600,
		"durationMs": 280,
	}); err != nil || swRes.IsError {
		t.Fatalf("swipe failed: err=%+v res=%+v", err, swRes)
	}
	if _, keyRes, err := callTool(qaTok, "press_key", map[string]any{
		"serial": serial,
		"key":    "ENTER",
	}); err != nil || keyRes.IsError {
		t.Fatalf("press_key failed: err=%+v res=%+v", err, keyRes)
	}

	// 10. request_human_takeover -> sets HumanTakeoverReason on Hub device snapshot!
	_, tkRes, rpcErr := callTool(qaTok, "request_human_takeover", map[string]any{
		"serial": serial,
		"reason": "请人工输入手机收到的6位银行短信验证码",
	})
	if rpcErr != nil || tkRes.IsError {
		t.Fatalf("request_human_takeover failed: err=%+v res=%+v", rpcErr, tkRes)
	}
	devAfterTK, _ := h.GetDevice(protocol.DefaultWorkspaceID, serial)
	if devAfterTK.HumanTakeoverReason != "请人工输入手机收到的6位银行短信验证码" {
		t.Fatalf("expected Hub device HumanTakeoverReason set, got %+v", devAfterTK)
	}

	// 11. export_session_to_testcase -> persists recorded 5-step MCP Action Trace into Store!
	_, expRes, rpcErr := callTool(qaTok, "export_session_to_testcase", map[string]any{
		"serial":      serial,
		"name":        "银行登录主链路冒烟",
		"description": "由 Claude MCP 探索自动沉淀的标准回归用例",
	})
	if rpcErr != nil || expRes.IsError {
		t.Fatalf("export_session_to_testcase failed: err=%+v res=%+v", rpcErr, expRes)
	}
	var expData struct {
		CaseID    string `json:"caseId"`
		ProjectID string `json:"projectId"`
		StepCount int    `json:"stepCount"`
	}
	_ = json.Unmarshal([]byte(expRes.Content[0].Text), &expData)
	// Expected 5 recorded steps: launchApp -> inputText -> tap -> swipe -> keyEvent
	if expData.CaseID == "" || expData.ProjectID != protocol.DefaultProjectID || expData.StepCount != 5 {
		t.Fatalf("unexpected export_session_to_testcase output: %+v", expData)
	}

	savedTC, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, expData.CaseID)
	if err != nil {
		t.Fatalf("st.GetTestCase(%s): %v", expData.CaseID, err)
	}
	if savedTC.Name != "银行登录主链路冒烟" || len(savedTC.Steps) != 5 {
		t.Fatalf("unexpected persisted TestCase: %+v", savedTC)
	}
	if savedTC.Steps[0].Type != protocol.StepLaunchApp ||
		savedTC.Steps[1].Type != protocol.StepInputText ||
		savedTC.Steps[2].Type != protocol.StepTap ||
		savedTC.Steps[2].Selector != "立即登录" ||
		savedTC.Steps[3].Type != protocol.StepSwipe ||
		savedTC.Steps[4].Type != protocol.StepKeyEvent ||
		savedTC.Steps[4].KeyCode != 66 {
		t.Fatalf("unexpected persisted TestCase steps: %+v", savedTC.Steps)
	}

	// 12. release_device_lease -> releases lease AND clears HumanTakeoverReason
	if _, relRes, err := callTool(qaTok, "release_device_lease", map[string]any{"serial": serial}); err != nil || relRes.IsError {
		t.Fatalf("release_device_lease failed: err=%+v res=%+v", err, relRes)
	}
	devAfterRel, _ := h.GetDevice(protocol.DefaultWorkspaceID, serial)
	if devAfterRel.State != protocol.DeviceStateIdle || devAfterRel.HumanTakeoverReason != "" {
		t.Fatalf("expected device IDLE with cleared HumanTakeoverReason after release, got %+v", devAfterRel)
	}

	actMu.Lock()
	gotInstalled := len(installedPaths)
	gotLaunched := len(launchedPkgs)
	gotPushed := len(pushedPayloads)
	gotActions := len(recordedActions)
	actMu.Unlock()
	if gotInstalled != 1 || gotLaunched != 1 || gotPushed != 1 || gotActions != 5 {
		t.Fatalf("unexpected agent dispatch counts: install=%d launch=%d push=%d actions=%d (expected 5: focusTap+inputText+semanticTap+swipe+keyEvent)",
			gotInstalled, gotLaunched, gotPushed, gotActions)
	}

	// 13. Full `aerotest-server mcp` stdio proxy roundtrip!
	stdioCfg, err := mcp.ParseStdioFlags([]string{
		"--server", ts.URL,
		"--token", qaTok,
		"--workspace", protocol.DefaultWorkspaceID,
	}, io.Discard)
	if err != nil {
		t.Fatalf("ParseStdioFlags: %v", err)
	}

	stdinLines := strings.Join([]string{
		`{"jsonrpc":"2.0","id":101,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":102,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":103,"method":"tools/call","params":{"name":"list_devices","arguments":{}}}`,
	}, "\n") + "\n"

	var stdoutBuf, stderrBuf bytes.Buffer
	if err := mcp.RunStdioProxy(ctx, stdioCfg, strings.NewReader(stdinLines), &stdoutBuf, &stderrBuf); err != nil {
		t.Fatalf("RunStdioProxy error: %v (stderr=%s)", err, stderrBuf.String())
	}

	outLines := strings.Split(strings.TrimSpace(stdoutBuf.String()), "\n")
	// Notification `notifications/initialized` MUST NOT emit a stdout line -> exactly 3 response lines (101, 102, 103)!
	if len(outLines) != 3 {
		t.Fatalf("expected exactly 3 single-line JSON-RPC responses on stdout (notification suppressed), got %d:\n%s",
			len(outLines), stdoutBuf.String())
	}
	for idx, wantID := range []string{"101", "102", "103"} {
		var frame mcp.RPCResponse
		if err := json.Unmarshal([]byte(outLines[idx]), &frame); err != nil {
			t.Fatalf("stdout line %d is not valid single-line JSON-RPC: %v (%s)", idx, err, outLines[idx])
		}
		if frame.Error != nil || string(frame.ID) != wantID {
			t.Fatalf("stdout line %d unexpected response (want id=%s): %+v", idx, wantID, frame)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func craftMCPPNGBomb(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	writeChunk := func(chunkType string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		buf.Write(lenBuf[:])
		buf.WriteString(chunkType)
		buf.Write(data)
		crc := crc32.NewIEEE()
		_, _ = crc.Write([]byte(chunkType))
		_, _ = crc.Write(data)
		var crcBuf [4]byte
		binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
		buf.Write(crcBuf[:])
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8
	ihdr[9] = 6
	writeChunk("IHDR", ihdr[:])
	writeChunk("IEND", nil)
	return buf.Bytes()
}

func TestAeroTestMCPServer_SecurityLoopbackFileRestrictionAndRemoteStdioUpload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "aerotest.db")
	st, err := store.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	qaTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_qa_sec",
		Username:    "qa_sec",
		Role:        string(protocol.RoleQAEngineer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer h.Close()

	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   relayMgr,
		Store:   st,
		HomeDir: tmpDir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer apiSrv.Close()

	const serial = "SEC-PIXEL-01"
	var (
		mu             sync.Mutex
		installedFiles []string
		pushedFiles    []string
	)

	agentSender := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		switch env.Type {
		case protocol.CtrlAppInstall:
			pl, dErr := protocol.DecodeControlPayload[protocol.AppInstallPayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			raw, rErr := os.ReadFile(pl.LocalPath)
			if rErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: rErr.Error()}, nil
			}
			mu.Lock()
			installedFiles = append(installedFiles, fmt.Sprintf("%s:%s|%s", pl.FileName, string(raw), pl.LocalPath))
			mu.Unlock()
			return protocol.ControlAckPayload{OK: true}, nil

		case protocol.CtrlFilePush:
			pl, dErr := protocol.DecodeControlPayload[protocol.FilePushPayload](env)
			if dErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: dErr.Error()}, nil
			}
			raw, rErr := os.ReadFile(pl.LocalPath)
			if rErr != nil {
				return protocol.ControlAckPayload{OK: false, Error: rErr.Error()}, nil
			}
			mu.Lock()
			pushedFiles = append(pushedFiles, fmt.Sprintf("%s:%s|%s", pl.FileName, string(raw), pl.LocalPath))
			mu.Unlock()
			return protocol.NewControlAckData(protocol.FilePushResult{
				RemotePath: pl.TargetDir + "/" + pl.FileName,
				SizeBytes:  int64(len(raw)),
			})
		default:
			return protocol.ControlAckPayload{OK: true}, nil
		}
	}

	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID:          "agent-sec-1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Security Test Agent",
		Embedded:    true,
	}, []protocol.DeviceSnapshot{
		{
			Serial:      serial,
			WorkspaceID: protocol.DefaultWorkspaceID,
			Platform:    protocol.PlatformAndroid,
			Model:       "Pixel Security",
			Width:       1080,
			Height:      2400,
			Battery:     88,
		},
	}, agentSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	invokeCustomHTTP := func(remoteAddr, host string, extraHeaders map[string]string, toolName string, args map[string]any) mcp.ToolCallResult {
		t.Helper()
		rawBody, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      toolName,
				"arguments": args,
			},
		})
		req := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/v1/mcp", bytes.NewReader(rawBody))
		req.RemoteAddr = remoteAddr
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+qaTok)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		apiSrv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected HTTP 200 JSON-RPC response, got %d: %s", rec.Code, rec.Body.String())
		}
		var rpcResp mcp.RPCResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &rpcResp); err != nil || rpcResp.Error != nil {
			t.Fatalf("unexpected RPC error: err=%v resp=%+v", err, rpcResp)
		}
		resRaw, _ := json.Marshal(rpcResp.Result)
		var toolRes mcp.ToolCallResult
		if err := json.Unmarshal(resRaw, &toolRes); err != nil {
			t.Fatalf("decode ToolCallResult: %v", err)
		}
		return toolRes
	}

	legitAPK := filepath.Join(tmpDir, "legit.apk")
	if err := os.WriteFile(legitAPK, []byte("APK_BYTES_V1"), 0o644); err != nil {
		t.Fatal(err)
	}
	legitNote := filepath.Join(tmpDir, "note.txt")
	if err := os.WriteFile(legitNote, []byte("HELLO_NOTE"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Remote & reverse-proxied requests MUST NOT be able to use server-local filePath (nor probe existence!)
	remoteCases := []struct {
		desc       string
		remoteAddr string
		host       string
		headers    map[string]string
		pathArg    string
	}{
		{
			desc:       "non-loopback RemoteAddr",
			remoteAddr: "203.0.113.42:54321",
			host:       "127.0.0.1:8080",
			pathArg:    legitNote,
		},
		{
			desc:       "non-loopback Host header",
			remoteAddr: "127.0.0.1:54321",
			host:       "aerotest.corp.example.com",
			pathArg:    "/nonexistent/probe/path.txt",
		},
		{
			desc:       "X-Forwarded-For reverse proxy header",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:8080",
			headers:    map[string]string{"X-Forwarded-For": "203.0.113.99"},
			pathArg:    legitNote,
		},
		{
			desc:       "X-Real-IP reverse proxy header",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:8080",
			headers:    map[string]string{"X-Real-IP": "203.0.113.99"},
			pathArg:    legitNote,
		},
		{
			desc:       "non-loopback Origin header",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:8080",
			headers:    map[string]string{"Origin": "https://evil.example.com"},
			pathArg:    legitNote,
		},
	}
	for _, tc := range remoteCases {
		resPush := invokeCustomHTTP(tc.remoteAddr, tc.host, tc.headers, "push_file", map[string]any{
			"serial":   serial,
			"filePath": tc.pathArg,
		})
		if !resPush.IsError || !strings.Contains(resPush.Content[0].Text, "forbidden:") {
			t.Fatalf("[%s] expected push_file with filePath to be forbidden before os.Lstat, got %+v", tc.desc, resPush)
		}
		resInst := invokeCustomHTTP(tc.remoteAddr, tc.host, tc.headers, "install_app", map[string]any{
			"serial":   serial,
			"filePath": legitAPK,
		})
		if !resInst.IsError || !strings.Contains(resInst.Content[0].Text, "forbidden:") {
			t.Fatalf("[%s] expected install_app with filePath to be forbidden before os.Lstat, got %+v", tc.desc, resInst)
		}
	}

	// 2. Even on direct unproxied loopback, sensitive files (/etc/passwd, aerotest.db, .env, .ssh, symlinks) MUST be blocked!
	envFile := filepath.Join(tmpDir, ".env")
	_ = os.WriteFile(envFile, []byte("SECRET=1"), 0o600)
	sshDir := filepath.Join(tmpDir, ".ssh")
	_ = os.MkdirAll(sshDir, 0o700)
	sshKey := filepath.Join(sshDir, "id_rsa")
	_ = os.WriteFile(sshKey, []byte("PRIVATE_KEY"), 0o600)
	leafSymAPK := filepath.Join(tmpDir, "symlink.apk")
	_ = os.Symlink(legitAPK, leafSymAPK)

	blockedLoopbackPaths := []string{
		"/etc/passwd",
		dbPath, // aerotest.db!
		envFile,
		sshKey,
		leafSymAPK,
	}
	if runtime.GOOS != "windows" {
		parentSymDir := filepath.Join(tmpDir, "etc-link")
		if sErr := os.Symlink("/etc", parentSymDir); sErr == nil {
			blockedLoopbackPaths = append(blockedLoopbackPaths, filepath.Join(parentSymDir, "hosts"))
		}
	}
	for _, badPath := range blockedLoopbackPaths {
		res := invokeCustomHTTP("127.0.0.1:50000", "127.0.0.1:8080", nil, "push_file", map[string]any{
			"serial":   serial,
			"filePath": badPath,
		})
		if !res.IsError {
			t.Fatalf("expected direct-loopback push_file on sensitive/symlink path %q to be rejected, got %+v", badPath, res)
		}
	}
	// install_app on direct loopback must reject wrong extension BEFORE probing file existence
	resBadExt := invokeCustomHTTP("127.0.0.1:50000", "127.0.0.1:8080", nil, "install_app", map[string]any{
		"serial":   serial,
		"filePath": "/etc/nonexistent_secret_file.conf",
	})
	if !resBadExt.IsError || !strings.Contains(resBadExt.Content[0].Text, "requires .apk") {
		t.Fatalf("expected install_app to validate .apk extension before os.Lstat, got %+v", resBadExt)
	}

	// 3. Remote client using dataBase64 + fileName succeeds AND cleans up its temporary server file!
	resRemoteB64 := invokeCustomHTTP("203.0.113.42:54321", "aerotest.corp.example.com", map[string]string{
		"X-Forwarded-For": "203.0.113.42",
	}, "push_file", map[string]any{
		"serial":     serial,
		"fileName":   "remote-qr.png",
		"dataBase64": base64.StdEncoding.EncodeToString([]byte("REMOTE_PNG_DATA")),
	})
	if resRemoteB64.IsError {
		t.Fatalf("expected remote push_file with dataBase64 + fileName to succeed, got %+v", resRemoteB64)
	}
	mu.Lock()
	if len(pushedFiles) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 pushed file, got %d", len(pushedFiles))
	}
	parts := strings.SplitN(pushedFiles[0], "|", 2)
	mu.Unlock()
	if parts[0] != "remote-qr.png:REMOTE_PNG_DATA" {
		t.Fatalf("unexpected pushed payload %q", parts[0])
	}
	if _, statAfter := os.Stat(parts[1]); !os.IsNotExist(statAfter) {
		t.Fatalf("expected temporary decoded upload file %q to be removed after tool call, statErr=%v", parts[1], statAfter)
	}

	// 4. `aerotest-server mcp` stdio proxy targeting a REMOTE non-loopback `--server` URL:
	//    automatically reads local client `filePath`, injects `dataBase64` + `fileName`, and strips `filePath`!
	clientAPK := filepath.Join(tmpDir, "client-local.apk")
	if err := os.WriteFile(clientAPK, []byte("CLIENT_SIDE_APK_BIN"), 0o644); err != nil {
		t.Fatal(err)
	}
	clientDoc := filepath.Join(tmpDir, "client-doc.txt")
	if err := os.WriteFile(clientDoc, []byte("CLIENT_SIDE_DOC_TXT"), 0o644); err != nil {
		t.Fatal(err)
	}

	var wireBodies []string
	remoteHTTPClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			bodyBytes, _ := io.ReadAll(r.Body)
			_ = r.Body.Close()
			wireBodies = append(wireBodies, string(bodyBytes))

			srvReq := httptest.NewRequest(r.Method, r.URL.String(), bytes.NewReader(bodyBytes))
			srvReq.RemoteAddr = "198.51.100.88:41234"
			srvReq.Host = r.URL.Host
			srvReq.Header = r.Header.Clone()
			rec := httptest.NewRecorder()
			apiSrv.ServeHTTP(rec, srvReq)
			return rec.Result(), nil
		}),
	}

	req1, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      201,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "install_app",
			"arguments": map[string]any{
				"serial":   serial,
				"filePath": clientAPK,
			},
		},
	})
	req2, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      202,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "push_file",
			"arguments": map[string]any{
				"serial":   serial,
				"filePath": clientDoc,
			},
		},
	})

	var stdoutBuf, stderrBuf bytes.Buffer
	err = mcp.RunStdioProxy(ctx, mcp.StdioProxyConfig{
		ServerURL:   "http://aerotest-remote.corp.internal:8080",
		APIToken:    qaTok,
		WorkspaceID: protocol.DefaultWorkspaceID,
		HTTPClient:  remoteHTTPClient,
	}, strings.NewReader(string(req1)+"\n"+string(req2)+"\n"), &stdoutBuf, &stderrBuf)
	if err != nil {
		t.Fatalf("RunStdioProxy remote file upload failed: %v (stderr=%s)", err, stderrBuf.String())
	}

	if len(wireBodies) != 2 {
		t.Fatalf("expected 2 remote HTTP requests, got %d", len(wireBodies))
	}
	for i, wb := range wireBodies {
		if strings.Contains(wb, `"filePath"`) || !strings.Contains(wb, `"dataBase64"`) {
			t.Fatalf("remote wire request %d must strip filePath and inject dataBase64, got: %s", i, wb)
		}
	}

	respLines := strings.Split(strings.TrimSpace(stdoutBuf.String()), "\n")
	if len(respLines) != 2 {
		t.Fatalf("expected 2 stdout JSON-RPC lines, got %d: %s", len(respLines), stdoutBuf.String())
	}
	for i, line := range respLines {
		var frame mcp.RPCResponse
		if err := json.Unmarshal([]byte(line), &frame); err != nil || frame.Error != nil {
			t.Fatalf("remote stdio response %d error: err=%v frame=%+v", i, err, frame)
		}
		rawRes, _ := json.Marshal(frame.Result)
		var tr mcp.ToolCallResult
		_ = json.Unmarshal(rawRes, &tr)
		if tr.IsError {
			t.Fatalf("expected remote stdio file tool %d to succeed, got error: %+v", i, tr)
		}
	}
}

func TestAeroTestMCPServer_MultiUserLeaseExclusivityTraceIsolationAndPNGBomb(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "mcp-isolation.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatalf("NewDefaultProvider: %v", err)
	}

	aliceTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_alice",
		Username:    "alice_qa",
		Role:        string(protocol.RoleQAEngineer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bobTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_bob",
		Username:    "bob_qa",
		Role:        string(protocol.RoleQAEngineer),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	adminTok, err := authProv.IssueToken(auth.Principal{
		UserID:      "usr_superadmin",
		Username:    "boss_admin",
		Role:        string(protocol.RoleSuperAdmin),
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := hub.NewHub(ctx, hub.Config{Store: st})
	if err != nil {
		t.Fatalf("NewHub: %v", err)
	}
	defer h.Close()

	relayMgr := relay.NewManager(relay.ManagerConfig{})
	defer relayMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version: "0.2.0",
		Auth:    authProv,
		Hub:     h,
		Relay:   relayMgr,
		Store:   st,
		HomeDir: tmpDir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	const serial = "ISO-DEV-01"
	var serveBomb atomic.Bool
	bombB64 := base64.StdEncoding.EncodeToString(craftMCPPNGBomb(30000, 30000))

	agentSender := func(cCtx context.Context, env protocol.ControlEnvelope) (protocol.ControlAckPayload, error) {
		if env.Type == protocol.CtrlAutomationAction {
			pl, dErr := protocol.DecodeControlPayload[protocol.AutomationActionPayload](env)
			if dErr == nil && pl.Action == protocol.AutomationActionScreenshot && serveBomb.Load() {
				return protocol.NewControlAckData(protocol.AutomationActionResult{
					ScreenshotBase64: bombB64,
				})
			}
		}
		return protocol.ControlAckPayload{OK: true}, nil
	}

	if _, err := h.RegisterAgent(ctx, protocol.AgentInfo{
		ID:          "agent-iso-1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "Isolation Test Agent",
		Embedded:    true,
	}, []protocol.DeviceSnapshot{
		{
			Serial:      serial,
			WorkspaceID: protocol.DefaultWorkspaceID,
			Platform:    protocol.PlatformAndroid,
			Model:       "Pixel Isolation",
			Width:       1080,
			Height:      2400,
			Battery:     90,
		},
	}, agentSender); err != nil {
		t.Fatalf("RegisterAgent: %v", err)
	}

	callTool := func(token, name string, args map[string]any) mcp.ToolCallResult {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/mcp", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		respBytes, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var rpcResp mcp.RPCResponse
		if err := json.Unmarshal(respBytes, &rpcResp); err != nil || rpcResp.Error != nil {
			t.Fatalf("RPC error for %s: err=%v resp=%+v", name, err, rpcResp)
		}
		resRaw, _ := json.Marshal(rpcResp.Result)
		var tr mcp.ToolCallResult
		if err := json.Unmarshal(resRaw, &tr); err != nil {
			t.Fatalf("decode ToolCallResult: %v", err)
		}
		return tr
	}

	// 1. Alice acquires lease, performs a tap, and sets request_human_takeover
	if res := callTool(aliceTok, "acquire_device_lease", map[string]any{"serial": serial}); res.IsError {
		t.Fatalf("Alice acquire_device_lease failed: %+v", res)
	}
	if res := callTool(aliceTok, "tap", map[string]any{"serial": serial, "x": 300, "y": 500}); res.IsError {
		t.Fatalf("Alice tap failed: %+v", res)
	}
	if res := callTool(aliceTok, "request_human_takeover", map[string]any{
		"serial": serial,
		"reason": "Alice needs SMS OTP",
	}); res.IsError {
		t.Fatalf("Alice request_human_takeover failed: %+v", res)
	}

	// 2. Neither Bob NOR Admin (without explicit takeover lease!) may mutate Alice's busy device!
	for _, actor := range []struct {
		label string
		tok   string
	}{
		{"Bob", bobTok},
		{"AdminWithoutTakeover", adminTok},
	} {
		if res := callTool(actor.tok, "tap", map[string]any{"serial": serial, "x": 100, "y": 100}); !res.IsError {
			t.Fatalf("expected %s tap on Alice's busy device to be rejected, got %+v", actor.label, res)
		}
		if res := callTool(actor.tok, "request_human_takeover", map[string]any{
			"serial": serial,
			"reason": "hijack banner",
		}); !res.IsError {
			t.Fatalf("expected %s request_human_takeover on Alice's busy device to be rejected, got %+v", actor.label, res)
		}
		// Passing bogus sessionId + Alice's serial MUST NOT clear Alice's HumanTakeoverReason!
		if res := callTool(actor.tok, "release_device_lease", map[string]any{
			"sessionId": "ses_bogus_does_not_exist",
			"serial":    serial,
		}); !res.IsError {
			t.Fatalf("expected %s release_device_lease with bogus sessionId to be rejected, got %+v", actor.label, res)
		}
	}
	devSnap, _ := h.GetDevice(protocol.DefaultWorkspaceID, serial)
	if devSnap.HumanTakeoverReason != "Alice needs SMS OTP" {
		t.Fatalf("expected Alice's HumanTakeoverReason to remain intact after bogus release attempts, got %q", devSnap.HumanTakeoverReason)
	}

	// 3. Bob cannot export Alice's recorded MCP Action Trace while BUSY or even after Alice releases lease!
	if res := callTool(bobTok, "export_session_to_testcase", map[string]any{
		"serial": serial,
		"name":   "BobStealWhileBusy",
	}); !res.IsError {
		t.Fatalf("expected Bob export_session_to_testcase while Alice holds lease to fail, got %+v", res)
	}

	if res := callTool(aliceTok, "release_device_lease", map[string]any{"serial": serial}); res.IsError {
		t.Fatalf("Alice release_device_lease failed: %+v", res)
	}

	if res := callTool(bobTok, "export_session_to_testcase", map[string]any{
		"serial": serial,
		"name":   "BobStealAfterIdle",
	}); !res.IsError || !strings.Contains(res.Content[0].Text, "belongs to another user") {
		t.Fatalf("expected Bob export_session_to_testcase on Alice's trace after IDLE to be forbidden, got %+v", res)
	}

	// Alice herself can still export her own recorded trace!
	if res := callTool(aliceTok, "export_session_to_testcase", map[string]any{
		"serial": serial,
		"name":   "AliceLegitExport",
	}); res.IsError {
		t.Fatalf("expected Alice export_session_to_testcase of her own trace to succeed, got %+v", res)
	}

	// 4. Admin CAN take over once Admin explicitly calls acquire_device_lease(takeover: true)!
	if res := callTool(aliceTok, "acquire_device_lease", map[string]any{"serial": serial}); res.IsError {
		t.Fatalf("Alice re-acquire failed: %+v", res)
	}
	if res := callTool(adminTok, "acquire_device_lease", map[string]any{"serial": serial, "takeover": true}); res.IsError {
		t.Fatalf("Admin explicit takeover lease failed: %+v", res)
	}
	if res := callTool(adminTok, "tap", map[string]any{"serial": serial, "x": 200, "y": 300}); res.IsError {
		t.Fatalf("Admin tap after explicit takeover should succeed, got %+v", res)
	}

	// 5. 30000x30000 PNG decompression bomb from Agent in capture_screenshot MUST be rejected cleanly!
	serveBomb.Store(true)
	bombRes := callTool(adminTok, "capture_screenshot", map[string]any{"serial": serial})
	if !bombRes.IsError || !strings.Contains(bombRes.Content[0].Text, "exceed safe decode limit") {
		t.Fatalf("expected 30000x30000 PNG bomb in capture_screenshot to be rejected by DecodeConfig guard, got %+v", bombRes)
	}

	// 6. Bounded MCP trace map eviction (MaxTrackedDevices = 256)
	mcpUnitSrv := mcp.NewServer(mcp.Config{Hub: h, Store: st})
	for i := 0; i < mcp.MaxTrackedDevices+64; i++ {
		mcpUnitSrv.AppendTraceStepForOwner("default", fmt.Sprintf("TRACE-DEV-%04d", i), "usr_alice", protocol.TestStep{
			Name: "Tap",
			Type: protocol.StepTap,
		})
	}
	if gotTracked := mcpUnitSrv.TrackedDeviceCount(); gotTracked != mcp.MaxTrackedDevices {
		t.Fatalf("expected MCP Server trace map bounded at %d devices, got %d", mcp.MaxTrackedDevices, gotTracked)
	}
}
