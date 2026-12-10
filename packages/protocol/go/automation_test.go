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
