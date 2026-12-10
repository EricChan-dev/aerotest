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
