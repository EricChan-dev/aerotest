package automation

import (
	"context"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestSyncGroupManager_HeterogeneousSemanticFanOutAndFallbackGuard(t *testing.T) {
	ctx := context.Background()
	ctrl := newMockDeviceController()

	// Master: Qin 2 Pro (576 x 1440)
	ctrl.devices["Qin2Pro_Master"] = protocol.DeviceSnapshot{
		Serial:      "Qin2Pro_Master",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Width:       576,
		Height:      1440,
		State:       protocol.DeviceStateBusy,
	}
	// Follower 1: 1080 x 2400 Android Flagship (release package with matching :id/btn_pay)
	ctrl.devices["Pixel8_F1"] = protocol.DeviceSnapshot{
		Serial:      "Pixel8_F1",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Width:       1080,
		Height:      2400,
		State:       protocol.DeviceStateIdle,
	}
	// Follower 2: 750 x 1334 iPhone (different ID, matching Text "立即支付")
	ctrl.devices["iPhone_F2"] = protocol.DeviceSnapshot{
		Serial:      "iPhone_F2",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Platform:    protocol.PlatformIOS,
		Width:       750,
		Height:      1334,
		State:       protocol.DeviceStateIdle,
	}
	// Follower 3: 1080 x 1920 device on a popup/different screen without "立即支付"
	ctrl.devices["Xiaomi_F3"] = protocol.DeviceSnapshot{
		Serial:      "Xiaomi_F3",
		WorkspaceID: protocol.DefaultWorkspaceID,
		Width:       1080,
		Height:      1920,
		State:       protocol.DeviceStateIdle,
	}

	ctrl.dumpFn = func(serial string, _ int) (protocol.UIHierarchyResult, error) {
		switch serial {
		case "Pixel8_F1":
			return protocol.UIHierarchyResult{
				Serial: serial,
				Width:  1080,
				Height: 2400,
				Root: protocol.UINode{
					ClassName: "android.widget.FrameLayout",
					Enabled:   true,
					Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
					Children: []protocol.UINode{
						{
							ClassName:  "android.widget.Button",
							ResourceID: "com.shop.release:id/btn_pay",
							Text:       "立即支付",
							Clickable:  true,
							Enabled:    true,
							Bounds:     protocol.UIBounds{Left: 140, Top: 1960, Right: 940, Bottom: 2120}, // center (540, 2040)
						},
					},
				},
			}, nil
		case "iPhone_F2":
			return protocol.UIHierarchyResult{
				Serial: serial,
				Width:  750,
				Height: 1334,
				Root: protocol.UINode{
					ClassName: "XCUIElementTypeApplication",
					Enabled:   true,
					Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 750, Bottom: 1334},
					Children: []protocol.UINode{
						{
							ClassName: "XCUIElementTypeButton",
							Text:      "立即支付",
							Clickable: true,
							Enabled:   true,
							Bounds:    protocol.UIBounds{Left: 50, Top: 1100, Right: 700, Bottom: 1200}, // center (375, 1150)
						},
					},
				},
			}, nil
		default:
			return protocol.UIHierarchyResult{
				Serial: serial,
				Width:  1080,
				Height: 1920,
				Root: protocol.UINode{
					ClassName: "android.widget.FrameLayout",
					Enabled:   true,
					Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 1920},
					Children: []protocol.UINode{
						{
							ClassName:  "android.widget.TextView",
							ResourceID: "com.android.systemui:id/alert",
							Text:       "电量不足",
							Enabled:    true,
							Bounds:     protocol.UIBounds{Left: 100, Top: 800, Right: 980, Bottom: 960},
						},
					},
				},
			}, nil
		}
	}

	mgr := NewSyncGroupManager(ctrl)

	// 1. Strict Semantic Mode (CoordinateFallback == false): Xiaomi_F3 must report "notFound" without blind mis-clicking!
	strictGrp, err := mgr.Create(
		protocol.DefaultWorkspaceID,
		"usr_alice",
		"Qin2Pro_Master",
		[]string{"Pixel8_F1", "iPhone_F2", "Xiaomi_F3"},
		false,
	)
	if err != nil {
		t.Fatalf("Create(strictGrp): %v", err)
	}

	target := &protocol.SemanticTarget{
		PackageName:    "com.shop.debug",
		ResourceID:     "com.shop.debug:id/btn_pay",
		ResourceIDTail: "btn_pay",
		Text:           "立即支付",
		ClassName:      "android.widget.Button",
		NormX:          0.50,
		NormY:          0.85,
	}
	outcomes, err := mgr.Dispatch(ctx, protocol.DefaultWorkspaceID, strictGrp.ID, protocol.SyncDispatchRequest{
		Action: protocol.AutomationActionTap,
		Target: target,
		NormX:  0.50,
		NormY:  0.85,
	})
	if err != nil || len(outcomes) != 3 {
		t.Fatalf("Dispatch(strict): outcomes=%+v err=%v", outcomes, err)
	}

	// Follower 1: matched by resourceIdTail -> (540, 2040)
	if !outcomes[0].OK || outcomes[0].MatchedBy != protocol.SyncMatchedByResourceIDTail || outcomes[0].ClickedX != 540 || outcomes[0].ClickedY != 2040 {
		t.Fatalf("unexpected Pixel8_F1 outcome: %+v", outcomes[0])
	}
	// Follower 2: matched by text -> (375, 1150)
	if !outcomes[1].OK || outcomes[1].MatchedBy != protocol.SyncMatchedByText || outcomes[1].ClickedX != 375 || outcomes[1].ClickedY != 1150 {
		t.Fatalf("unexpected iPhone_F2 outcome: %+v", outcomes[1])
	}
	// Follower 3: strictly blocked from blind mis-click -> notFound!
	if outcomes[2].OK || outcomes[2].MatchedBy != protocol.SyncMatchedByNotFound {
		t.Fatalf("expected Xiaomi_F3 notFound without blind click, got: %+v", outcomes[2])
	}
	if len(ctrl.actions["Xiaomi_F3"]) != 0 {
		t.Fatalf("expected zero physical clicks sent to Xiaomi_F3, got %+v", ctrl.actions["Xiaomi_F3"])
	}

	// 2. CoordinateFallback == true: Xiaomi_F3 falls back to scaled (0.50*1080, 0.85*1920) = (540, 1632)
	fbGrp, err := mgr.Create(protocol.DefaultWorkspaceID, "usr_alice", "Qin2Pro_Master", []string{"Xiaomi_F3"}, true)
	if err != nil {
		t.Fatal(err)
	}
	fbOut, err := mgr.Dispatch(ctx, protocol.DefaultWorkspaceID, fbGrp.ID, protocol.SyncDispatchRequest{
		Action: protocol.AutomationActionTap,
		Target: target,
		NormX:  0.50,
		NormY:  0.85,
	})
	if err != nil || len(fbOut) != 1 || !fbOut[0].OK || fbOut[0].MatchedBy != protocol.SyncMatchedByCoordinateFallback || fbOut[0].ClickedX != 540 || fbOut[0].ClickedY != 1632 {
		t.Fatalf("unexpected coordinateFallback outcome: %+v err=%v", fbOut, err)
	}

	// 3. Direct swipe / inputText / keyEvent fan-out
	swipeOut, err := mgr.Dispatch(ctx, protocol.DefaultWorkspaceID, strictGrp.ID, protocol.SyncDispatchRequest{
		Action:     protocol.AutomationActionSwipe,
		NormX:      0.5,
		NormY:      0.8,
		EndNormX:   0.5,
		EndNormY:   0.2,
		DurationMs: 300,
	})
	if err != nil || len(swipeOut) != 3 || !swipeOut[0].OK || swipeOut[0].MatchedBy != protocol.SyncMatchedByDirectAction {
		t.Fatalf("unexpected swipe fan-out outcomes: %+v err=%v", swipeOut, err)
	}

	if !mgr.Delete(protocol.DefaultWorkspaceID, strictGrp.ID) {
		t.Fatal("expected Delete(strictGrp) == true")
	}
	if _, ok := mgr.Get(protocol.DefaultWorkspaceID, strictGrp.ID); ok {
		t.Fatal("expected strictGrp deleted")
	}
}
