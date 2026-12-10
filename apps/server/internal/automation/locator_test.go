package automation

import (
	"context"
	"testing"

	"github.com/EricChan-dev/aerotest/apps/agent/pkg/agentcore"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestLocateNode_ConcatXPathAndHierarchicalWildcardXPath(t *testing.T) {
	root := protocol.UINode{
		ClassName:   "android.widget.FrameLayout",
		PackageName: "com.aerotest.demo",
		Enabled:     true,
		Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 576, Bottom: 1440},
		Children: []protocol.UINode{
			{
				ClassName:   "android.widget.TextView",
				PackageName: "com.aerotest.demo",
				ResourceID:  "com.aerotest.demo:id/tv_greeting",
				Text:        "Welcome",
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 24, Top: 60, Right: 552, Bottom: 120},
			},
			{
				ClassName:   "com.aerotest.demo.CustomCard$InnerView",
				PackageName: "com.aerotest.demo",
				Enabled:     true,
				Clickable:   true,
				Bounds:      protocol.UIBounds{Left: 24, Top: 140, Right: 552, Bottom: 260},
			},
			{
				ClassName:   "android.widget.TextView",
				PackageName: "com.aerotest.demo",
				Text:        "Don't have an account?",
				Enabled:     true,
				Clickable:   true,
				Bounds:      protocol.UIBounds{Left: 24, Top: 280, Right: 480, Bottom: 340},
			},
			{
				ClassName:   "android.widget.ImageButton",
				PackageName: "com.aerotest.demo",
				ContentDesc: "Bob's \"Settings\", Menu",
				Enabled:     true,
				Clickable:   true,
				Bounds:      protocol.UIBounds{Left: 500, Top: 60, Right: 560, Bottom: 120},
			},
		},
	}
	agentcore.PopulateNodeLocators(&root)

	tree := protocol.UIHierarchyResult{
		Serial: "Qin2Pro1911000823",
		Width:  576,
		Height: 1440,
		Root:   root,
	}

	// 1. Evaluate concat(...) XPath generated for single-quote text
	dontXPath := root.Children[2].Locators.XPath
	if dontXPath != `//android.widget.TextView[@text=concat('Don', "'", 't have an account?')]` {
		t.Fatalf("unexpected generated XPath: %s", dontXPath)
	}
	gotDont, matchedBy, err := LocateNode(tree, protocol.LocatorXPath, dontXPath, nil)
	if err != nil || gotDont == nil || gotDont.Text != "Don't have an account?" || matchedBy != "xpath" {
		t.Fatalf("LocateNode(concat text) = %+v, matchedBy=%q, err=%v", gotDont, matchedBy, err)
	}

	// 2. Evaluate concat(...) with embedded comma and double quotes in content-desc
	descXPath := root.Children[3].Locators.XPath
	gotDesc, _, err := LocateNode(tree, protocol.LocatorXPath, descXPath, nil)
	if err != nil || gotDesc == nil || gotDesc.ContentDesc != `Bob's "Settings", Menu` {
		t.Fatalf("LocateNode(concat content-desc %s) = %+v, err=%v", descXPath, gotDesc, err)
	}

	// 3. Evaluate hierarchical /hierarchy/android.widget.FrameLayout[1]/*[2] for inner class with '$'
	innerXPath := root.Children[1].Locators.XPath
	if innerXPath != "/hierarchy/android.widget.FrameLayout[1]/*[2]" {
		t.Fatalf("unexpected inner class XPath: %s", innerXPath)
	}
	gotInner, _, err := LocateNode(tree, protocol.LocatorXPath, innerXPath, nil)
	if err != nil || gotInner == nil || gotInner.ClassName != "com.aerotest.demo.CustomCard$InnerView" {
		t.Fatalf("LocateNode(hierarchical wildcard) = %+v, err=%v", gotInner, err)
	}

	// 4. Evaluate bare //android.widget.FrameLayout tag XPath
	gotRoot, _, err := LocateNode(tree, protocol.LocatorXPath, "//android.widget.FrameLayout", nil)
	if err != nil || gotRoot == nil || gotRoot.ClassName != "android.widget.FrameLayout" {
		t.Fatalf("LocateNode(//android.widget.FrameLayout) = %+v, err=%v", gotRoot, err)
	}

	// 5. Evaluate id (exact and tail), accessibilityId, and text strategies
	if n, by, err := LocateNode(tree, protocol.LocatorID, "tv_greeting", nil); err != nil || n == nil || by != "resourceIdTail" {
		t.Fatalf("LocateNode(id tail) = %+v, by=%q, err=%v", n, by, err)
	}
	if n, by, err := LocateNode(tree, protocol.LocatorAccessibilityID, `Bob's "Settings", Menu`, nil); err != nil || n == nil || by != "contentDesc" {
		t.Fatalf("LocateNode(accessibilityId) = %+v, by=%q, err=%v", n, by, err)
	}
	if n, by, err := LocateNode(tree, protocol.LocatorText, "Welcome", nil); err != nil || n == nil || by != "text" {
		t.Fatalf("LocateNode(text) = %+v, by=%q, err=%v", n, by, err)
	}
}

