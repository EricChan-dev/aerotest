package protocol

import (
	"encoding/json"
	"testing"
)

func TestExtractResourceIDTail(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"com.app.debug:id/btn_login", "btn_login"},
		{"com.app.release:id/btn_login", "btn_login"},
		{"android:id/button1", "button1"},
		{"cell_wifi", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := ExtractResourceIDTail(tc.in); got != tc.want {
			t.Fatalf("ExtractResourceIDTail(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAutomationAndSyncProtocolModelsJSONRoundTrip(t *testing.T) {
	target := SemanticTarget{
		PackageName:         "com.aerotest.demo",
		ResourceID:          "com.aerotest.demo:id/btn_submit",
		ResourceIDTail:      "btn_submit",
		Text:                "确定",
		ContentDesc:         "提交按钮",
		ClassName:           "android.widget.Button",
		SemanticFingerprint: "com.aerotest.demo|com.aerotest.demo:id/btn_submit|android.widget.Button|确定",
		NormX:               0.5,
		NormY:               0.82,
	}

	tc := TestCase{
		ID:          "tc_login_1",
		WorkspaceID: DefaultWorkspaceID,
		ProjectID:   DefaultProjectID,
		Name:        "Login Smoke",
		Description: "Verify login button tap",
		Platform:    PlatformAndroid,
		Steps: []TestStep{
			{
				ID:        "step_1",
				Order:     1,
				Name:      "Tap Confirm",
				Type:      StepTap,
				Strategy:  LocatorSemantic,
				Target:    &target,
				TimeoutMs: 5000,
				OnError:   StepErrorAbort,
			},
		},
		CreatedAt: 1700000000000,
		UpdatedAt: 1700000005000,
	}

	raw, err := json.Marshal(tc)
	if err != nil {
		t.Fatalf("marshal TestCase: %v", err)
	}
	var decoded TestCase
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal TestCase: %v", err)
	}
	if decoded.ID != tc.ID || len(decoded.Steps) != 1 || decoded.Steps[0].Target == nil || decoded.Steps[0].Target.ResourceIDTail != "btn_submit" {
		t.Fatalf("unexpected decoded TestCase: %+v", decoded)
	}

	env, err := NewControlEnvelope(CtrlAutomationAction, "req_auto_1", 1700000010000, AutomationActionPayload{
		Serial:     "Qin2Pro1911000823",
		Action:     AutomationActionTap,
		X:          288,
		Y:          720,
		DurationMs: 50,
	})
	if err != nil {
		t.Fatalf("NewControlEnvelope(CtrlAutomationAction): %v", err)
	}
	pl, err := DecodeControlPayload[AutomationActionPayload](env)
	if err != nil {
		t.Fatalf("DecodeControlPayload[AutomationActionPayload]: %v", err)
	}
	if pl.Serial != "Qin2Pro1911000823" || pl.Action != AutomationActionTap || pl.X != 288 || pl.Y != 720 {
		t.Fatalf("unexpected AutomationActionPayload: %+v", pl)
	}

	ack, err := NewControlAckData(AutomationActionResult{ScreenshotBase64: "iVBORw0KGgo="})
	if err != nil {
		t.Fatalf("NewControlAckData: %v", err)
	}
	res, err := DecodeControlAckData[AutomationActionResult](ack)
	if err != nil || res.ScreenshotBase64 != "iVBORw0KGgo=" {
		t.Fatalf("DecodeControlAckData[AutomationActionResult] = %+v, err=%v", res, err)
	}
}

func TestV020SuiteWatcherVariablesAndProjectBundleRoundTrip(t *testing.T) {
	bundle := ProjectBundle{
		Version:    "0.2.0",
		ExportedAt: 1700000000000,
		Project: Project{
			ID:          "proj_hm_1",
			WorkspaceID: DefaultWorkspaceID,
			Name:        "三端冒烟工程",
			Description: "Android + iOS + HarmonyOS",
			Variables: map[string]string{
				"LOGIN_USER": "qa01",
			},
			PopupWatchers: []PopupWatcherRule{
				{ID: "pw_1", Name: "权限允许", MatchText: "允许", Action: "tap", Enabled: true},
			},
			Archived:  false,
			CreatedAt: 1700000000000,
			UpdatedAt: 1700000001000,
		},
		Cases: []TestCase{
			{
				ID:          "tc_sub",
				WorkspaceID: DefaultWorkspaceID,
				ProjectID:   "proj_hm_1",
				Name:        "订单提取",
				Platform:    PlatformHarmonyOS,
				Folder:      "核心链路/下单",
				Priority:    "P0",
				Tags:        []string{"冒烟", "三端通用"},
				Steps: []TestStep{
					{ID: "s1", Order: 1, Name: "可选消弹窗", Type: StepIfExistsTap, Strategy: LocatorText, Selector: "跳过"},
					{ID: "s2", Order: 2, Name: "公共登录", Type: StepIncludeCase, RefCaseID: "tc_login"},
					{ID: "s3", Order: 3, Name: "提取订单号", Type: StepExtractText, Strategy: LocatorID, Selector: "order_no", SaveAs: "orderId", ExtractPattern: `\d+`},
				},
			},
		},
		Suites: []TestSuite{
			{
				ID:             "suite_1",
				WorkspaceID:    DefaultWorkspaceID,
				ProjectID:      "proj_hm_1",
				Name:           "每日发版回归",
				Description:    "全量核心用例",
				SetupCaseID:    "tc_login",
				CaseIDs:        []string{"tc_sub"},
				TeardownCaseID: "tc_logout",
				WebhookToken:   "wh_secret_123",
				CreatedAt:      1700000000000,
				UpdatedAt:      1700000002000,
			},
		},
	}

	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal ProjectBundle: %v", err)
	}
	var got ProjectBundle
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal ProjectBundle: %v", err)
	}
	if got.Project.Variables["LOGIN_USER"] != "qa01" || len(got.Project.PopupWatchers) != 1 || got.Project.PopupWatchers[0].MatchText != "允许" {
		t.Fatalf("unexpected Project fields: %+v", got.Project)
	}
	if len(got.Cases) != 1 || got.Cases[0].Priority != "P0" || len(got.Cases[0].Steps) != 3 || got.Cases[0].Steps[2].SaveAs != "orderId" {
		t.Fatalf("unexpected TestCase fields: %+v", got.Cases)
	}
	if len(got.Suites) != 1 || got.Suites[0].WebhookToken != "wh_secret_123" || got.Suites[0].SetupCaseID != "tc_login" {
		t.Fatalf("unexpected TestSuite fields: %+v", got.Suites)
	}

	sr := StepRunResult{
		StepID:          "s3",
		Order:           3,
		Name:            "提取订单号",
		Type:            StepExtractText,
		Status:          StepStatusPass,
		ExtractedVar:    "orderId",
		ExtractedValue:  "202612110001",
		DismissedPopups: []string{"允许"},
	}
	srRaw, err := json.Marshal(sr)
	if err != nil {
		t.Fatalf("marshal StepRunResult: %v", err)
	}
	var gotSR StepRunResult
	if err := json.Unmarshal(srRaw, &gotSR); err != nil {
		t.Fatalf("unmarshal StepRunResult: %v", err)
	}
	if gotSR.ExtractedVar != "orderId" || gotSR.ExtractedValue != "202612110001" || len(gotSR.DismissedPopups) != 1 {
		t.Fatalf("unexpected StepRunResult: %+v", gotSR)
	}

	suiteRun := TestSuiteRun{
		ID:            "srun_1",
		WorkspaceID:   DefaultWorkspaceID,
		ProjectID:     "proj_hm_1",
		SuiteID:       "suite_1",
		SuiteName:     "每日发版回归",
		TriggerSource: "webhook",
		DeviceSerials: []string{"Qin2Pro1911000823", "FMR0224912000888"},
		Status:        TestRunStatusPassed,
		TotalRuns:     2,
		PassedRuns:    2,
		HealedSteps:   1,
		RunIDs:        []string{"run_1", "run_2"},
		StartedAt:     1700000010000,
		FinishedAt:    1700000020000,
	}
	srunRaw, err := json.Marshal(suiteRun)
	if err != nil {
		t.Fatalf("marshal TestSuiteRun: %v", err)
	}
	var gotSRun TestSuiteRun
	if err := json.Unmarshal(srunRaw, &gotSRun); err != nil {
		t.Fatalf("unmarshal TestSuiteRun: %v", err)
	}
	if gotSRun.SuiteID != "suite_1" || gotSRun.TotalRuns != 2 || len(gotSRun.DeviceSerials) != 2 {
		t.Fatalf("unexpected TestSuiteRun: %+v", gotSRun)
	}
}
