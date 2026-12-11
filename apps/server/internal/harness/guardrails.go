package harness

import (
	"fmt"
	"strings"
	"time"
)

const (
	DefaultMaxSteps    = 15
	MinMaxSteps        = 1
	MaxAllowedSteps    = 100
	DefaultStepTimeout = 25 * time.Second
	loopBreakThreshold = 3

	HumanGateReason = "检测到人机验证或生物识别界面，请人工在右侧真机画面完成后交回 Agent"
	HighRiskReason  = "命中高危操作安全护栏（支付/系统级变更），需人工确认或手动完成"
)

var humanGateKeywords = []string{
	"拖动滑块",
	"滑动验证",
	"安全验证",
	"图形验证码",
	"人脸识别",
	"刷脸验证",
	"captcha",
	"verify you are human",
	"face id",
}

var highRiskLabelKeywords = []string{
	"确认支付",
	"立即支付",
	"立即付款",
	"确认转账",
	"恢复出厂设置",
	"pay now",
	"confirm payment",
	"factory reset",
}

var systemPackagePrefixes = []string{
	"com.android.",
	"com.apple.",
	"com.ohos.",
}

// ClampMaxSteps normalizes maxSteps into [1, 100], defaulting to 15 when <= 0.
func ClampMaxSteps(v int) int {
	if v <= 0 {
		return DefaultMaxSteps
	}
	if v < MinMaxSteps {
		return MinMaxSteps
	}
	if v > MaxAllowedSteps {
		return MaxAllowedSteps
	}
	return v
}

// ClampStepTimeout normalizes per-step timeout, defaulting to 25s when <= 0.
func ClampStepTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultStepTimeout
	}
	return d
}

// DetectHumanGateScreen scans visible UI element texts and content descriptions for
// explicit CAPTCHA or biometric verification triggers.
func DetectHumanGateScreen(elements []CompactElement) (bool, string) {
	for _, el := range elements {
		if containsAnyKeyword(el.Text, humanGateKeywords) || containsAnyKeyword(el.ContentDesc, humanGateKeywords) {
			return true, HumanGateReason
		}
	}
	return false, ""
}

// CheckHighRiskAction blocks high-risk payment/destructive UI clicks and system package
// uninstalls so a human operator must confirm or perform them manually.
func CheckHighRiskAction(toolName string, toolInput map[string]any, targetElem *CompactElement) (bool, string) {
	if targetElem != nil {
		if containsAnyKeyword(targetElem.Text, highRiskLabelKeywords) ||
			containsAnyKeyword(targetElem.ContentDesc, highRiskLabelKeywords) {
			return true, HighRiskReason
		}
	}

	lowerTool := strings.ToLower(strings.TrimSpace(toolName))
	if len(toolInput) > 0 {
		for _, key := range []string{"text", "targetText", "label", "description"} {
			if raw, ok := toolInput[key]; ok {
				if containsAnyKeyword(fmt.Sprint(raw), highRiskLabelKeywords) {
					return true, HighRiskReason
				}
			}
		}

		if strings.Contains(lowerTool, "uninstall") {
			for _, key := range []string{"packageName", "package", "bundleId"} {
				if raw, ok := toolInput[key]; ok {
					pkg := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
					for _, pfx := range systemPackagePrefixes {
						if strings.HasPrefix(pkg, pfx) {
							return true, HighRiskReason
						}
					}
				}
			}
		}
	}

	return false, ""
}

// LoopTracker detects when the agent repeats the exact same action signature on an unchanged
// UI fingerprint for >= 3 consecutive steps.
type LoopTracker struct {
	lastAction      string
	lastFingerprint string
	streak          int
}

// NewLoopTracker constructs a fresh LoopTracker for a Harness session.
func NewLoopTracker() *LoopTracker {
	return &LoopTracker{}
}

// Record logs an (actionSignature, uiFingerprint) pair and returns (true, streak) when the
// identical pair has repeated >= 3 consecutive times.
func (l *LoopTracker) Record(actionSignature, uiFingerprint string) (bool, int) {
	sig := strings.TrimSpace(actionSignature)
	if sig == "" {
		l.Reset()
		return false, 0
	}
	if sig == l.lastAction && uiFingerprint == l.lastFingerprint {
		l.streak++
	} else {
		l.lastAction = sig
		l.lastFingerprint = uiFingerprint
		l.streak = 1
	}
	return l.streak >= loopBreakThreshold, l.streak
}

// Reset clears the consecutive repetition streak (e.g., after human takeover or steer).
func (l *LoopTracker) Reset() {
	l.lastAction = ""
	l.lastFingerprint = ""
	l.streak = 0
}

func containsAnyKeyword(text string, keywords []string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}
