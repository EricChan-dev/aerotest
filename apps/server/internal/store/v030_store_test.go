package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
	"gopkg.in/yaml.v3"
)

func TestSQLiteStore_LegacyWorkspacesTableMigrationAddsDefaultEntryMode(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-v020.db")

	// Simulate a pre-v0.3.0 SQLite database whose workspaces table lacks default_entry_mode.
	rawDB, err := sql.Open("sqlite", buildSQLiteDSN(dbPath))
	if err != nil {
		t.Fatalf("sql.Open(legacy): %v", err)
	}
	_, err = rawDB.ExecContext(ctx, `
		CREATE TABLE workspaces (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			plan TEXT NOT NULL DEFAULT 'community',
			max_concurrent_runs INTEGER NOT NULL DEFAULT 2,
			monthly_ai_credits INTEGER NOT NULL DEFAULT 100,
			used_ai_credits INTEGER NOT NULL DEFAULT 5,
			used_device_seconds INTEGER NOT NULL DEFAULT 120,
			require_borrow_approval INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL
		);
		INSERT INTO workspaces (
			id, name, plan, max_concurrent_runs, monthly_ai_credits,
			used_ai_credits, used_device_seconds, require_borrow_approval, created_at
		) VALUES
			('default', 'Legacy Default', 'community', 4, 1000, 5, 120, 0, 1700000000000),
			('ws_legacy', 'Legacy Enterprise', 'enterprise', 16, 5000, 12, 300, 1, 1700000005000);
	`)
	if err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy workspaces table: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB: %v", err)
	}

	// OpenSQLite must idempotently migrate workspaces.default_entry_mode without losing existing rows.
	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite(legacy db) error: %v", err)
	}
	defer st.Close()

	defWS, err := st.GetWorkspace(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspace(default) after migration: %v", err)
	}
	if defWS.DefaultEntryMode != protocol.EntryModeWorkbench || defWS.UsedAICredits != 5 || defWS.UsedDeviceSeconds != 120 {
		t.Fatalf("unexpected migrated default workspace: %+v", defWS)
	}

	legacyWS, err := st.GetWorkspace(ctx, "ws_legacy")
	if err != nil {
		t.Fatalf("GetWorkspace(ws_legacy) after migration: %v", err)
	}
	if legacyWS.DefaultEntryMode != protocol.EntryModeWorkbench || !legacyWS.RequireBorrowApproval || legacyWS.UsedAICredits != 12 {
		t.Fatalf("unexpected migrated legacy workspace: %+v", legacyWS)
	}

	// SetWorkspaceDefaultEntryMode on migrated row must persist across reopen.
	updated, err := st.SetWorkspaceDefaultEntryMode(ctx, "ws_legacy", "  AUTOMATION ")
	if err != nil {
		t.Fatalf("SetWorkspaceDefaultEntryMode(ws_legacy): %v", err)
	}
	if updated.DefaultEntryMode != protocol.EntryModeAutomation {
		t.Fatalf("updated.DefaultEntryMode = %q, want %q", updated.DefaultEntryMode, protocol.EntryModeAutomation)
	}
}

