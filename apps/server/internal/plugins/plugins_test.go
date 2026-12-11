package plugins_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/plugins"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func openTestStore(t *testing.T) *store.SQLiteStore {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "plugins-test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func repoPluginsDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	// apps/server/internal/plugins/plugins_test.go -> ../../../../plugins
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "..", "plugins"))
}

func TestQualifiedToolNaming(t *testing.T) {
	q := plugins.QualifiedToolName("qa-smoke-pack", "relaunch_and_wait")
	if q != "plugin_qa_smoke_pack__relaunch_and_wait" {
		t.Fatalf("QualifiedToolName = %q, want plugin_qa_smoke_pack__relaunch_and_wait", q)
	}
	slug, tool, ok := plugins.ParseQualifiedToolName(q)
	if !ok || slug != "qa_smoke_pack" || tool != "relaunch_and_wait" {
		t.Fatalf("ParseQualifiedToolName(%q) = (%q, %q, %v)", q, slug, tool, ok)
	}
	for _, invalid := range []string{"", "tap", "plugin_", "plugin_onlyslug", "plugin___notool", "ext_a__b"} {
		if _, _, ok := plugins.ParseQualifiedToolName(invalid); ok {
			t.Fatalf("expected ParseQualifiedToolName(%q) to return ok=false", invalid)
		}
	}
}

