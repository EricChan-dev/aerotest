package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestSQLiteStore_AutomationCRUDAndDefaultProjectSeed(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "aerotest-auto.db")

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() error: %v", err)
	}
	defer st.Close()

	// 1. Default project "proj_default" ("默认测试项目") must be auto-seeded when empty
	projs, err := st.ListProjects(ctx, protocol.DefaultWorkspaceID)
	if err != nil {
		t.Fatalf("ListProjects() error: %v", err)
	}
	if len(projs) != 1 || projs[0].ID != protocol.DefaultProjectID || projs[0].Name != protocol.DefaultProjectName {
		t.Fatalf("expected auto-seeded proj_default, got: %+v", projs)
	}

	// Re-opening SQLite must remain idempotent and not duplicate proj_default
	_ = st.Close()
	st, err = OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("re-open OpenSQLite() error: %v", err)
	}
	defer st.Close()

	// Create custom project & verify workspace scoping
	if err := st.CreateProject(ctx, protocol.Project{
		ID:          "proj_checkout",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "结算专项测试",
		Description: "支付与购物车流程",
		CreatedAt:   1700000010000,
	}); err != nil {
		t.Fatalf("CreateProject() error: %v", err)
	}
	if err := st.CreateProject(ctx, protocol.Project{
		ID:          "proj_other_ws",
		WorkspaceID: "ws_team_b",
		Name:        "Team B Project",
	}); err != nil {
		t.Fatalf("CreateProject(ws_team_b) error: %v", err)
	}

	projs, err = st.ListProjects(ctx, protocol.DefaultWorkspaceID)
	if err != nil || len(projs) != 2 {
		t.Fatalf("ListProjects(default) = %+v, err=%v; want 2 projects", projs, err)
	}

	// 2. Elements CRUD
	el := protocol.SavedElement{
		ID:          "el_login_btn",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   "proj_checkout",
		Name:        "登录提交按钮",
		Platform:    protocol.PlatformAndroid,
		Strategy:    protocol.LocatorSemantic,
		Selector:    "com.shop.app:id/btn_login",
		Semantic: protocol.SemanticTarget{
			PackageName:    "com.shop.app",
			ResourceID:     "com.shop.app:id/btn_login",
			ResourceIDTail: "btn_login",
			Text:           "登录",
			ClassName:      "android.widget.Button",
			NormX:          0.5,
			NormY:          0.75,
		},
		CreatedAt: 1700000020000,
		UpdatedAt: 1700000020000,
	}
	if err := st.UpsertElement(ctx, el); err != nil {
		t.Fatalf("UpsertElement() error: %v", err)
	}
	el.Name = "登录主按钮 v2"
	el.UpdatedAt = 1700000025000
	if err := st.UpsertElement(ctx, el); err != nil {
		t.Fatalf("UpsertElement(update) error: %v", err)
	}

	gotEl, err := st.GetElement(ctx, protocol.DefaultWorkspaceID, "el_login_btn")
	if err != nil {
		t.Fatalf("GetElement() error: %v", err)
	}
	if gotEl.Name != "登录主按钮 v2" || gotEl.CreatedAt != 1700000020000 || gotEl.Semantic.ResourceIDTail != "btn_login" {
		t.Fatalf("unexpected GetElement(): %+v", gotEl)
	}

	elList, err := st.ListElements(ctx, protocol.DefaultWorkspaceID, "proj_checkout")
	if err != nil || len(elList) != 1 {
		t.Fatalf("ListElements(proj_checkout) = %+v, err=%v", elList, err)
	}
	if err := st.DeleteElement(ctx, "ws_team_b", "el_login_btn"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace DeleteElement() = %v, want ErrNotFound", err)
	}
	if err := st.DeleteElement(ctx, protocol.DefaultWorkspaceID, "el_login_btn"); err != nil {
		t.Fatalf("DeleteElement() error: %v", err)
	}
	if _, err := st.GetElement(ctx, protocol.DefaultWorkspaceID, "el_login_btn"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetElement(deleted) = %v, want ErrNotFound", err)
	}

	// 3. TestCases CRUD
	tc := protocol.TestCase{
		ID:          "tc_wakeup_1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   "proj_checkout",
		Name:        "唤醒与首页校验",
		Description: "验证真机唤醒及根视图存在",
		Platform:    protocol.PlatformAndroid,
		Steps: []protocol.TestStep{
			{ID: "s1", Order: 1, Name: "Wakeup", Type: protocol.StepKeyEvent, KeyCode: 224},
			{ID: "s2", Order: 2, Name: "Assert Root", Type: protocol.StepAssertExists, Strategy: protocol.LocatorXPath, Selector: "//android.widget.FrameLayout"},
		},
		CreatedAt: 1700000030000,
		UpdatedAt: 1700000030000,
	}
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatalf("CreateOrUpdateTestCase() error: %v", err)
	}
	tc.Description = "更新后的描述"
	tc.UpdatedAt = 1700000035000
	if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
		t.Fatalf("CreateOrUpdateTestCase(update) error: %v", err)
	}

	gotTC, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, "tc_wakeup_1")
	if err != nil {
		t.Fatalf("GetTestCase() error: %v", err)
	}
	if gotTC.Description != "更新后的描述" || gotTC.CreatedAt != 1700000030000 || len(gotTC.Steps) != 2 {
		t.Fatalf("unexpected GetTestCase(): %+v", gotTC)
	}

	tcList, err := st.ListTestCases(ctx, protocol.DefaultWorkspaceID, "proj_checkout")
	if err != nil || len(tcList) != 1 {
		t.Fatalf("ListTestCases() = %+v, err=%v", tcList, err)
	}

	// 4. TestRuns CRUD (including steps_result_json & ai_summary)
	run := protocol.TestRun{
		ID:           "run_001",
		WorkspaceID:  protocol.DefaultWorkspaceID,
		ProjectID:    "proj_checkout",
		CaseID:       "tc_wakeup_1",
		CaseName:     tc.Name,
		DeviceSerial: "Qin2Pro1911000823",
		DeviceModel:  "Qin 2 Pro",
		Status:       protocol.TestRunStatusRunning,
		TotalSteps:   2,
		Steps:        []protocol.StepRunResult{},
		StartedAt:    1700000040000,
	}
	if err := st.CreateTestRun(ctx, run); err != nil {
		t.Fatalf("CreateTestRun() error: %v", err)
	}

	run.Status = protocol.TestRunStatusPassed
	run.PassedSteps = 1
	run.HealedSteps = 1
	run.AISummary = "步骤 2 通过语义自愈成功匹配"
	run.FinishedAt = 1700000042500
	run.Steps = []protocol.StepRunResult{
		{StepID: "s1", Order: 1, Name: "Wakeup", Type: protocol.StepKeyEvent, Status: protocol.StepStatusPass, DurationMs: 120},
		{
			StepID:         "s2",
			Order:          2,
			Name:           "Assert Root",
			Type:           protocol.StepAssertExists,
			Status:         protocol.StepStatusHealed,
			MatchedBy:      "healed",
			HealingReason:  "AI matched root FrameLayout",
			ResolvedBounds: &protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
			DurationMs:     480,
		},
	}
	if err := st.UpdateTestRun(ctx, run); err != nil {
		t.Fatalf("UpdateTestRun() error: %v", err)
	}

	gotRun, err := st.GetTestRun(ctx, protocol.DefaultWorkspaceID, "run_001")
	if err != nil {
		t.Fatalf("GetTestRun() error: %v", err)
	}
	if gotRun.Status != protocol.TestRunStatusPassed || gotRun.HealedSteps != 1 || gotRun.AISummary != run.AISummary || len(gotRun.Steps) != 2 {
		t.Fatalf("unexpected GetTestRun(): %+v", gotRun)
	}

	runs, err := st.ListTestRuns(ctx, protocol.DefaultWorkspaceID, "tc_wakeup_1", 20)
	if err != nil || len(runs) != 1 || runs[0].ID != "run_001" {
		t.Fatalf("ListTestRuns() = %+v, err=%v", runs, err)
	}

	if err := st.DeleteTestCase(ctx, protocol.DefaultWorkspaceID, "tc_wakeup_1"); err != nil {
		t.Fatalf("DeleteTestCase() error: %v", err)
	}
	if _, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, "tc_wakeup_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetTestCase(deleted) = %v, want ErrNotFound", err)
	}
}