func TestFindBestSemanticMatch_CrossResolutionCrossPackageTieBreakAndLeafPromotion(t *testing.T) {
	// Master device: Qin 2 Pro (576 x 1440) running debug build com.shop.debug
	// Target 1: Login button at bottom-center (normX=0.50, normY=0.78)
	loginTarget := protocol.SemanticTarget{
		PackageName:    "com.shop.debug",
		ResourceID:     "com.shop.debug:id/btn_login",
		ResourceIDTail: "btn_login",
		Text:           "登录",
		ClassName:      "android.widget.Button",
		NormX:          0.50,
		NormY:          0.78,
	}

	// Follower device: Flagship 1080 x 2400 running release build com.shop.release
	// Where the button is rendered as a clickable FrameLayout wrapping a non-clickable leaf TextView!
	flagshipRoot := protocol.UINode{
		ClassName:   "android.widget.FrameLayout",
		PackageName: "com.shop.release",
		Enabled:     true,
		Bounds:      protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			// Non-clickable top title also saying "登录"
			{
				ClassName:   "android.widget.TextView",
				PackageName: "com.shop.release",
				ResourceID:  "com.shop.release:id/toolbar_title",
				Text:        "登录",
				Clickable:   false,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 420, Top: 96, Right: 660, Bottom: 168},
			},
			// Clickable container wrapping non-clickable leaf TextView with :id/btn_login
			{
				ClassName:   "android.widget.FrameLayout",
				PackageName: "com.shop.release",
				Clickable:   true,
				Enabled:     true,
				Bounds:      protocol.UIBounds{Left: 80, Top: 1800, Right: 1000, Bottom: 1960},
				Children: []protocol.UINode{
					{
						ClassName:   "android.widget.TextView",
						PackageName: "com.shop.release",
						ResourceID:  "com.shop.release:id/btn_login",
						Text:        "登录",
						Clickable:   false,
						Enabled:     true,
						Bounds:      protocol.UIBounds{Left: 460, Top: 1848, Right: 620, Bottom: 1912},
					},
				},
			},
		},
	}
	agentcore.PopulateNodeLocators(&flagshipRoot)

	matched, reason, score := FindBestSemanticMatch(flagshipRoot, loginTarget)
	if matched == nil {
		t.Fatal("expected semantic match on 1080x2400 flagship follower, got nil")
	}
	if reason != protocol.SyncMatchedByResourceIDTail {
		t.Fatalf("matched reason = %q, want %q (score=%.2f)", reason, protocol.SyncMatchedByResourceIDTail, score)
	}
	// Non-clickable leaf TextView must be promoted to its clickable parent container!
	if !matched.Clickable || matched.Bounds.Left != 80 || matched.Bounds.Top != 1800 {
		t.Fatalf("expected promotion to clickable parent container [80,1800][1000,1960], got %+v", matched)
	}

	// Tie-breaker test: Two identical "确定" buttons without resource-id (one in top bar, one in bottom dialog)
	dialogConfirmRoot := protocol.UINode{
		ClassName: "android.widget.FrameLayout",
		Enabled:   true,
		Bounds:    protocol.UIBounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []protocol.UINode{
			{
				ID:        "0.0",
				ClassName: "android.widget.Button",
				Text:      "确定",
				Clickable: true,
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 860, Top: 80, Right: 1040, Bottom: 160}, // norm ~(0.88, 0.05)
			},
			{
				ID:        "0.1",
				ClassName: "android.widget.Button",
				Text:      "确定",
				Clickable: true,
				Enabled:   true,
				Bounds:    protocol.UIBounds{Left: 620, Top: 1320, Right: 960, Bottom: 1460}, // norm ~(0.73, 0.58)
			},
		},
	}

	// Master Qin 2 Pro (576x1440) clicked bottom-right dialog "确定" at (420, 835) -> norm (0.729, 0.580)
	confirmTarget := protocol.SemanticTarget{
		Text:      "确定",
		ClassName: "android.widget.Button",
		NormX:     0.729,
		NormY:     0.580,
	}
	gotConfirm, confirmReason, confirmScore := FindBestSemanticMatch(dialogConfirmRoot, confirmTarget)
	if gotConfirm == nil || gotConfirm.Bounds.Top != 1320 || confirmReason != protocol.SyncMatchedByText {
		t.Fatalf("expected bottom dialog '确定' via spatial tie-breaker, got node=%+v reason=%q score=%.2f", gotConfirm, confirmReason, confirmScore)
	}

	// Threshold safety guard: completely absent element must return nil ("notFound") and score < 65
	missingNode, missingReason, missingScore := FindBestSemanticMatch(dialogConfirmRoot, protocol.SemanticTarget{
		ResourceID: "com.shop:id/non_existent_checkout",
		Text:       "立即支付",
		ClassName:  "android.widget.Button",
		NormX:      0.73,
		NormY:      0.58,
	})
	if missingNode != nil || missingReason != protocol.SyncMatchedByNotFound || missingScore >= 65 {
		t.Fatalf("expected nil/notFound (<65) for unrelated element, got node=%+v reason=%q score=%.2f", missingNode, missingReason, missingScore)
	}
}

