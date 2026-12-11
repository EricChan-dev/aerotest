package protocol_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestM2ControlAckDataRoundTrip(t *testing.T) {
	apps := []protocol.AppPackageInfo{
		{
			PackageName: "com.example.demo",
			VersionName: "2.4.1",
			IsSystem:    false,
			IsRunning:   true,
		},
		{
			PackageName: "com.android.settings",
			IsSystem:    true,
			IsRunning:   false,
		},
	}

	ack, err := protocol.NewControlAckData(apps)
	if err != nil {
		t.Fatalf("NewControlAckData failed: %v", err)
	}
	if !ack.OK || ack.Error != "" {
		t.Fatalf("unexpected ack status: %+v", ack)
	}

	env, err := protocol.NewControlEnvelope(protocol.CtrlAck, "req_apps_1", 1765363200000, ack)
	if err != nil {
		t.Fatalf("NewControlEnvelope failed: %v", err)
	}
	wire, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	// Verify omitempty on versionName when empty
	if strings.Contains(string(wire), `"versionName":""`) {
		t.Fatalf("expected empty versionName to be omitted, got %s", string(wire))
	}

	var decodedEnv protocol.ControlEnvelope
	if err := json.Unmarshal(wire, &decodedEnv); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	decodedAck, err := protocol.DecodeControlPayload[protocol.ControlAckPayload](decodedEnv)
	if err != nil {
		t.Fatalf("DecodeControlPayload failed: %v", err)
	}

	gotApps, err := protocol.DecodeControlAckData[[]protocol.AppPackageInfo](decodedAck)
	if err != nil {
		t.Fatalf("DecodeControlAckData failed: %v", err)
	}
	if len(gotApps) != 2 || gotApps[0] != apps[0] || gotApps[1] != apps[1] {
		t.Fatalf("decoded apps = %+v, want %+v", gotApps, apps)
	}
}

func TestM2UIHierarchyJSONContract(t *testing.T) {
	tree := protocol.UIHierarchyResult{
		Serial:      "Qin2Pro1911000823",
		WindowTitle: "com.duoqin.launcher/.activity.LauncherActivity",
		Width:       576,
		Height:      1440,
		DumpSource:  protocol.UIDumpSourceUIAutomator,
		CapturedAt:  1765363205000,
		Root: protocol.UINode{
			ID:          "0",
			Index:       0,
			ClassName:   "android.widget.FrameLayout",
			PackageName: "com.duoqin.launcher",
			Enabled:     true,
			Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
			Locators: protocol.UILocators{
				XPath:               "/hierarchy/android.widget.FrameLayout[1]",
				SemanticFingerprint: "com.duoqin.launcher||android.widget.FrameLayout|",
			},
			Children: []protocol.UINode{
				{
					ID:          "0.0",
					Index:       0,
					ClassName:   "android.widget.TextView",
					PackageName: "com.duoqin.launcher",
					ResourceID:  "com.duoqin.launcher:id/time",
					Text:        "10:31",
					ContentDesc: "Time display",
					Clickable:   true,
					Enabled:     true,
					Focusable:   true,
					Bounds:      protocol.UIBounds{Left: 30, Top: 221, Right: 317, Bottom: 328},
					Locators: protocol.UILocators{
						ByID:                "com.duoqin.launcher:id/time",
						ByAccessibilityID:   "Time display",
						ByText:              "10:31",
						XPath:               "//*[@resource-id='com.duoqin.launcher:id/time']",
						SemanticFingerprint: "com.duoqin.launcher|com.duoqin.launcher:id/time|android.widget.TextView|10:31",
					},
				},
			},
		},
	}

	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatalf("json.Marshal UIHierarchyResult failed: %v", err)
	}
	jsonStr := string(raw)
	for _, wantKey := range []string{
		`"serial":"Qin2Pro1911000823"`,
		`"dumpSource":"uiautomator"`,
		`"semanticFingerprint":"com.duoqin.launcher|com.duoqin.launcher:id/time|android.widget.TextView|10:31"`,
		`"byId":"com.duoqin.launcher:id/time"`,
		`"byAccessibilityId":"Time display"`,
		`"byText":"10:31"`,
		`"bounds":{"left":30,"top":221,"right":317,"bottom":328}`,
	} {
		if !strings.Contains(jsonStr, wantKey) {
			t.Fatalf("marshaled JSON missing %s: %s", wantKey, jsonStr)
		}
	}

	var decoded protocol.UIHierarchyResult
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal UIHierarchyResult failed: %v", err)
	}
	if decoded.Serial != tree.Serial || len(decoded.Root.Children) != 1 {
		t.Fatalf("unexpected decoded tree: %+v", decoded)
	}
	if decoded.Root.Children[0].Locators.XPath != tree.Root.Children[0].Locators.XPath {
		t.Fatalf("xpath mismatch: got %q, want %q", decoded.Root.Children[0].Locators.XPath, tree.Root.Children[0].Locators.XPath)
	}
}