func TestSQLiteStore_WorkspaceDefaultEntryModeAcrossAllWorkspaceOperations(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(:memory:): %v", err)
	}
	defer st.Close()

	// 1. Seeded default workspace starts with "workbench"
	defWS, err := st.GetWorkspace(ctx, "")
	if err != nil {
		t.Fatalf("GetWorkspace(''): %v", err)
	}
	if defWS.DefaultEntryMode != protocol.EntryModeWorkbench {
		t.Fatalf("default workspace DefaultEntryMode = %q, want %q", defWS.DefaultEntryMode, protocol.EntryModeWorkbench)
	}

	// 2. CreateWorkspace normalizes DefaultEntryMode
	if err := st.CreateWorkspace(ctx, WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:               "ws_hub",
			Name:             "Device Farm Team",
			Plan:             protocol.WorkspacePlanEnterprise,
			DefaultEntryMode: "  HuB ",
			MonthlyAICredits: 2,
		},
	}); err != nil {
		t.Fatalf("CreateWorkspace(ws_hub): %v", err)
	}
	if err := st.CreateWorkspace(ctx, WorkspaceRecord{
		WorkspaceInfo: protocol.WorkspaceInfo{
			ID:               "ws_fallback",
			Name:             "Fallback Team",
			Plan:             protocol.WorkspacePlanCommunity,
			DefaultEntryMode: "unrecognized_mode",
		},
	}); err != nil {
		t.Fatalf("CreateWorkspace(ws_fallback): %v", err)
	}

	wsHub, err := st.GetWorkspace(ctx, "ws_hub")
	if err != nil || wsHub.DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("GetWorkspace(ws_hub) = %+v, err=%v; want hub", wsHub, err)
	}
	wsFallback, err := st.GetWorkspace(ctx, "ws_fallback")
	if err != nil || wsFallback.DefaultEntryMode != protocol.EntryModeWorkbench {
		t.Fatalf("GetWorkspace(ws_fallback) = %+v, err=%v; want workbench", wsFallback, err)
	}

	// 3. ListWorkspaces & ListUserWorkspaces populate DefaultEntryMode
	allWS, err := st.ListWorkspaces(ctx)
	if err != nil || len(allWS) != 3 {
		t.Fatalf("ListWorkspaces() = %+v, err=%v", allWS, err)
	}
	for _, w := range allWS {
		if w.ID == "ws_hub" && w.DefaultEntryMode != protocol.EntryModeHub {
			t.Fatalf("ListWorkspaces ws_hub DefaultEntryMode = %q, want hub", w.DefaultEntryMode)
		}
	}

	if err := st.UpsertWorkspaceMember(ctx, protocol.WorkspaceMember{
		WorkspaceID: "ws_hub",
		UserID:      "usr_entry_1",
		Username:    "alice",
		Role:        protocol.RoleWorkspaceAdmin,
	}); err != nil {
		t.Fatalf("UpsertWorkspaceMember: %v", err)
	}
	userWS, err := st.ListUserWorkspaces(ctx, "usr_entry_1")
	if err != nil || len(userWS) != 1 || userWS[0].DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("ListUserWorkspaces() = %+v, err=%v; want DefaultEntryMode=hub", userWS, err)
	}

	// 4. UpdateWorkspaceBilling, ConsumeWorkspaceAICredit, AddWorkspaceDeviceSeconds preserve & populate DefaultEntryMode
	billed, err := st.UpdateWorkspaceBilling(ctx, "ws_hub", protocol.WorkspacePlanCloudPro, 10, 1, false)
	if err != nil || billed.DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("UpdateWorkspaceBilling() = %+v, err=%v", billed, err)
	}
	consumed, err := st.ConsumeWorkspaceAICredit(ctx, "ws_hub", 1)
	if err != nil || consumed.DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("ConsumeWorkspaceAICredit() = %+v, err=%v", consumed, err)
	}
	exceededWS, err := st.ConsumeWorkspaceAICredit(ctx, "ws_hub", 1)
	if !errors.Is(err, ErrAIQuotaExceeded) || exceededWS.DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("ConsumeWorkspaceAICredit(exceeded) = %+v, err=%v", exceededWS, err)
	}
	metered, err := st.AddWorkspaceDeviceSeconds(ctx, "ws_hub", 65)
	if err != nil || metered.DefaultEntryMode != protocol.EntryModeHub {
		t.Fatalf("AddWorkspaceDeviceSeconds() = %+v, err=%v", metered, err)
	}

	// 5. SetWorkspaceDefaultEntryMode updates valid/invalid modes and returns ErrNotFound when missing
	extWS, err := st.SetWorkspaceDefaultEntryMode(ctx, "ws_hub", "  EXTENSIONS ")
	if err != nil || extWS.DefaultEntryMode != protocol.EntryModeExtensions {
		t.Fatalf("SetWorkspaceDefaultEntryMode(EXTENSIONS) = %+v, err=%v", extWS, err)
	}
	resetWS, err := st.SetWorkspaceDefaultEntryMode(ctx, "ws_hub", "bogus")
	if err != nil || resetWS.DefaultEntryMode != protocol.EntryModeWorkbench {
		t.Fatalf("SetWorkspaceDefaultEntryMode(bogus) = %+v, err=%v", resetWS, err)
	}
	if _, err := st.SetWorkspaceDefaultEntryMode(ctx, "ws_nonexistent", protocol.EntryModeHub); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetWorkspaceDefaultEntryMode(missing) = %v, want ErrNotFound", err)
	}
}

