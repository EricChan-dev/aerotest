package httpapi_test

import (
	"bufio"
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

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/harness"
	"github.com/EricChan-dev/aerotest/apps/server/internal/httpapi"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/mcp"
	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/relay"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type mockHTTPTestDeviceOps struct {
	dev protocol.DeviceSnapshot
	ui  protocol.UIHierarchyResult
}

func (m *mockHTTPTestDeviceOps) GetDevice(_ context.Context, _, serial string) (protocol.DeviceSnapshot, error) {
	d := m.dev
	d.Serial = serial
	return d, nil
}

func (m *mockHTTPTestDeviceOps) AcquireHeadlessLease(_ context.Context, _, serial, _, _, _ string) (string, error) {
	return "sess_http_" + serial, nil
}

func (m *mockHTTPTestDeviceOps) ReleaseHeadlessLease(_ context.Context, _ string) error {
	return nil
}

func (m *mockHTTPTestDeviceOps) DumpUI(_ context.Context, _, serial string) (protocol.UIHierarchyResult, error) {
	u := m.ui
	u.Serial = serial
	return u, nil
}

func (m *mockHTTPTestDeviceOps) CaptureScreenshotBase64(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

func (m *mockHTTPTestDeviceOps) ExecuteStep(_ context.Context, _, _ string, step protocol.TestStep) (string, error) {
	return "ok:" + string(step.Type), nil
}

func (m *mockHTTPTestDeviceOps) ReadRecentErrorLogs(_ context.Context, _, _ string, _ int) ([]string, error) {
	return []string{}, nil
}

func TestV030_WorkspacePreferences_MCP_Plugins_And_HarnessAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	st, err := store.OpenSQLite(filepath.Join(tmpDir, "v030.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	authProv, err := auth.NewDefaultProvider(ctx, auth.Config{
		Store:         st,
		Mode:          auth.ModeServer,
		AdminUser:     "admin",
		AdminPassword: "AdminPassword!123",
	})
	if err != nil {
		t.Fatal(err)
	}

	adminTok, _ := authProv.IssueToken(auth.Principal{
		UserID:      "u_admin",
		Username:    "admin",
		Role:        "admin",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	qaTok, _ := authProv.IssueToken(auth.Principal{
		UserID:      "u_qa",
		Username:    "qa",
		Role:        "qa_engineer",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})
	viewerTok, _ := authProv.IssueToken(auth.Principal{
		UserID:      "u_viewer",
		Username:    "viewer",
		Role:        "viewer",
		WorkspaceID: protocol.DefaultWorkspaceID,
	})

	// Mock external MCP server for connector sync test
	var lastAuthHeader string
	extMCPSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuthHeader = r.Header.Get("Authorization")
		var rpc mcp.RPCRequest
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		switch rpc.Method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": map[string]any{
					"protocolVersion": mcp.ProtocolVersion20250326,
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "mock-jira", "version": "1.0.0"},
				},
			})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"result": map[string]any{
					"tools": []map[string]any{
						{"name": "create_issue", "description": "Create Jira bug"},
					},
				},
			})
		}
	}))
	defer extMCPSrv.Close()

	// Mock plugin webhook endpoint
	pluginWebhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"from":"webhook"}`))
	}))
	defer pluginWebhookSrv.Close()

	plugReg, err := plugins.NewRegistry(plugins.Config{
		Store:      st,
		HTTPClient: pluginWebhookSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	connMgr := mcp.NewConnectorManager(mcp.ConnectorManagerConfig{
		Store:      st,
		HTTPClient: extMCPSrv.Client(),
	})
	harnEng := harness.NewEngine(harness.EngineConfig{
		Store:         st,
		Plugins:       plugReg,
		MCPConnectors: connMgr,
		DeviceOps: &mockHTTPTestDeviceOps{
			dev: protocol.DeviceSnapshot{
				State:  protocol.DeviceStateIdle,
				Width:  1080,
				Height: 2400,
			},
			ui: protocol.UIHierarchyResult{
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
							Bounds:    protocol.UIBounds{Left: 100, Top: 500, Right: 900, Bottom: 620},
						},
					},
				},
			},
		},
	})
	defer harnEng.Close()

	h, _ := hub.NewHub(ctx, hub.Config{Store: st})
	rMgr := relay.NewManager(relay.ManagerConfig{})
	defer rMgr.Close()

	apiSrv, err := httpapi.NewServer(httpapi.Config{
		Version:       "0.3.0",
		Auth:          authProv,
		Hub:           h,
		Relay:         rMgr,
		Store:         st,
		HomeDir:       tmpDir,
		Plugins:       plugReg,
		MCPConnectors: connMgr,
		Harness:       harnEng,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer apiSrv.Close()

	ts := httptest.NewServer(apiSrv)
	defer ts.Close()

	doReq := func(tok, method, p string, body any) (int, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, ts.URL+p, rdr)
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

	// 1. Workspace preferences + defaultEntryMode in GET /api/v1/ee/workspaces
	code, raw := doReq(qaTok, http.MethodGet, "/api/v1/ee/workspaces", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"defaultEntryMode":"workbench"`) {
		t.Fatalf("expected defaultEntryMode=workbench in workspaces list, code=%d body=%s", code, raw)
	}
	// Non-admin PATCH -> 403
	code, _ = doReq(qaTok, http.MethodPatch, "/api/v1/workspaces/default/preferences", map[string]any{
		"defaultEntryMode": "hub",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin PATCH workspace preferences, got %d", code)
	}
	// Admin PATCH /api/v1/workspaces/{id}/preferences -> 200
	code, raw = doReq(adminTok, http.MethodPatch, "/api/v1/workspaces/default/preferences", map[string]any{
		"defaultEntryMode":      "automation",
		"requireBorrowApproval": true,
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"defaultEntryMode":"automation"`) {
		t.Fatalf("expected 200 with automation entry mode, code=%d body=%s", code, raw)
	}
	// Alias PATCH /api/v1/ee/workspaces/{id}/preferences -> 200
	code, raw = doReq(adminTok, http.MethodPatch, "/api/v1/ee/workspaces/default/preferences", map[string]any{
		"defaultEntryMode": "workbench",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"defaultEntryMode":"workbench"`) {
		t.Fatalf("expected 200 on /ee alias, code=%d body=%s", code, raw)
	}

	// 2. Outbound MCP Profile
	code, _ = doReq(qaTok, http.MethodPut, "/api/v1/mcp/profile", map[string]any{"mode": "full"})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin PUT /api/v1/mcp/profile, got %d", code)
	}
	code, raw = doReq(adminTok, http.MethodPut, "/api/v1/mcp/profile", map[string]any{
		"mode":              "readonly",
		"exposePluginTools": false,
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"mode":"readonly"`) {
		t.Fatalf("PUT /api/v1/mcp/profile failed: code=%d body=%s", code, raw)
	}
	code, raw = doReq(viewerTok, http.MethodGet, "/api/v1/mcp/profile", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"mode":"readonly"`) {
		t.Fatalf("GET /api/v1/mcp/profile failed: code=%d body=%s", code, raw)
	}

	// 3. Inbound External MCP Connectors (secret redaction + preservation on PUT + sync)
	code, raw = doReq(adminTok, http.MethodPost, "/api/v1/mcp/connectors", map[string]any{
		"id":          "jira-cloud",
		"name":        "Jira Cloud",
		"enabled":     true,
		"transport":   "http",
		"endpointUrl": extMCPSrv.URL,
		"headers": map[string]string{
			"Authorization": "Bearer super-secret-token",
			"X-Team":        "qa",
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/v1/mcp/connectors failed: code=%d body=%s", code, raw)
	}
	if strings.Contains(string(raw), "super-secret-token") || !strings.Contains(string(raw), `"Authorization":"********"`) {
		t.Fatalf("expected Authorization header to be redacted as ********, got: %s", raw)
	}

	// PUT with redacted placeholder preserves original secret!
	code, raw = doReq(adminTok, http.MethodPut, "/api/v1/mcp/connectors/jira-cloud", map[string]any{
		"name":        "Jira Cloud Updated",
		"enabled":     true,
		"transport":   "http",
		"endpointUrl": extMCPSrv.URL,
		"headers": map[string]string{
			"Authorization": "********",
			"X-Team":        "qa-2",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("PUT /api/v1/mcp/connectors/jira-cloud failed: code=%d body=%s", code, raw)
	}

	// Sync connector and verify preserved original secret was sent upstream
	code, raw = doReq(adminTok, http.MethodPost, "/api/v1/mcp/connectors/jira-cloud/sync", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"create_issue"`) {
		t.Fatalf("POST sync failed: code=%d body=%s", code, raw)
	}
	if lastAuthHeader != "Bearer super-secret-token" {
		t.Fatalf("expected preserved Authorization header upstream, got %q", lastAuthHeader)
	}

	// Delete connector
	code, _ = doReq(adminTok, http.MethodDelete, "/api/v1/mcp/connectors/jira-cloud", nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE connector failed: code=%d", code)
	}

	// 4. Plugins API (YAML manifest wrapper + test-tool + toggle + reload + delete)
	yamlManifest := `
id: demo-v030-plugin
name: Demo V030 Plugin
version: 1.0.0
kind: webhook-tool
enabled: true
presets:
  - id: plugin-custom-smoke
    title: 插件自定义巡检
    prompt: 执行插件巡检
    category: 插件
tools:
  - name: ping
    description: Ping test webhook
    endpointUrl: ` + pluginWebhookSrv.URL + `
    method: POST
`
	code, raw = doReq(adminTok, http.MethodPost, "/api/v1/plugins", map[string]any{
		"manifest": yamlManifest,
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/v1/plugins (YAML) failed: code=%d body=%s", code, raw)
	}
	code, raw = doReq(adminTok, http.MethodPost, "/api/v1/plugins/demo-v030-plugin/test-tool", map[string]any{
		"toolName":  "ping",
		"arguments": map[string]any{"x": 1},
	})
	if code != http.StatusOK || !strings.Contains(string(raw), "webhook") {
		t.Fatalf("POST test-tool failed: code=%d body=%s", code, raw)
	}
	code, _ = doReq(adminTok, http.MethodPost, "/api/v1/plugins/reload", nil)
	if code != http.StatusOK {
		t.Fatalf("POST /api/v1/plugins/reload failed: code=%d", code)
	}

	// 5. Harness Presets + Start + SSE Stream + Export
	code, raw = doReq(viewerTok, http.MethodGet, "/api/v1/harness/presets", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "builtin-first-screen-smoke") || !strings.Contains(string(raw), "plugin-custom-smoke") {
		t.Fatalf("GET /api/v1/harness/presets unexpected: code=%d body=%s", code, raw)
	}

	// Viewer cannot start Harness session -> 403
	code, _ = doReq(viewerTok, http.MethodPost, "/api/v1/harness/sessions", map[string]any{
		"primarySerial": "dev-1",
		"presetId":      "builtin-first-screen-smoke",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST /api/v1/harness/sessions, got %d", code)
	}

	// QA starts Harness session -> 201
	code, raw = doReq(qaTok, http.MethodPost, "/api/v1/harness/sessions", map[string]any{
		"primarySerial": "dev-1",
		"presetId":      "builtin-first-screen-smoke",
	})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/v1/harness/sessions failed: code=%d body=%s", code, raw)
	}
	var started protocol.HarnessSession
	if err := json.Unmarshal(raw, &started); err != nil || started.ID == "" {
		t.Fatalf("decode started session: %v body=%s", err, raw)
	}

	// Connect SSE events stream -> receives immediate session.snapshot and exits cleanly on terminal event
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/harness/sessions/"+started.ID+"/events", nil)
	sseReq.Header.Set("Authorization", "Bearer "+qaTok)
	sseResp, err := ts.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("GET SSE events: %v", err)
	}
	defer sseResp.Body.Close()
	if !strings.Contains(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", sseResp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(sseResp.Body)
	var sawSnapshot bool
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"type":"session.snapshot"`) {
			sawSnapshot = true
			break
		}
	}
	if !sawSnapshot {
		t.Fatal("expected immediate session.snapshot SSE frame")
	}

	// Wait briefly for completion then export test case
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, b := doReq(qaTok, http.MethodGet, "/api/v1/harness/sessions/"+started.ID, nil)
		var cur protocol.HarnessSession
		_ = json.Unmarshal(b, &cur)
		if cur.Status == protocol.HarnessStatusCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	code, raw = doReq(qaTok, http.MethodPost, "/api/v1/harness/sessions/"+started.ID+"/export-case", map[string]any{
		"name": "HTTP 导出用例",
	})
	if code != http.StatusCreated || !strings.Contains(string(raw), "HTTP 导出用例") {
		t.Fatalf("POST export-case failed: code=%d body=%s", code, raw)
	}

	// Toggle disable & uninstall plugin
	code, _ = doReq(adminTok, http.MethodPatch, "/api/v1/plugins/demo-v030-plugin", map[string]any{"enabled": false})
	if code != http.StatusOK {
		t.Fatalf("PATCH plugin failed: code=%d", code)
	}
	code, _ = doReq(adminTok, http.MethodDelete, "/api/v1/plugins/demo-v030-plugin", nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE plugin failed: code=%d", code)
	}
}