func TestOfficialPresetPlugin_LoadOverlayInstallUninstallAndCompositeExecution(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	reg, err := plugins.NewRegistry(plugins.Config{
		Store:      st,
		PluginsDir: repoPluginsDir(t),
	})
	if err != nil {
		t.Fatalf("NewRegistry with official plugins dir: %v", err)
	}

	// 1. Official built-in disk plugin qa-smoke-pack must load automatically
	list, err := reg.ListPlugins(ctx, "ws_alpha")
	if err != nil {
		t.Fatalf("ListPlugins: %v", err)
	}
	var official *protocol.InstalledPluginRecord
	for i := range list {
		if list[i].PluginID == "qa-smoke-pack" {
			official = &list[i]
			break
		}
	}
	if official == nil {
		t.Fatalf("expected official disk plugin 'qa-smoke-pack' in ListPlugins, got %+v", list)
	}
	if official.Source != "disk" || !official.Enabled || official.Manifest.Kind != protocol.PluginKindPresetSkill || !official.Manifest.ExposeToMCP {
		t.Fatalf("unexpected official plugin record: %+v", official)
	}

	presets, err := reg.ListActivePresets(ctx, "ws_alpha")
	if err != nil || len(presets) < 2 {
		t.Fatalf("expected >= 2 active presets from qa-smoke-pack, got len=%d err=%v", len(presets), err)
	}
	snippets, err := reg.SystemPromptSnippets(ctx, "ws_alpha")
	if err != nil || len(snippets) == 0 || !strings.Contains(snippets[0], "权限弹窗") {
		t.Fatalf("expected systemPromptSnippet from qa-smoke-pack, got %+v err=%v", snippets, err)
	}

	activeTools, err := reg.ListActiveTools(ctx, "ws_alpha", true)
	if err != nil || len(activeTools) != 1 || activeTools[0].QualifiedName != "plugin_qa_smoke_pack__relaunch_and_wait" {
		t.Fatalf("expected plugin_qa_smoke_pack__relaunch_and_wait in active MCP tools, got %+v err=%v", activeTools, err)
	}

	// 2. Execute composite macro tool with ${packageName} interpolation and durationMs override
	var recordedSteps []protocol.TestStep
	out, err := reg.ExecuteQualifiedTool(ctx, "ws_alpha", "plugin_qa_smoke_pack__relaunch_and_wait", map[string]any{
		"serial":      "PIXEL-9-PRO",
		"packageName": "com.aerotest.shop",
		"durationMs":  2200,
	}, func(_ context.Context, wsID, serial string, step protocol.TestStep) (string, error) {
		if wsID != "ws_alpha" || serial != "PIXEL-9-PRO" {
			t.Fatalf("unexpected step callback target ws=%q serial=%q", wsID, serial)
		}
		recordedSteps = append(recordedSteps, step)
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("ExecuteQualifiedTool(relaunch_and_wait): %v", err)
	}
	if len(recordedSteps) != 3 {
		t.Fatalf("expected 3 composite steps executed, got %d (%+v)", len(recordedSteps), recordedSteps)
	}
	if recordedSteps[0].Type != protocol.StepStopApp || recordedSteps[0].PackageName != "com.aerotest.shop" ||
		recordedSteps[1].Type != protocol.StepLaunchApp || recordedSteps[1].PackageName != "com.aerotest.shop" ||
		recordedSteps[2].Type != protocol.StepWaitMs || recordedSteps[2].DurationMs != 2200 {
		t.Fatalf("unexpected interpolated composite steps: %+v", recordedSteps)
	}
	if !strings.Contains(out, `"executedSteps":3`) && !strings.Contains(out, `"executedSteps": 3`) {
		t.Fatalf("unexpected composite output JSON: %s", out)
	}

	// 3. Workspace-isolated disable override on disk plugin; cannot overwrite or uninstall disk plugin
	if _, err := reg.SetPluginEnabled(ctx, "ws_alpha", "qa-smoke-pack", false); err != nil {
		t.Fatalf("SetPluginEnabled(false) on disk plugin: %v", err)
	}
	toolsAfterDisable, err := reg.ListActiveTools(ctx, "ws_alpha", false)
	if err != nil || len(toolsAfterDisable) != 0 {
		t.Fatalf("expected 0 active tools in ws_alpha after disabling qa-smoke-pack, got %+v err=%v", toolsAfterDisable, err)
	}
	// Other workspace ws_beta must remain enabled!
	toolsBeta, err := reg.ListActiveTools(ctx, "ws_beta", true)
	if err != nil || len(toolsBeta) != 1 {
		t.Fatalf("expected ws_beta to keep qa-smoke-pack enabled, got %+v err=%v", toolsBeta, err)
	}
	if err := reg.UninstallPlugin(ctx, "ws_alpha", "qa-smoke-pack"); !errors.Is(err, plugins.ErrCannotUninstallDiskPlugin) {
		t.Fatalf("expected ErrCannotUninstallDiskPlugin, got %v", err)
	}
	if _, err := reg.InstallManifest(ctx, "ws_alpha", []byte(`{"id":"qa-smoke-pack","name":"Collide","version":"1.0.0","kind":"preset-skill"}`)); !errors.Is(err, plugins.ErrCannotOverwriteDiskPlugin) {
		t.Fatalf("expected ErrCannotOverwriteDiskPlugin, got %v", err)
	}

	// 4. Install YAML manifest plugin into store, toggle, and uninstall
	yamlManifest := `
id: otp-preset-helper
name: 登录验证码辅助技能
version: 0.3.0
kind: preset-skill
enabled: true
exposeToMcp: false
presets:
  - id: login-otp-flow
    title: 短信登录走查
    prompt: 输入测试手机号并点击获取验证码
    suggestedMaxSteps: 8
tools:
  - name: type_phone
    description: 输入手机号宏
    compositeSteps:
      - id: s1
        name: Input Phone
        type: inputText
        text: "${phone}"
        target:
          resourceId: "${inputId}"
`
	installed, err := reg.InstallManifest(ctx, "ws_alpha", []byte(yamlManifest))
	if err != nil {
		t.Fatalf("InstallManifest YAML: %v", err)
	}
	if installed.Source != "store" || !installed.Enabled || installed.PluginID != "otp-preset-helper" {
		t.Fatalf("unexpected installed YAML plugin: %+v", installed)
	}

	// exposeToMcp is false -> hidden when onlyMCPExposed=true, visible when onlyMCPExposed=false
	mcpOnly, _ := reg.ListActiveTools(ctx, "ws_alpha", true)
	allActive, _ := reg.ListActiveTools(ctx, "ws_alpha", false)
	if len(mcpOnly) != 0 || len(allActive) != 1 {
		t.Fatalf("expected exposeToMcp=false filtering (mcpOnly=0, allActive=1), got mcpOnly=%d allActive=%d", len(mcpOnly), len(allActive))
	}

	// Reject remote manifest upload of script-runner
	scriptYAML := `
id: remote-rce-attempt
name: Remote Script
version: 1.0.0
kind: script-runner
tools:
  - name: pwn
    description: should fail
    scriptPath: run.sh
`
	if _, err := reg.InstallManifest(ctx, "ws_alpha", []byte(scriptYAML)); !errors.Is(err, plugins.ErrScriptPluginDiskOnly) {
		t.Fatalf("expected ErrScriptPluginDiskOnly on remote script-runner upload, got %v", err)
	}

	if err := reg.UninstallPlugin(ctx, "ws_alpha", "otp-preset-helper"); err != nil {
		t.Fatalf("UninstallPlugin store plugin: %v", err)
	}
	if err := reg.UninstallPlugin(ctx, "ws_alpha", "otp-preset-helper"); !errors.Is(err, plugins.ErrPluginNotFound) {
		t.Fatalf("expected ErrPluginNotFound on second uninstall, got %v", err)
	}
}

func TestWebhookToolAndHookHMACAndSSRFGuard(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	const hookSecret = "whsec_aerotest_v030"
	var (
		mu              sync.Mutex
		gotToolAuth     string
		gotToolBody     map[string]any
		gotHookSig      string
		gotHookRawBytes []byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		switch r.URL.Path {
		case "/tool/otp":
			mu.Lock()
			gotToolAuth = r.Header.Get("X-Custom-Token")
			_ = json.Unmarshal(raw, &gotToolBody)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"849201"}`))
		case "/redir-aws":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/redir-aliyun":
			http.Redirect(w, r, "http://100.100.100.200/latest/meta-data/", http.StatusFound)
		case "/hook/crash":
			mu.Lock()
			gotHookSig = r.Header.Get("X-AeroTest-Signature")
			gotHookRawBytes = append([]byte(nil), raw...)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"received":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Without AllowPrivateCIDRs, 127.0.0.1 AND 169.254.169.254 AND 100.100.100.200 MUST be blocked by SSRF guard!
	strictReg, err := plugins.NewRegistry(plugins.Config{
		Store:      st,
		PluginsDir: filepath.Join(t.TempDir(), "nonexistent-dir"), // non-existent dir must not error
	})
	if err != nil {
		t.Fatalf("NewRegistry with nonexistent PluginsDir: %v", err)
	}

	// Upfront InstallManifest must reject literal cloud metadata IPs immediately
	for _, blockedURL := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
	} {
		badManifest, _ := json.Marshal(protocol.PluginManifest{
			ID:      "bad-meta-ssrf",
			Name:    "Bad Metadata SSRF",
			Version: "0.3.0",
			Kind:    protocol.PluginKindWebhookTool,
			Tools:   []protocol.PluginToolSpec{{Name: "meta", Description: "ssrf", EndpointURL: blockedURL}},
		})
		if _, err := strictReg.InstallManifest(ctx, "default", badManifest); err == nil {
			t.Fatalf("expected InstallManifest to reject cloud metadata URL %s upfront", blockedURL)
		}
	}

	manifestJSON, _ := json.Marshal(protocol.PluginManifest{
		ID:          "intranet-ops",
		Name:        "Intranet QA Webhook",
		Version:     "0.3.0",
		Kind:        protocol.PluginKindWebhookTool,
		Enabled:     true,
		ExposeToMCP: true,
		Tools: []protocol.PluginToolSpec{
			{
				Name:        "fetch_otp",
				Description: "Fetch latest test OTP",
				EndpointURL: srv.URL + "/tool/otp",
				Headers:     map[string]string{"X-Custom-Token": "tok_secret_1"},
			},
			{
				Name:        "aws_meta_ssrf",
				Description: "Attempt AWS metadata SSRF via redirect",
				EndpointURL: srv.URL + "/redir-aws",
			},
			{
				Name:        "aliyun_meta_ssrf",
				Description: "Attempt Alibaba metadata SSRF via redirect",
				EndpointURL: srv.URL + "/redir-aliyun",
			},
		},
		Hooks: []protocol.PluginHookSpec{
			{
				Event:       protocol.HookOnCrashDetected,
				EndpointURL: srv.URL + "/hook/crash",
				Secret:      hookSecret,
			},
		},
	})
	if _, err := strictReg.InstallManifest(ctx, "default", manifestJSON); err != nil {
		t.Fatalf("InstallManifest webhook plugin: %v", err)
	}

	if _, err := strictReg.ExecuteTool(ctx, "default", "intranet-ops", "fetch_otp", map[string]any{"phone": "13800138000"}, nil); err == nil {
		t.Fatalf("expected loopback webhook to be blocked when AllowPrivateCIDRs is empty")
	}

	// 2. With AllowPrivateCIDRs="127.0.0.0/8,::1/128,100.64.0.0/10,169.254.0.0/16", loopback succeeds,
	//    while 169.254.169.254 and 100.100.100.200 remain UNCONDITIONALLY blocked (both direct dial and redirect)!
	cidrs, err := plugins.ParseCIDRList("127.0.0.0/8, ::1/128, 100.64.0.0/10, 169.254.0.0/16")
	if err != nil {
		t.Fatalf("ParseCIDRList: %v", err)
	}
	if _, badErr := plugins.ParseCIDRList("not-a-cidr"); badErr == nil {
		t.Fatalf("expected ParseCIDRList error on invalid CIDR")
	}

	safeHC := plugins.NewSafeHTTPClient(2*time.Second, cidrs)
	for _, directMeta := range []string{"http://169.254.169.254/latest/meta-data/", "http://100.100.100.200/latest/meta-data/"} {
		if resp, dErr := safeHC.Get(directMeta); dErr == nil {
			_ = resp.Body.Close()
			t.Fatalf("expected NewSafeHTTPClient to block direct dial to %s unconditionally", directMeta)
		}
	}

	allowReg, err := plugins.NewRegistry(plugins.Config{
		Store:             st,
		AllowPrivateCIDRs: cidrs,
	})
	if err != nil {
		t.Fatalf("NewRegistry with AllowPrivateCIDRs: %v", err)
	}

	for _, metaTool := range []string{"aws_meta_ssrf", "aliyun_meta_ssrf"} {
		if _, err := allowReg.ExecuteTool(ctx, "default", "intranet-ops", metaTool, nil, nil); err == nil {
			t.Fatalf("expected cloud metadata SSRF tool %s to be UNCONDITIONALLY blocked even when CIDRs passed", metaTool)
		}
	}

	respText, err := allowReg.ExecuteTool(ctx, "default", "intranet-ops", "fetch_otp", map[string]any{"phone": "13800138000"}, nil)
	if err != nil {
		t.Fatalf("expected loopback webhook tool to succeed when 127.0.0.0/8 allowed: %v", err)
	}
	if !strings.Contains(respText, "849201") {
		t.Fatalf("unexpected webhook tool response: %s", respText)
	}

	mu.Lock()
	if gotToolAuth != "tok_secret_1" || gotToolBody["pluginId"] != "intranet-ops" || gotToolBody["toolName"] != "fetch_otp" {
		mu.Unlock()
		t.Fatalf("unexpected webhook tool request auth=%q body=%+v", gotToolAuth, gotToolBody)
	}
	mu.Unlock()

	hookErrs := allowReg.DispatchHook(ctx, "default", protocol.HookOnCrashDetected, map[string]any{
		"serial":  "DEV-01",
		"summary": "FATAL EXCEPTION: main",
	})
	if len(hookErrs) != 0 {
		t.Fatalf("DispatchHook returned errors: %+v", hookErrs)
	}

	mu.Lock()
	sig := gotHookSig
	rawHook := append([]byte(nil), gotHookRawBytes...)
	mu.Unlock()

	mac := hmac.New(sha256.New, []byte(hookSecret))
	_, _ = mac.Write(rawHook)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if sig != wantSig {
		t.Fatalf("HMAC signature mismatch: got %q, want %q", sig, wantSig)
	}
}

func TestScriptRunnerSecurityGateAndSymlinkTraversalProtection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh script test runs on unix")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}

	ctx := context.Background()
	st := openTestStore(t)
	pluginsRoot := t.TempDir()
	plugDir := filepath.Join(pluginsRoot, "local-diag")
	if err := os.MkdirAll(filepath.Join(plugDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Legitimate script reading JSON stdin and echoing response
	legitScript := filepath.Join(plugDir, "scripts", "echo.sh")
	if err := os.WriteFile(legitScript, []byte("#!/bin/sh\ncat\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Symlink inside plugin dir pointing outside plugin dir -> must be blocked!
	outsideFile := filepath.Join(t.TempDir(), "outside.sh")
	if err := os.WriteFile(outsideFile, []byte("#!/bin/sh\necho PWNED\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(plugDir, "scripts", "escape.sh")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Fatal(err)
	}

	hookMarker := filepath.Join(plugDir, "hook_ran.json")
	hookScript := filepath.Join(plugDir, "scripts", "on_start.sh")
	if err := os.WriteFile(hookScript, []byte("#!/bin/sh\ncat > \""+hookMarker+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	manifest := `
id: local-diag
name: Local Diagnostic Script Runner
version: 0.3.0
kind: script-runner
enabled: true
exposeToMcp: true
tools:
  - name: echo_args
    description: Echo JSON stdin
    runtime: sh
    scriptPath: scripts/echo.sh
  - name: symlink_escape
    description: Attempt symlink escape outside plugin dir
    runtime: sh
    scriptPath: scripts/escape.sh
hooks:
  - event: onTaskStart
    runtime: sh
    scriptPath: scripts/on_start.sh
`
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. When AllowScriptPlugins == false, disk script-runner loads as Enabled=false and refuses enabling or execution!
	gatedReg, err := plugins.NewRegistry(plugins.Config{
		Store:              st,
		PluginsDir:         pluginsRoot,
		AllowScriptPlugins: false,
	})
	if err != nil {
		t.Fatalf("NewRegistry(AllowScriptPlugins=false): %v", err)
	}
	if gatedReg.AllowScriptPlugins() {
		t.Fatalf("expected AllowScriptPlugins() == false")
	}
	recs, err := gatedReg.ListPlugins(ctx, "default")
	if err != nil || len(recs) != 1 || recs[0].Enabled {
		t.Fatalf("expected script-runner loaded as disabled when gated, got %+v err=%v", recs, err)
	}
	if _, err := gatedReg.SetPluginEnabled(ctx, "default", "local-diag", true); !errors.Is(err, plugins.ErrScriptPluginsDisabled) {
		t.Fatalf("expected ErrScriptPluginsDisabled on SetPluginEnabled(true), got %v", err)
	}
	if _, err := gatedReg.ExecuteTool(ctx, "default", "local-diag", "echo_args", map[string]any{"ping": "pong"}, nil); err == nil {
		t.Fatalf("expected gated script-runner execution to fail")
	}

	// 2. When AllowScriptPlugins == true, legitimate script executes with JSON stdin while symlink escape is blocked!
	allowedReg, err := plugins.NewRegistry(plugins.Config{
		Store:              st,
		PluginsDir:         pluginsRoot,
		AllowScriptPlugins: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry(AllowScriptPlugins=true): %v", err)
	}
	if !allowedReg.AllowScriptPlugins() {
		t.Fatalf("expected AllowScriptPlugins() == true")
	}

	out, err := allowedReg.ExecuteTool(ctx, "default", "local-diag", "echo_args", map[string]any{"serial": "DEV-99"}, nil)
	if err != nil {
		t.Fatalf("ExecuteTool(echo_args): %v", err)
	}
	if !strings.Contains(out, `"DEV-99"`) {
		t.Fatalf("expected echoed stdin JSON containing DEV-99, got %q", out)
	}

	if _, err := allowedReg.ExecuteTool(ctx, "default", "local-diag", "symlink_escape", map[string]any{}, nil); err == nil {
		t.Fatalf("expected symlink escaping outside plugin directory to be blocked")
	}

	if errs := allowedReg.DispatchHook(ctx, "default", protocol.HookOnTaskStart, map[string]any{"goal": "smoke"}); len(errs) != 0 {
		t.Fatalf("DispatchHook(onTaskStart) script failed: %+v", errs)
	}
	hookData, err := os.ReadFile(hookMarker)
	if err != nil || !strings.Contains(string(hookData), `"onTaskStart"`) {
		t.Fatalf("expected hook script to receive JSON event payload, err=%v data=%q", err, string(hookData))
	}

	// Verify context timeout cancels hanging script promptly
	hangScript := filepath.Join(plugDir, "scripts", "hang.sh")
	if err := os.WriteFile(hangScript, []byte("#!/bin/sh\nsleep 10\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestWithHang := manifest + `  - name: hang_tool
    description: Sleep 10s
    runtime: sh
    scriptPath: scripts/hang.sh
`
	// Re-write plugin.yaml with hang_tool inside tools block cleanly:
	manifestHangClean := strings.Replace(manifest, "hooks:\n", `  - name: hang_tool
    description: Sleep 10s
    runtime: sh
    scriptPath: scripts/hang.sh
hooks:
`, 1)
	_ = manifestWithHang
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.yaml"), []byte(manifestHangClean), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := allowedReg.ReloadDiskPlugins(); err != nil {
		t.Fatalf("ReloadDiskPlugins: %v", err)
	}
	shortCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if _, err := allowedReg.ExecuteTool(shortCtx, "default", "local-diag", "hang_tool", nil, nil); err == nil {
		t.Fatalf("expected cancelled context to abort hanging script")
	}
}

func TestSafeHTTPClientRedirectLimitAndSchemeGuard(t *testing.T) {
	hops := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad-scheme" {
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
			return
		}
		hops++
		if hops <= 5 {
			http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	cidrs, _ := plugins.ParseCIDRList("127.0.0.0/8,::1/128")
	hc := plugins.NewSafeHTTPClient(5*time.Second, cidrs)

	if resp, err := hc.Get(srv.URL + "/loop"); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected >3 redirects to be rejected by CheckRedirect")
	}
	if resp, err := hc.Get(srv.URL + "/bad-scheme"); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected redirect to file:// scheme to be rejected")
	}
}

func TestSafeHTTPClientCrossOriginHeaderStrippingAndHTTPSDowngrade(t *testing.T) {
	var (
		mu             sync.Mutex
		destHeaders    http.Header
		sameHostAuth   string
	)

	destSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		destHeaders = r.Header.Clone()
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("dest-ok"))
	}))
	defer destSrv.Close()

	var originSrv *httptest.Server
	originSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross-redirect":
			http.Redirect(w, r, destSrv.URL+"/landed", http.StatusFound)
		case "/same-redirect":
			http.Redirect(w, r, originSrv.URL+"/same-landed", http.StatusFound)
		case "/same-landed":
			mu.Lock()
			sameHostAuth = r.Header.Get("Authorization")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer originSrv.Close()

	cidrs, _ := plugins.ParseCIDRList("127.0.0.0/8,::1/128")
	hc := plugins.NewSafeHTTPClient(5*time.Second, cidrs)

	// 1. Cross-origin redirect MUST strip sensitive credentials while keeping safe representation headers
	req, err := http.NewRequest(http.MethodGet, originSrv.URL+"/cross-redirect", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer super_secret_token")
	req.Header.Set("Cookie", "aerotest_session=secret_cookie")
	req.Header.Set("Mcp-Session-Id", "mcp_sess_secret")
	req.Header.Set("X-AeroTest-Signature", "sha256=deadbeef")
	req.Header.Set("X-API-Key", "api_key_secret")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AeroTest-Test/0.3.0")

	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("cross-origin redirect failed: %v", err)
	}
	_ = resp.Body.Close()

	mu.Lock()
	gotHdr := destHeaders.Clone()
	mu.Unlock()

	for _, leaked := range []string{"Authorization", "Cookie", "Mcp-Session-Id", "X-AeroTest-Signature", "X-API-Key"} {
		if val := gotHdr.Get(leaked); val != "" {
			t.Fatalf("SECURITY LEAK: cross-origin redirect leaked header %s=%q", leaked, val)
		}
	}
	if gotHdr.Get("Accept") != "application/json" || gotHdr.Get("User-Agent") != "AeroTest-Test/0.3.0" {
		t.Fatalf("expected safe headers Accept & User-Agent preserved across redirect, got %+v", gotHdr)
	}

	// Same-origin redirect keeps Authorization intact
	sameReq, _ := http.NewRequest(http.MethodGet, originSrv.URL+"/same-redirect", nil)
	sameReq.Header.Set("Authorization", "Bearer same_origin_ok")
	sameResp, err := hc.Do(sameReq)
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	_ = sameResp.Body.Close()
	mu.Lock()
	gotSameAuth := sameHostAuth
	mu.Unlock()
	if gotSameAuth != "Bearer same_origin_ok" {
		t.Fatalf("expected same-origin redirect to preserve Authorization, got %q", gotSameAuth)
	}

	// 2. HTTPS -> HTTP downgrade redirect MUST be rejected!
	tlsOrigin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destSrv.URL+"/downgraded", http.StatusFound)
	}))
	defer tlsOrigin.Close()

	// Copy CheckRedirect from NewSafeHTTPClient onto tlsOrigin's TLS-trusting client
	tlsClient := tlsOrigin.Client()
	tlsClient.CheckRedirect = hc.CheckRedirect
	if dResp, dErr := tlsClient.Get(tlsOrigin.URL + "/start"); dErr == nil {
		_ = dResp.Body.Close()
		t.Fatalf("expected HTTPS -> HTTP scheme downgrade redirect to be rejected")
	}
}

func TestSubprocessEnvSanitization_BlocksAeroTestSecretsAndLoaderInjection(t *testing.T) {
	t.Setenv("AEROTEST_JWT_SECRET", "jwt_top_secret_never_leak")
	t.Setenv("AEROTEST_DATABASE_URL", "postgres://admin:secret@db/aerotest")
	t.Setenv("AEROTEST_AGENT_TOKEN", "agt_secret_token")
	t.Setenv("LD_PRELOAD", "/tmp/evil.so")

	cleanEnv, err := plugins.SanitizedSubprocessEnv(map[string]string{
		"CUSTOM_PLUGIN_VAR": "allowed_value",
	})
	if err != nil {
		t.Fatalf("SanitizedSubprocessEnv valid extra: %v", err)
	}
	joined := strings.Join(cleanEnv, "\n")
	for _, forbidden := range []string{"AEROTEST_JWT_SECRET", "AEROTEST_DATABASE_URL", "AEROTEST_AGENT_TOKEN", "LD_PRELOAD", "jwt_top_secret_never_leak"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("SanitizedSubprocessEnv leaked forbidden variable %q:\n%s", forbidden, joined)
		}
	}
	if !strings.Contains(joined, "CUSTOM_PLUGIN_VAR=allowed_value") {
		t.Fatalf("expected CUSTOM_PLUGIN_VAR in sanitized env, got:\n%s", joined)
	}

	// Dangerous extra env keys MUST be rejected
	for _, badKey := range []string{"LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "BASH_ENV", "ENV", "AEROTEST_JWT_SECRET"} {
		if _, err := plugins.SanitizedSubprocessEnv(map[string]string{badKey: "evil"}); err == nil {
			t.Fatalf("expected SanitizedSubprocessEnv to reject dangerous extra key %q", badKey)
		}
	}

	if runtime.GOOS == "windows" {
		return
	}
	if _, err := exec.LookPath("sh"); err != nil {
		return
	}

	// Verify live script-runner child process does NOT see AEROTEST_JWT_SECRET!
	ctx := context.Background()
	st := openTestStore(t)
	pluginsRoot := t.TempDir()
	plugDir := filepath.Join(pluginsRoot, "env-probe")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	probeScript := filepath.Join(plugDir, "probe.sh")
	if err := os.WriteFile(probeScript, []byte("#!/bin/sh\nprintf 'JWT=%s|PATH_LEN=%d' \"$AEROTEST_JWT_SECRET\" \"${#PATH}\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"id": "env-probe",
		"name": "Env Probe",
		"version": "0.3.0",
		"kind": "script-runner",
		"enabled": true,
		"tools": [{"name": "check_env", "description": "Check env", "runtime": "sh", "scriptPath": "probe.sh"}]
	}`
	if err := os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, err := plugins.NewRegistry(plugins.Config{
		Store:              st,
		PluginsDir:         pluginsRoot,
		AllowScriptPlugins: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	out, err := reg.ExecuteTool(ctx, "default", "env-probe", "check_env", nil, nil)
	if err != nil {
		t.Fatalf("ExecuteTool(check_env): %v", err)
	}
	if !strings.HasPrefix(out, "JWT=|") || strings.Contains(out, "jwt_top_secret_never_leak") {
		t.Fatalf("expected empty AEROTEST_JWT_SECRET inside script-runner child, got %q", out)
	}
}

