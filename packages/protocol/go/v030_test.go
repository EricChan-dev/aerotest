package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeWorkspaceEntryMode(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", EntryModeWorkbench},
		{"   ", EntryModeWorkbench},
		{"workbench", EntryModeWorkbench},
		{"  WORKBENCH  ", EntryModeWorkbench},
		{"hub", EntryModeHub},
		{"  HuB\t", EntryModeHub},
		{"automation", EntryModeAutomation},
		{"AUTOMATION", EntryModeAutomation},
		{"extensions", EntryModeExtensions},
		{"  Extensions\n", EntryModeExtensions},
		{"unknown", EntryModeWorkbench},
		{"dashboard", EntryModeWorkbench},
	}

	for _, tc := range cases {
		if got := NormalizeWorkspaceEntryMode(tc.raw); got != tc.want {
			t.Fatalf("NormalizeWorkspaceEntryMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestWorkspaceInfo_DefaultEntryModeJSON(t *testing.T) {
	ws := WorkspaceInfo{
		ID:                "ws_1",
		Name:              "Core QA",
		Plan:              WorkspacePlanEnterprise,
		DefaultEntryMode:  EntryModeAutomation,
		MaxConcurrentRuns: 8,
		MonthlyAICredits:  1000,
		CreatedAt:         1700000000000,
	}
	raw, err := json.Marshal(ws)
	if err != nil {
		t.Fatalf("json.Marshal(WorkspaceInfo): %v", err)
	}
	if !strings.Contains(string(raw), `"defaultEntryMode":"automation"`) {
		t.Fatalf("expected defaultEntryMode in JSON, got %s", string(raw))
	}

	// omitempty when blank
	wsEmpty := ws
	wsEmpty.DefaultEntryMode = ""
	rawEmpty, err := json.Marshal(wsEmpty)
	if err != nil {
		t.Fatalf("json.Marshal(wsEmpty): %v", err)
	}
	if strings.Contains(string(rawEmpty), "defaultEntryMode") {
		t.Fatalf("expected defaultEntryMode omitted when empty, got %s", string(rawEmpty))
	}
}

func TestNormalizeMCPProfileMode(t *testing.T) {
	cases := []struct {
		raw  string
		want MCPProfileMode
	}{
		{"", MCPProfileStandard},
		{"   ", MCPProfileStandard},
		{"readonly", MCPProfileReadonly},
		{"  READONLY ", MCPProfileReadonly},
		{"standard", MCPProfileStandard},
		{"full", MCPProfileFull},
		{"  FuLl ", MCPProfileFull},
		{"custom", MCPProfileCustom},
		{"CUSTOM", MCPProfileCustom},
		{"invalid", MCPProfileStandard},
	}

	for _, tc := range cases {
		if got := NormalizeMCPProfileMode(tc.raw); got != tc.want {
			t.Fatalf("NormalizeMCPProfileMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestPluginManifest_Validate(t *testing.T) {
	validBase := PluginManifest{
		ID:          "crash-triage_v1",
		Name:        "Crash Triage Skill",
		Version:     "0.3.0",
		Author:      "AeroTest Team",
		Kind:        PluginKindScriptRunner,
		Description: "Collects ANR and tombstone diagnostics",
		Enabled:     true,
		ExposeToMCP: true,
		Presets: []PluginPresetSpec{
			{
				ID:                "preset_monkey",
				Title:             "Monkey Exploratory Walk",
				Prompt:            "Explore main tabs and watch for crashes",
				Category:          "stability",
				SuggestedMaxSteps: 20,
			},
		},
		Tools: []PluginToolSpec{
			{
				Name:        "collect_bugreport-1",
				Description: "Collect bugreport snippet",
				Runtime:     "python3",
				ScriptPath:  "scripts/collect.py",
			},
		},
		Hooks: []PluginHookSpec{
			{
				Event:      HookOnCrashDetected,
				Runtime:    "bash",
				ScriptPath: "hooks/on_crash.sh",
			},
			{
				Event:       HookAfterTaskComplete,
				EndpointURL: "https://hooks.example.internal/aerotest",
				Secret:      "sec_123",
			},
		},
	}

	if err := validBase.Validate(); err != nil {
		t.Fatalf("expected valid PluginManifest to pass Validate(), got: %v", err)
	}

	// Verify YAML struct tags exist on PluginManifest and nested specs
	manifestType := reflect.TypeOf(PluginManifest{})
	for _, fieldName := range []string{"ID", "Name", "Version", "Kind", "ExposeToMCP", "SystemPromptSnippet", "Presets", "Tools", "Hooks"} {
		f, ok := manifestType.FieldByName(fieldName)
		if !ok || f.Tag.Get("yaml") == "" {
			t.Fatalf("PluginManifest.%s missing yaml tag", fieldName)
		}
	}

	invalidCases := []struct {
		name   string
		mutate func(m *PluginManifest)
	}{
		{
			name:   "empty ID",
			mutate: func(m *PluginManifest) { m.ID = "" },
		},
		{
			name:   "single char ID too short",
			mutate: func(m *PluginManifest) { m.ID = "a" },
		},
		{
			name:   "64 char ID too long",
			mutate: func(m *PluginManifest) { m.ID = "a" + strings.Repeat("b", 63) },
		},
		{
			name:   "uppercase ID rejected",
			mutate: func(m *PluginManifest) { m.ID = "CrashTriage" },
		},
		{
			name:   "leading hyphen ID rejected",
			mutate: func(m *PluginManifest) { m.ID = "-crash" },
		},
		{
			name:   "empty Name",
			mutate: func(m *PluginManifest) { m.Name = "   " },
		},
		{
			name:   "invalid Kind",
			mutate: func(m *PluginManifest) { m.Kind = PluginKind("native-binary") },
		},
		{
			name: "invalid tool name starting with hyphen",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "-bad", Description: "bad"}}
			},
		},
		{
			name: "invalid tool name with dot",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "ns.tool", Description: "bad"}}
			},
		},
		{
			name: "tool name exceeding 64 chars",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t" + strings.Repeat("a", 64), Description: "bad"}}
			},
		},
		{
			name: "invalid hook event",
			mutate: func(m *PluginManifest) {
				m.Hooks = []PluginHookSpec{{Event: PluginHookEvent("onDeviceReboot")}}
			},
		},
		{
			name: "tool ScriptPath leading slash",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: "/etc/passwd"}}
			},
		},
		{
			name: "tool ScriptPath leading backslash",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: `\Windows\System32\cmd.exe`}}
			},
		},
		{
			name: "tool ScriptPath windows drive absolute",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: `C:\evil.bat`}}
			},
		},
		{
			name: "tool ScriptPath dotdot traversal",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: "scripts/../../escape.sh"}}
			},
		},
		{
			name: "hook ScriptPath backslash dotdot traversal",
			mutate: func(m *PluginManifest) {
				m.Hooks = []PluginHookSpec{{Event: HookOnStepError, ScriptPath: `hooks\..\escape.py`}}
			},
		},
		{
			name: "tool ScriptPath dot current directory rejected",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: "."}}
			},
		},
		{
			name: "tool ScriptPath dot-slash current directory rejected",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: "./"}}
			},
		},
		{
			name: "tool ScriptPath containing NUL byte rejected",
			mutate: func(m *PluginManifest) {
				m.Tools = []PluginToolSpec{{Name: "t1", Description: "d", ScriptPath: "run\x00.py"}}
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			cp := validBase
			cp.Tools = append([]PluginToolSpec(nil), validBase.Tools...)
			cp.Hooks = append([]PluginHookSpec(nil), validBase.Hooks...)
			tc.mutate(&cp)
			if err := cp.Validate(); err == nil {
				t.Fatalf("expected Validate() error for %s, got nil", tc.name)
			}
		})
	}
}