func TestM2ControlTypesAndPayloads(t *testing.T) {
	cases := []struct {
		wantType string
		gotType  protocol.ControlType
		payload  any
	}{
		{"device.apps.list", protocol.CtrlAppsList, protocol.AppsListPayload{Serial: "S1", IncludeSystem: true}},
		{"device.apps.launch", protocol.CtrlAppLaunch, protocol.AppPackagePayload{Serial: "S1", PackageName: "com.demo.app"}},
		{"device.apps.stop", protocol.CtrlAppStop, protocol.AppPackagePayload{Serial: "S1", PackageName: "com.demo.app"}},
		{"device.apps.uninstall", protocol.CtrlAppUninstall, protocol.AppPackagePayload{Serial: "S1", PackageName: "com.demo.app"}},
		{"device.apps.install", protocol.CtrlAppInstall, protocol.AppInstallPayload{Serial: "S1", FileName: "a.apk", TransferID: "tr_1"}},
		{"device.ui.dump", protocol.CtrlUIDump, protocol.UIDumpPayload{Serial: "S1"}},
		{"device.logcat.clear", protocol.CtrlLogcatClear, protocol.LogcatClearPayload{Serial: "S1"}},
		{"device.logcat.start", protocol.CtrlLogcatStart, protocol.LogcatStartPayload{StreamID: "raw_logcat_1", Serial: "S1", FilterSpec: "*:E"}},
		{"device.shell.start", protocol.CtrlShellStart, protocol.ShellStartPayload{StreamID: "raw_shell_1", Serial: "S1"}},
		{"device.stream.stop", protocol.CtrlStreamStop, protocol.StreamStopPayload{StreamID: "raw_shell_1"}},
		{"device.file.push", protocol.CtrlFilePush, protocol.FilePushPayload{Serial: "S1", FileName: "demo.txt", TargetDir: "/sdcard/Download", DataBase64: "YWJj"}},
	}

	if protocol.UIDumpSourceHarmonyUITest != "harmony_uitest" {
		t.Fatalf("UIDumpSourceHarmonyUITest = %q, want harmony_uitest", protocol.UIDumpSourceHarmonyUITest)
	}
	pushAck, err := protocol.NewControlAckData(protocol.FilePushResult{RemotePath: "/sdcard/Download/demo.txt", SizeBytes: 3})
	if err != nil {
		t.Fatalf("NewControlAckData(FilePushResult): %v", err)
	}
	pushRes, err := protocol.DecodeControlAckData[protocol.FilePushResult](pushAck)
	if err != nil || pushRes.RemotePath != "/sdcard/Download/demo.txt" || pushRes.SizeBytes != 3 {
		t.Fatalf("DecodeControlAckData(FilePushResult) = %+v, err=%v", pushRes, err)
	}

	for _, tc := range cases {
		if string(tc.gotType) != tc.wantType {
			t.Fatalf("control type constant = %q, want %q", tc.gotType, tc.wantType)
		}
		env, err := protocol.NewControlEnvelope(tc.gotType, "req_m2", 1765363200000, tc.payload)
		if err != nil {
			t.Fatalf("NewControlEnvelope(%s) error: %v", tc.wantType, err)
		}
		if len(env.Payload) == 0 {
			t.Fatalf("expected non-empty payload for %s", tc.wantType)
		}
	}
}

func TestValidateLogcatFilterSpec(t *testing.T) {
	for _, blank := range []string{"", "   ", "\t  \t"} {
		got, err := protocol.ValidateLogcatFilterSpec(blank)
		if err != nil || got != nil {
			t.Fatalf("ValidateLogcatFilterSpec(%q) = (%v, %v), want (nil, nil)", blank, got, err)
		}
	}

	valid := []struct {
		spec string
		want []string
	}{
		{"*:E", []string{"*:E"}},
		{"  AeroTest:D   *:S \t", []string{"AeroTest:D", "*:S"}},
		{"my_tag.v2-core:v Other*:W", []string{"my_tag.v2-core:v", "Other*:W"}},
		{"Tag:*", []string{"Tag:*"}},
	}
	for _, tc := range valid {
		got, err := protocol.ValidateLogcatFilterSpec(tc.spec)
		if err != nil {
			t.Fatalf("ValidateLogcatFilterSpec(%q) unexpected error: %v", tc.spec, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("ValidateLogcatFilterSpec(%q) len = %d, want %d (%v)", tc.spec, len(got), len(tc.want), got)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("ValidateLogcatFilterSpec(%q)[%d] = %q, want %q", tc.spec, i, got[i], tc.want[i])
			}
		}
	}

	invalid := []string{
		"---:V\nid",
		"AeroTest:V\n",
		"AeroTest:V\rid",
		"-c:V",
		"-f:D",
		"AeroTest:D -c:V",
		";id",
		"$(id)",
		"`id`:V",
		"'AeroTest:D'",
		"AeroTest:Z",
		"AeroTest",
		":V",
	}
	for _, bad := range invalid {
		if got, err := protocol.ValidateLogcatFilterSpec(bad); err == nil {
			t.Fatalf("expected ValidateLogcatFilterSpec(%q) to fail, got tokens %v", bad, got)
		}
	}
}