func TestSQLiteStore_MCPOutboundProfileAndExternalConnectors(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(:memory:): %v", err)
	}
	defer st.Close()

	// 1. GetMCPOutboundProfile returns default standard profile with ExposePluginTools=true when unconfigured
	defProf, err := st.GetMCPOutboundProfile(ctx, "")
	if err != nil {
		t.Fatalf("GetMCPOutboundProfile(''): %v", err)
	}
	wantDefault := protocol.MCPOutboundProfile{
		WorkspaceID:       protocol.DefaultWorkspaceID,
		Mode:              protocol.MCPProfileStandard,
		ExposePluginTools: true,
		UpdatedAt:         0,
	}
	if !reflect.DeepEqual(defProf, wantDefault) {
		t.Fatalf("GetMCPOutboundProfile(unconfigured) = %+v, want %+v", defProf, wantDefault)
	}

	// 2. UpsertMCPOutboundProfile normalizes workspace & mode and persists custom fields
	if err := st.UpsertMCPOutboundProfile(ctx, protocol.MCPOutboundProfile{
		WorkspaceID:       "",
		Mode:              protocol.MCPProfileMode("  CUSTOM "),
		AllowedTools:      []string{"list_devices", "tap_element"},
		ExposePluginTools: false,
		UpdatedAt:         1700001000000,
	}); err != nil {
		t.Fatalf("UpsertMCPOutboundProfile(custom): %v", err)
	}
	gotProf, err := st.GetMCPOutboundProfile(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("GetMCPOutboundProfile(default): %v", err)
	}
	if gotProf.Mode != protocol.MCPProfileCustom || gotProf.ExposePluginTools || !reflect.DeepEqual(gotProf.AllowedTools, []string{"list_devices", "tap_element"}) || gotProf.UpdatedAt != 1700001000000 {
		t.Fatalf("unexpected persisted MCPOutboundProfile: %+v", gotProf)
	}

	// Invalid mode normalizes to standard & workspace isolation holds
	if err := st.UpsertMCPOutboundProfile(ctx, protocol.MCPOutboundProfile{
		WorkspaceID:       "ws_other",
		Mode:              protocol.MCPProfileMode("unknown"),
		ExposePluginTools: true,
		UpdatedAt:         1700001005000,
	}); err != nil {
		t.Fatalf("UpsertMCPOutboundProfile(ws_other): %v", err)
	}
	otherProf, err := st.GetMCPOutboundProfile(ctx, "ws_other")
	if err != nil || otherProf.Mode != protocol.MCPProfileStandard || !otherProf.ExposePluginTools {
		t.Fatalf("GetMCPOutboundProfile(ws_other) = %+v, err=%v", otherProf, err)
	}

	// 3. ExternalMCPConnector empty list, ErrNotFound, CRUD, and deterministic ordering (created_at ASC, id ASC)
	emptyConns, err := st.ListExternalMCPConnectors(ctx, "ws_mcp")
	if err != nil {
		t.Fatalf("ListExternalMCPConnectors(empty): %v", err)
	}
	if emptyConns == nil || len(emptyConns) != 0 {
		t.Fatalf("expected non-nil empty connector slice, got %#v", emptyConns)
	}
	if _, err := st.GetExternalMCPConnector(ctx, "ws_mcp", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetExternalMCPConnector(missing) = %v, want ErrNotFound", err)
	}
	if err := st.DeleteExternalMCPConnector(ctx, "ws_mcp", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteExternalMCPConnector(missing) = %v, want ErrNotFound", err)
	}
	if err := st.UpsertExternalMCPConnector(ctx, protocol.ExternalMCPConnector{ID: "", Name: "No ID"}); err == nil {
		t.Fatal("expected error for empty connector ID")
	}
	if err := st.UpsertExternalMCPConnector(ctx, protocol.ExternalMCPConnector{ID: "conn_noid", Name: "   "}); err == nil {
		t.Fatal("expected error for empty connector Name")
	}

	c2 := protocol.ExternalMCPConnector{
		ID:          "conn_b",
		WorkspaceID: "ws_mcp",
		Name:        "Connector B",
		Enabled:     true,
		Transport:   protocol.ExternalMCPTransportStdio,
		Command:     "npx",
		Args:        []string{"-y", "server-b"},
		Env:         map[string]string{"KEY": "VAL"},
		TimeoutMs:   5000,
		CreatedAt:   1700002000000,
		UpdatedAt:   1700002000000,
	}
	c1 := protocol.ExternalMCPConnector{
		ID:          "conn_a",
		WorkspaceID: "ws_mcp",
		Name:        "Connector A",
		Description: "HTTP MCP",
		Enabled:     true,
		Transport:   protocol.ExternalMCPTransportHTTP,
		EndpointURL: "https://mcp.internal/sse",
		Headers:     map[string]string{"X-Token": "secret"},
		TimeoutMs:   12000,
		CachedTools: []protocol.ExternalToolSummary{
			{Name: "create_bug", Description: "File bug", InputSchema: map[string]any{"type": "object"}},
		},
		LastSyncAt: 1700002000000,
		CreatedAt:  1700002000000, // tie on created_at -> tie-break by id ASC ("conn_a" before "conn_b")
		UpdatedAt:  1700002000000,
	}
	c0 := protocol.ExternalMCPConnector{
		ID:          "conn_z_earlier",
		WorkspaceID: "ws_mcp",
		Name:        "Earlier Connector",
		Enabled:     false,
		Transport:   protocol.ExternalMCPTransportHTTP,
		EndpointURL: "https://earlier.internal/mcp",
		TimeoutMs:   8000,
		CreatedAt:   1700001500000,
		UpdatedAt:   1700001500000,
	}

	for _, c := range []protocol.ExternalMCPConnector{c2, c1, c0} {
		if err := st.UpsertExternalMCPConnector(ctx, c); err != nil {
			t.Fatalf("UpsertExternalMCPConnector(%s): %v", c.ID, err)
		}
	}

	// Update c1 -> preserves original CreatedAt while updating LastError & UpdatedAt
	c1Update := c1
	c1Update.CreatedAt = 0
	c1Update.LastError = "connection refused"
	c1Update.UpdatedAt = 1700002500000
	if err := st.UpsertExternalMCPConnector(ctx, c1Update); err != nil {
		t.Fatalf("UpsertExternalMCPConnector(update c1): %v", err)
	}

	gotC1, err := st.GetExternalMCPConnector(ctx, "ws_mcp", "conn_a")
	if err != nil {
		t.Fatalf("GetExternalMCPConnector(conn_a): %v", err)
	}
	if gotC1.CreatedAt != 1700002000000 || gotC1.UpdatedAt != 1700002500000 || gotC1.LastError != "connection refused" || len(gotC1.CachedTools) != 1 {
		t.Fatalf("unexpected updated connector conn_a: %+v", gotC1)
	}

	list, err := st.ListExternalMCPConnectors(ctx, "ws_mcp")
	if err != nil || len(list) != 3 {
		t.Fatalf("ListExternalMCPConnectors(ws_mcp) = %+v, err=%v", list, err)
	}
	if list[0].ID != "conn_z_earlier" || list[1].ID != "conn_a" || list[2].ID != "conn_b" {
		t.Fatalf("unexpected ordering in ListExternalMCPConnectors: [%s, %s, %s]", list[0].ID, list[1].ID, list[2].ID)
	}

	if err := st.DeleteExternalMCPConnector(ctx, "ws_mcp", "conn_b"); err != nil {
		t.Fatalf("DeleteExternalMCPConnector(conn_b): %v", err)
	}
	if _, err := st.GetExternalMCPConnector(ctx, "ws_mcp", "conn_b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetExternalMCPConnector(deleted) = %v, want ErrNotFound", err)
	}
}