func TestV030Models_JSONRoundTrip(t *testing.T) {
	// 1. Outbound & Inbound MCP models
	profile := MCPOutboundProfile{
		WorkspaceID:       "ws_mcp",
		Mode:              MCPProfileCustom,
		AllowedTools:      []string{"list_devices", "dump_ui"},
		ExposePluginTools: true,
		UpdatedAt:         1700000500000,
	}
	profileRaw, err := json.Marshal(profile)
	if err != nil {
		t.Fatalf("Marshal MCPOutboundProfile: %v", err)
	}
	var gotProfile MCPOutboundProfile
	if err := json.Unmarshal(profileRaw, &gotProfile); err != nil {
		t.Fatalf("Unmarshal MCPOutboundProfile: %v", err)
	}
	if !reflect.DeepEqual(gotProfile, profile) {
		t.Fatalf("MCPOutboundProfile roundtrip mismatch: got %+v, want %+v", gotProfile, profile)
	}

	conn := ExternalMCPConnector{
		ID:          "conn_jira",
		WorkspaceID: "ws_mcp",
		Name:        "Jira Issue Tracker",
		Description: "File mobile crash tickets",
		Enabled:     true,
		Transport:   ExternalMCPTransportHTTP,
		EndpointURL: "https://mcp.example.internal/sse",
		Headers:     map[string]string{"Authorization": "Bearer tok"},
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-everything"},
		Env:         map[string]string{"NODE_ENV": "production"},
		TimeoutMs:   15000,
		CachedTools: []ExternalToolSummary{
			{
				Name:        "create_issue",
				Description: "Create Jira ticket",
				InputSchema: map[string]any{"type": "object"},
			},
		},
		LastSyncAt: 1700000501000,
		LastError:  "",
		CreatedAt:  1700000500000,
		UpdatedAt:  1700000501000,
	}
	connRaw, err := json.Marshal(conn)
	if err != nil {
		t.Fatalf("Marshal ExternalMCPConnector: %v", err)
	}
	var gotConn ExternalMCPConnector
	if err := json.Unmarshal(connRaw, &gotConn); err != nil {
		t.Fatalf("Unmarshal ExternalMCPConnector: %v", err)
	}
	if !reflect.DeepEqual(gotConn, conn) || ExternalMCPTransportStdio != "stdio" {
		t.Fatalf("ExternalMCPConnector roundtrip mismatch: got %+v, want %+v", gotConn, conn)
	}

	// 2. InstalledPluginRecord
	rec := InstalledPluginRecord{
		WorkspaceID: "ws_mcp",
		PluginID:    "login-helper",
		Source:      "store",
		DirPath:     "plugins/login-helper",
		Enabled:     true,
		Manifest: PluginManifest{
			ID:                  "login-helper",
			Name:                "Login Helper",
			Version:             "1.0.0",
			Kind:                PluginKindPresetSkill,
			Enabled:             true,
			ExposeToMCP:         false,
			SystemPromptSnippet: "Always handle OTP prompts via human takeover.",
			Hooks: []PluginHookSpec{
				{Event: HookOnTaskStart},
				{Event: HookOnThermalAlert},
			},
		},
		InstalledAt: 1700000600000,
		UpdatedAt:   1700000605000,
	}
	if err := rec.Manifest.Validate(); err != nil {
		t.Fatalf("InstalledPluginRecord manifest validate: %v", err)
	}
	recRaw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("Marshal InstalledPluginRecord: %v", err)
	}
	var gotRec InstalledPluginRecord
	if err := json.Unmarshal(recRaw, &gotRec); err != nil {
		t.Fatalf("Unmarshal InstalledPluginRecord: %v", err)
	}
	if !reflect.DeepEqual(gotRec, rec) || PluginKindWebhookTool != "webhook-tool" {
		t.Fatalf("InstalledPluginRecord roundtrip mismatch: got %+v, want %+v", gotRec, rec)
	}

	// 3. HarnessSession, HarnessPreset, HarnessStep, HarnessMessage & HarnessEvent
	statuses := []HarnessSessionStatus{
		HarnessStatusPending,
		HarnessStatusRunning,
		HarnessStatusWaitingHuman,
		HarnessStatusPaused,
		HarnessStatusCompleted,
		HarnessStatusFailed,
		HarnessStatusCancelled,
	}
	if len(statuses) != 7 {
		t.Fatalf("unexpected status count: %d", len(statuses))
	}

	preset := HarnessPreset{
		ID:                "preset_checkout",
		Title:             "Checkout Smoke",
		Description:       "Verify cart checkout",
		Prompt:            "Add first item to cart and proceed to payment",
		Category:          "e2e",
		SuggestedMaxSteps: 15,
		SourcePluginID:    "login-helper",
	}
	presetRaw, err := json.Marshal(preset)
	if err != nil {
		t.Fatalf("Marshal HarnessPreset: %v", err)
	}
	var gotPreset HarnessPreset
	if err := json.Unmarshal(presetRaw, &gotPreset); err != nil {
		t.Fatalf("Unmarshal HarnessPreset: %v", err)
	}
	if !reflect.DeepEqual(gotPreset, preset) {
		t.Fatalf("HarnessPreset mismatch: got %+v, want %+v", gotPreset, preset)
	}

	step := HarnessStep{
		Index:      1,
		Phase:      "act",
		Thought:    "Tap login button",
		ToolName:   "tap_element",
		ToolSource: "builtin",
		ToolInput:  map[string]any{"text": "登录"},
		ToolOutput: "ok",
		Status:     "PASS",
		RecordedStep: &TestStep{
			ID:       "st_rec_1",
			Order:    1,
			Name:     "Tap 登录",
			Type:     StepTap,
			Strategy: LocatorText,
			Selector: "登录",
		},
		StartedAt:  1700000700000,
		DurationMs: 320,
	}
	sess := HarnessSession{
		ID:               "hs_001",
		WorkspaceID:      "ws_mcp",
		ProjectID:        DefaultProjectID,
		PrimarySerial:    "PIXEL_8_PRO",
		SecondarySerials: []string{"IPHONE_15_PRO"},
		PresetID:         preset.ID,
		Goal:             preset.Prompt,
		Status:           HarnessStatusWaitingHuman,
		WaitReason:       "2FA SMS verification required",
		Summary:          "Reached OTP screen",
		MaxSteps:         15,
		CurrentStep:      1,
		PlannerMode:      "llm",
		Messages: []HarnessMessage{
			{Role: "user", Content: "Proceed after I type the code", Timestamp: 1700000701000},
		},
		Steps:          []HarnessStep{step},
		ExportedCaseID: "tc_exp_1",
		CreatedBy:      "usr_1",
		StartedAt:      1700000700000,
		UpdatedAt:      1700000702000,
		FinishedAt:     1700000705000,
	}
	ev := HarnessEvent{
		Seq:       42,
		Type:      "session.waiting_human",
		Timestamp: 1700000702000,
		Session:   &sess,
		Step:      &step,
		Message:   "Waiting for human takeover",
	}
	evRaw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("Marshal HarnessEvent: %v", err)
	}
	var gotEv HarnessEvent
	if err := json.Unmarshal(evRaw, &gotEv); err != nil {
		t.Fatalf("Unmarshal HarnessEvent: %v", err)
	}
	if !reflect.DeepEqual(gotEv, ev) {
		t.Fatalf("HarnessEvent roundtrip mismatch: got %+v, want %+v", gotEv, ev)
	}
}