func TestSQLiteStore_V020Migrations_ProjectsSuitesCascadeDeleteAndHarmonyOSDevicePersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-upgrade.db")

	// 1. Simulate a pre-v0.2.0 SQLite database with legacy devices, projects, and test_cases schemas (missing v0.2.0 columns).
	rawSt, err := OpenSQLite(filepath.Join(t.TempDir(), "bootstrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = rawSt.Close()

	// Create legacy DB directly via sql.Open("sqlite", ...)
	legacyDB, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Drop tables and recreate strictly with v0.1.0 columns to prove ensureColumnExists migrates existing tables cleanly!
	for _, dropStmt := range []string{
		"DROP TABLE devices;",
		"DROP TABLE projects;",
		"DROP TABLE test_cases;",
		"DROP TABLE test_suites;",
		"DROP TABLE test_suite_runs;",
	} {
		if _, err := legacyDB.db.ExecContext(ctx, dropStmt); err != nil {
			t.Fatalf("drop %s: %v", dropStmt, err)
		}
	}
	v010DDL := `
	CREATE TABLE devices (
		serial TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL DEFAULT 'default',
		agent_id TEXT NOT NULL,
		alias TEXT NOT NULL DEFAULT '',
		brand TEXT NOT NULL,
		model TEXT NOT NULL,
		android_version TEXT NOT NULL,
		sdk_int INTEGER NOT NULL,
		abi TEXT NOT NULL,
		width INTEGER NOT NULL,
		height INTEGER NOT NULL,
		last_battery INTEGER NOT NULL,
		last_online_at INTEGER NOT NULL
	);
	CREATE TABLE projects (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL DEFAULT 'default',
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	);
	CREATE TABLE test_cases (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL DEFAULT 'default',
		project_id TEXT NOT NULL DEFAULT 'proj_default',
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		platform TEXT NOT NULL DEFAULT 'android',
		steps_json TEXT NOT NULL DEFAULT '[]',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);
	INSERT INTO projects (id, workspace_id, name, description, created_at)
	VALUES ('proj_default', 'default', '默认测试项目', 'v0.1.0 legacy', 1700000000000);
	INSERT INTO test_cases (id, workspace_id, project_id, name, description, platform, steps_json, created_at, updated_at)
	VALUES ('tc_legacy_1', 'default', 'proj_default', 'Legacy Case', 'from v0.1.0', 'android', '[]', 1700000001000, 1700000001000);
	`
	if _, err := legacyDB.db.ExecContext(ctx, v010DDL); err != nil {
		t.Fatalf("seed v0.1.0 schema: %v", err)
	}
	_ = legacyDB.Close()

	// Re-open via OpenSQLite -> must apply idempotent column & table migrations cleanly!
	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite(legacy-upgrade) error: %v", err)
	}
	defer st.Close()

	legacyTC, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, "tc_legacy_1")
	if err != nil {
		t.Fatalf("GetTestCase(tc_legacy_1) after migration: %v", err)
	}
	if legacyTC.Priority != "P1" || legacyTC.Folder != "" {
		t.Fatalf("expected migrated default Priority=P1 Folder='', got %+v", legacyTC)
	}

	// 2. Verify HarmonyOS NEXT & iOS device metadata survive server restarts cleanly
	harmonyDev := protocol.DeviceSnapshot{
		Serial:         "HM_MATE60_NEXT_001",
		WorkspaceID:    protocol.DefaultWorkspaceID,
		AgentID:        "agent-mac",
		Alias:          "鸿蒙纯血回归机",
		Platform:       protocol.PlatformHarmonyOS,
		ConnectionType: protocol.ConnectionUSB,
		Brand:          "HUAWEI",
		Model:          "Mate 60 Pro",
		OSVersion:      "HarmonyOS NEXT 5.0",
		ABI:            "arm64-v8a",
		Width:          1260,
		Height:         2720,
		Battery:        92,
		LastOnlineAt:   1700000050000,
	}
	iosDev := protocol.DeviceSnapshot{
		Serial:         "00008110-001122334455",
		WorkspaceID:    protocol.DefaultWorkspaceID,
		AgentID:        "agent-mac",
		Platform:       protocol.PlatformIOS,
		ConnectionType: protocol.ConnectionWiFi,
		WDAURL:         "http://192.168.1.50:8100",
		Brand:          "Apple",
		Model:          "iPhone 15 Pro",
		OSVersion:      "iOS 17.5",
		Width:          1179,
		Height:         2556,
		Battery:        88,
		LastOnlineAt:   1700000051000,
	}
	if err := st.UpsertDevice(ctx, harmonyDev); err != nil {
		t.Fatalf("UpsertDevice(harmonyos): %v", err)
	}
	if err := st.UpsertDevice(ctx, iosDev); err != nil {
		t.Fatalf("UpsertDevice(ios): %v", err)
	}
	_ = st.Close()

	st, err = OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("reopen OpenSQLite(): %v", err)
	}
	defer st.Close()

	devs, err := st.ListDevices(ctx, protocol.DefaultWorkspaceID)
	if err != nil || len(devs) != 2 {
		t.Fatalf("ListDevices() = %+v, err=%v; want 2", devs, err)
	}
	bySerial := map[string]protocol.DeviceSnapshot{devs[0].Serial: devs[0], devs[1].Serial: devs[1]}
	gotHM := bySerial["HM_MATE60_NEXT_001"]
	if gotHM.Platform != protocol.PlatformHarmonyOS || gotHM.OSVersion != "HarmonyOS NEXT 5.0" || !gotHM.IsHarmonyOS() {
		t.Fatalf("HarmonyOS device metadata lost across restart: %+v", gotHM)
	}
	gotIOS := bySerial["00008110-001122334455"]
	if gotIOS.Platform != protocol.PlatformIOS || gotIOS.ConnectionType != protocol.ConnectionWiFi ||
		gotIOS.WDAURL != "http://192.168.1.50:8100" || gotIOS.OSVersion != "iOS 17.5" {
		t.Fatalf("iOS device metadata lost across restart: %+v", gotIOS)
	}

	// 3. Project Variables, PopupWatchers, UpdateProject, and DeleteProject guards + cascade delete
	if err := st.DeleteProject(ctx, protocol.DefaultWorkspaceID, protocol.DefaultProjectID); !errors.Is(err, ErrCannotDeleteDefaultProject) {
		t.Fatalf("DeleteProject(proj_default) = %v, want ErrCannotDeleteDefaultProject", err)
	}

	proj := protocol.Project{
		ID:          "proj_v020",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Name:        "三端回归工程",
		Description: "含变量与弹窗规则",
		Variables:   map[string]string{"APP_PKG": "com.shop.app", "ENV": "staging"},
		PopupWatchers: []protocol.PopupWatcherRule{
			{ID: "pw_1", Name: "允许", MatchText: "允许", Enabled: true},
		},
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	proj.Variables["ENV"] = "prod"
	proj.Archived = true
	if err := st.UpdateProject(ctx, proj); err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	gotProj, err := st.GetProject(ctx, protocol.DefaultWorkspaceID, "proj_v020")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if !gotProj.Archived || gotProj.Variables["ENV"] != "prod" || len(gotProj.PopupWatchers) != 1 {
		t.Fatalf("unexpected GetProject after update: %+v", gotProj)
	}

	// Populate element, test case (with Folder/Priority/Tags), and test suite inside proj_v020
	if err := st.UpsertElement(ctx, protocol.SavedElement{
		ID:          "el_v020",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   "proj_v020",
		Name:        "提交按钮",
		Strategy:    protocol.LocatorID,
		Selector:    "com.shop.app:id/submit",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOrUpdateTestCase(ctx, protocol.TestCase{
		ID:          "tc_v020",
		WorkspaceID: protocol.DefaultWorkspaceID,
		ProjectID:   "proj_v020",
		Name:        "核心下单",
		Folder:      "交易链路/下单",
		Priority:    "P0",
		Tags:        []string{"冒烟", "三端通用"},
		Steps:       []protocol.TestStep{{ID: "s1", Order: 1, Name: "Tap", Type: protocol.StepTap, ElementID: "el_v020"}},
	}); err != nil {
		t.Fatal(err)
	}
	gotCase, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, "tc_v020")
	if err != nil || gotCase.Folder != "交易链路/下单" || gotCase.Priority != "P0" || len(gotCase.Tags) != 2 {
		t.Fatalf("unexpected enriched TestCase: %+v, err=%v", gotCase, err)
	}

	suite := protocol.TestSuite{
		ID:             "suite_v020",
		WorkspaceID:    protocol.DefaultWorkspaceID,
		ProjectID:      "proj_v020",
		Name:           "每日冒烟套件",
		Description:    "CI Webhook 触发套件",
		SetupCaseID:    "tc_v020",
		CaseIDs:        []string{"tc_v020"},
		TeardownCaseID: "",
		WebhookToken:   "0123456789abcdef0123456789abcdef",
	}
	if err := st.CreateOrUpdateTestSuite(ctx, suite); err != nil {
		t.Fatalf("CreateOrUpdateTestSuite: %v", err)
	}
	gotSuiteGlobal, err := st.GetTestSuiteByIDGlobal(ctx, "suite_v020")
	if err != nil || gotSuiteGlobal.WebhookToken != suite.WebhookToken {
		t.Fatalf("GetTestSuiteByIDGlobal = %+v, err=%v", gotSuiteGlobal, err)
	}
	if _, err := st.GetTestSuite(ctx, "ws_other", "suite_v020"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace GetTestSuite = %v, want ErrNotFound", err)
	}

	// TestSuiteRun lifecycle
	sr := protocol.TestSuiteRun{
		ID:            "srun_001",
		WorkspaceID:   protocol.DefaultWorkspaceID,
		ProjectID:     "proj_v020",
		SuiteID:       "suite_v020",
		SuiteName:     suite.Name,
		TriggerSource: "webhook",
		DeviceSerials: []string{"HM_MATE60_NEXT_001", "00008110-001122334455"},
		Status:        protocol.TestRunStatusRunning,
		StartedAt:     1700000060000,
	}
	if err := st.CreateTestSuiteRun(ctx, sr); err != nil {
		t.Fatalf("CreateTestSuiteRun: %v", err)
	}
	sr.Status = protocol.TestRunStatusPassed
	sr.TotalRuns = 2
	sr.PassedRuns = 2
	sr.HealedSteps = 1
	sr.RunIDs = []string{"run_a", "run_b"}
	sr.FinishedAt = 1700000065000
	if err := st.UpdateTestSuiteRun(ctx, sr); err != nil {
		t.Fatalf("UpdateTestSuiteRun: %v", err)
	}
	gotSR, err := st.GetTestSuiteRun(ctx, protocol.DefaultWorkspaceID, "srun_001")
	if err != nil || gotSR.Status != protocol.TestRunStatusPassed || len(gotSR.RunIDs) != 2 || gotSR.TriggerSource != "webhook" {
		t.Fatalf("GetTestSuiteRun = %+v, err=%v", gotSR, err)
	}
	srList, err := st.ListTestSuiteRuns(ctx, protocol.DefaultWorkspaceID, "proj_v020", "suite_v020", 10)
	if err != nil || len(srList) != 1 {
		t.Fatalf("ListTestSuiteRuns = %+v, err=%v", srList, err)
	}

	// Cascade delete custom project -> elements, test_cases, and test_suites in proj_v020 must all be deleted atomically!
	if err := st.DeleteProject(ctx, protocol.DefaultWorkspaceID, "proj_v020"); err != nil {
		t.Fatalf("DeleteProject(proj_v020): %v", err)
	}
	if _, err := st.GetProject(ctx, protocol.DefaultWorkspaceID, "proj_v020"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected deleted project ErrNotFound, got %v", err)
	}
	if _, err := st.GetElement(ctx, protocol.DefaultWorkspaceID, "el_v020"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected cascade-deleted element ErrNotFound, got %v", err)
	}
	if _, err := st.GetTestCase(ctx, protocol.DefaultWorkspaceID, "tc_v020"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected cascade-deleted test case ErrNotFound, got %v", err)
	}
	if _, err := st.GetTestSuite(ctx, protocol.DefaultWorkspaceID, "suite_v020"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected cascade-deleted test suite ErrNotFound, got %v", err)
	}
}