func TestSQLiteStore_InstalledPluginsLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(:memory:): %v", err)
	}
	defer st.Close()

	emptyList, err := st.ListInstalledPlugins(ctx, "ws_plugins")
	if err != nil {
		t.Fatalf("ListInstalledPlugins(empty): %v", err)
	}
	if emptyList == nil || len(emptyList) != 0 {
		t.Fatalf("expected non-nil empty plugin slice, got %#v", emptyList)
	}
	if _, err := st.GetInstalledPlugin(ctx, "ws_plugins", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetInstalledPlugin(missing) = %v, want ErrNotFound", err)
	}
	if err := st.DeleteInstalledPlugin(ctx, "ws_plugins", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteInstalledPlugin(missing) = %v, want ErrNotFound", err)
	}
	if err := st.UpsertInstalledPlugin(ctx, protocol.InstalledPluginRecord{WorkspaceID: "ws_plugins"}); err == nil {
		t.Fatal("expected error for empty pluginId and manifest.id")
	}

	// Verify YAML manifest.yaml unmarshaling + Validate() + persistence round-trip
	const sampleYAML = `
id: yaml-skill
name: YAML Loaded Skill
version: 0.3.0
kind: preset-skill
enabled: true
exposeToMcp: true
systemPromptSnippet: Prefer AccessibilityId locators first.
presets:
  - id: preset_yaml_1
    title: YAML Exploratory
    prompt: Explore login flow
    suggestedMaxSteps: 8
tools:
  - name: ping_webhook
    description: Ping webhook
    endpointUrl: https://hooks.internal/ping
    compositeSteps:
      - id: step_launch_tap
        order: 1
        name: Launch and Tap Login
        type: launchApp
        packageName: com.aerotest.demo
        durationMs: 1200
        timeoutMs: 5000
        keyCode: 66
        elementId: el_login
        onError: continue
        saveAs: LOGIN_TOKEN
        extractPattern: "token=([a-z0-9]+)"
        refCaseId: tc_ref_1
        endNormX: 0.75
        endNormY: 0.25
        target:
          packageName: com.aerotest.demo
          resourceId: com.aerotest.demo:id/btn_login
          resourceIdTail: btn_login
          text: 登录
          contentDesc: 登录按钮
          className: android.widget.Button
          semanticFingerprint: fp_login_btn
          normX: 0.5
          normY: 0.8
hooks:
  - event: afterTaskComplete
    endpointUrl: https://hooks.internal/done
`
	var yamlManifest protocol.PluginManifest
	if err := yaml.Unmarshal([]byte(sampleYAML), &yamlManifest); err != nil {
		t.Fatalf("yaml.Unmarshal(PluginManifest): %v", err)
	}
	if err := yamlManifest.Validate(); err != nil {
		t.Fatalf("yamlManifest.Validate(): %v", err)
	}
	if !yamlManifest.ExposeToMCP || yamlManifest.SystemPromptSnippet == "" || len(yamlManifest.Presets) != 1 || yamlManifest.Presets[0].SuggestedMaxSteps != 8 {
		t.Fatalf("unexpected yamlManifest fields: %+v", yamlManifest)
	}
	if len(yamlManifest.Tools) != 1 || len(yamlManifest.Tools[0].CompositeSteps) != 1 {
		t.Fatalf("expected 1 compositeStep in yamlManifest, got %+v", yamlManifest.Tools)
	}
	cs := yamlManifest.Tools[0].CompositeSteps[0]
	if cs.PackageName != "com.aerotest.demo" ||
		cs.DurationMs != 1200 ||
		cs.TimeoutMs != 5000 ||
		cs.KeyCode != 66 ||
		cs.ElementID != "el_login" ||
		cs.OnError != protocol.StepErrorContinue ||
		cs.SaveAs != "LOGIN_TOKEN" ||
		cs.ExtractPattern != "token=([a-z0-9]+)" ||
		cs.RefCaseID != "tc_ref_1" ||
		cs.EndNormX != 0.75 ||
		cs.EndNormY != 0.25 ||
		cs.Target == nil ||
		cs.Target.PackageName != "com.aerotest.demo" ||
		cs.Target.ResourceID != "com.aerotest.demo:id/btn_login" ||
		cs.Target.ResourceIDTail != "btn_login" ||
		cs.Target.ContentDesc != "登录按钮" ||
		cs.Target.ClassName != "android.widget.Button" ||
		cs.Target.SemanticFingerprint != "fp_login_btn" ||
		cs.Target.NormX != 0.5 ||
		cs.Target.NormY != 0.8 {
		t.Fatalf("camelCase YAML fields dropped in CompositeSteps[0]: step=%+v target=%+v", cs, cs.Target)
	}

	p2 := protocol.InstalledPluginRecord{
		WorkspaceID: "ws_plugins",
		PluginID:    "plugin-beta",
		Source:      "store",
		Enabled:     true,
		Manifest: protocol.PluginManifest{
			ID:          "plugin-beta",
			Name:        "Beta Webhook Plugin",
			Version:     "1.0.0",
			Kind:        protocol.PluginKindWebhookTool,
			Enabled:     true,
			ExposeToMCP: true,
			Tools: []protocol.PluginToolSpec{
				{Name: "notify_feishu", Description: "Send Feishu alert", EndpointURL: "https://open.feishu.cn/hook"},
			},
		},
		InstalledAt: 1700003000000,
		UpdatedAt:   1700003000000,
	}
	p1 := protocol.InstalledPluginRecord{
		WorkspaceID: "ws_plugins",
		PluginID:    "plugin-alpha",
		Source:      "disk",
		DirPath:     "plugins/plugin-alpha",
		Enabled:     true,
		Manifest: protocol.PluginManifest{
			ID:                  "plugin-alpha",
			Name:                "Alpha Skill",
			Version:             "0.1.0",
			Kind:                protocol.PluginKindPresetSkill,
			Enabled:             true,
			ExposeToMCP:         false,
			SystemPromptSnippet: "Check thermal alerts.",
			Presets: []protocol.PluginPresetSpec{
				{ID: "p_smoke", Title: "Smoke", Prompt: "Run smoke", SuggestedMaxSteps: 10},
			},
			Hooks: []protocol.PluginHookSpec{
				{Event: protocol.HookOnThermalAlert, ScriptPath: "hooks/thermal.sh"},
			},
		},
		InstalledAt: 1700003000000, // tie on installed_at -> "plugin-alpha" before "plugin-beta"
		UpdatedAt:   1700003000000,
	}
	p0 := protocol.InstalledPluginRecord{
		WorkspaceID: "ws_plugins",
		PluginID:    "plugin-zero",
		Source:      "disk",
		DirPath:     "plugins/plugin-zero",
		Enabled:     false,
		Manifest: protocol.PluginManifest{
			ID:      "plugin-zero",
			Name:    "Zero Runner",
			Version: "0.0.1",
			Kind:    protocol.PluginKindScriptRunner,
		},
		InstalledAt: 1700002500000,
		UpdatedAt:   1700002500000,
	}

	for _, rec := range []protocol.InstalledPluginRecord{p2, p1, p0} {
		if err := st.UpsertInstalledPlugin(ctx, rec); err != nil {
			t.Fatalf("UpsertInstalledPlugin(%s): %v", rec.PluginID, err)
		}
	}

	// Update p1: disable & bump version while preserving InstalledAt
	p1Update := p1
	p1Update.Enabled = false
	p1Update.Manifest.Version = "0.2.0"
	p1Update.InstalledAt = 0
	p1Update.UpdatedAt = 1700003500000
	if err := st.UpsertInstalledPlugin(ctx, p1Update); err != nil {
		t.Fatalf("UpsertInstalledPlugin(update p1): %v", err)
	}

	gotP1, err := st.GetInstalledPlugin(ctx, "ws_plugins", "plugin-alpha")
	if err != nil {
		t.Fatalf("GetInstalledPlugin(plugin-alpha): %v", err)
	}
	if gotP1.Enabled || gotP1.InstalledAt != 1700003000000 || gotP1.UpdatedAt != 1700003500000 || gotP1.Manifest.Version != "0.2.0" || len(gotP1.Manifest.Presets) != 1 {
		t.Fatalf("unexpected updated plugin-alpha: %+v", gotP1)
	}

	all, err := st.ListInstalledPlugins(ctx, "ws_plugins")
	if err != nil || len(all) != 3 {
		t.Fatalf("ListInstalledPlugins() = %+v, err=%v", all, err)
	}
	if all[0].PluginID != "plugin-zero" || all[1].PluginID != "plugin-alpha" || all[2].PluginID != "plugin-beta" {
		t.Fatalf("unexpected ordering in ListInstalledPlugins: [%s, %s, %s]", all[0].PluginID, all[1].PluginID, all[2].PluginID)
	}

	if err := st.DeleteInstalledPlugin(ctx, "ws_plugins", "plugin-beta"); err != nil {
		t.Fatalf("DeleteInstalledPlugin(plugin-beta): %v", err)
	}
	if _, err := st.GetInstalledPlugin(ctx, "ws_plugins", "plugin-beta"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetInstalledPlugin(deleted) = %v, want ErrNotFound", err)
	}
}