type stubLocatorHealer struct {
	healedNode *protocol.UINode
	reason     string
}

func (h stubLocatorHealer) HealLocator(
	_ context.Context,
	_ protocol.TestStep,
	_ protocol.UIHierarchyResult,
	_ string,
) (*protocol.UINode, string, error) {
	return h.healedNode, h.reason, nil
}

func TestLocatorHealerInterfaceContract(t *testing.T) {
	want := &protocol.UINode{
		ID:        "0.2",
		ClassName: "android.widget.Button",
		Text:      "Sign In",
		Bounds:    protocol.UIBounds{Left: 40, Top: 600, Right: 536, Bottom: 700},
	}
	var healer LocatorHealer = stubLocatorHealer{
		healedNode: want,
		reason:     "AI visual-semantic match replaced renamed #btn_auth_v2",
	}
	got, reason, err := healer.HealLocator(
		context.Background(),
		protocol.TestStep{ID: "s1", Type: protocol.StepTap, Strategy: protocol.LocatorID, Selector: "btn_old"},
		protocol.UIHierarchyResult{Serial: "Qin2Pro1911000823"},
		"iVBORw0KGgo=",
	)
	if err != nil || got != want || reason == "" {
		t.Fatalf("unexpected HealLocator result: got=%+v reason=%q err=%v", got, reason, err)
	}
}
