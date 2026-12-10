package protocol

import (
	"encoding/json"
	"fmt"
	"regexp"
)

const (
	// M2 Server -> Agent request-response & stream control commands
	CtrlAppsList     ControlType = "device.apps.list"
	CtrlAppLaunch    ControlType = "device.apps.launch"
	CtrlAppStop      ControlType = "device.apps.stop"
	CtrlAppUninstall ControlType = "device.apps.uninstall"
	CtrlAppInstall   ControlType = "device.apps.install"
	CtrlUIDump       ControlType = "device.ui.dump"
	CtrlLogcatClear  ControlType = "device.logcat.clear"
	CtrlLogcatStart  ControlType = "device.logcat.start"
	CtrlShellStart   ControlType = "device.shell.start"
	CtrlStreamStop   ControlType = "device.stream.stop"
)

const (
	UIDumpSourceUIAutomator     = "uiautomator"
	UIDumpSourceDumpsysActivity = "dumpsys_activity"
)

var androidPackageNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$`)

// ValidatePackageName enforces a strict Android package identifier format and rejects any shell metacharacters.
func ValidatePackageName(pkg string) error {
	if !androidPackageNamePattern.MatchString(pkg) {
		return fmt.Errorf("invalid package name %q", pkg)
	}
	return nil
}

// NewControlAckData constructs a successful ControlAckPayload carrying JSON-encoded structured data.
func NewControlAckData(data any) (ControlAckPayload, error) {
	if data == nil {
		return ControlAckPayload{OK: true}, nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return ControlAckPayload{}, fmt.Errorf("marshal control ack data: %w", err)
	}
	return ControlAckPayload{
		OK:   true,
		Data: raw,
	}, nil
}

// DecodeControlAckData unmarshals structured JSON data carried inside ControlAckPayload.Data.
func DecodeControlAckData[T any](ack ControlAckPayload) (T, error) {
	var out T
	if len(ack.Data) == 0 {
		return out, fmt.Errorf("empty data in control ack")
	}
	if err := json.Unmarshal(ack.Data, &out); err != nil {
		return out, fmt.Errorf("decode control ack data: %w", err)
	}
	return out, nil
}

// AppPackageInfo describes an installed Android package and its live process state.
type AppPackageInfo struct {
	PackageName string `json:"packageName"`
	VersionName string `json:"versionName,omitempty"`
	IsSystem    bool   `json:"isSystem"`
	IsRunning   bool   `json:"isRunning"`
}

// UIBounds represents screen-space bounding coordinates [Left, Top][Right, Bottom] in physical pixels.
type UIBounds struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// UILocators holds multi-strategy element locators and a cross-device semantic fingerprint.
type UILocators struct {
	ByID                string `json:"byId,omitempty"`
	ByAccessibilityID   string `json:"byAccessibilityId,omitempty"`
	ByText              string `json:"byText,omitempty"`
	XPath               string `json:"xpath"`
	SemanticFingerprint string `json:"semanticFingerprint"`
}

// UINode represents a single Android View / AccessibilityNodeInfo in a dumped UI hierarchy tree.
type UINode struct {
	ID          string     `json:"id"`
	Index       int        `json:"index"`
	ClassName   string     `json:"className"`
	PackageName string     `json:"packageName"`
	ResourceID  string     `json:"resourceId"`
	Text        string     `json:"text"`
	ContentDesc string     `json:"contentDesc"`
	Checkable   bool       `json:"checkable"`
	Checked     bool       `json:"checked"`
	Clickable   bool       `json:"clickable"`
	Enabled     bool       `json:"enabled"`
	Focusable   bool       `json:"focusable"`
	Scrollable  bool       `json:"scrollable"`
	Selected    bool       `json:"selected"`
	Bounds      UIBounds   `json:"bounds"`
	Locators    UILocators `json:"locators"`
	Children    []UINode   `json:"children,omitempty"`
}

// UIHierarchyResult contains a complete device UI hierarchy snapshot and its capture metadata.
type UIHierarchyResult struct {
	Serial      string `json:"serial"`
	WindowTitle string `json:"windowTitle,omitempty"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	DumpSource  string `json:"dumpSource"`
	CapturedAt  int64  `json:"capturedAt"`
	Root        UINode `json:"root"`
}

type AppsListPayload struct {
	Serial        string `json:"serial"`
	IncludeSystem bool   `json:"includeSystem,omitempty"`
}

type AppPackagePayload struct {
	Serial      string `json:"serial"`
	PackageName string `json:"packageName"`
}

type AppInstallPayload struct {
	Serial     string `json:"serial"`
	FileName   string `json:"fileName,omitempty"`
	LocalPath  string `json:"localPath,omitempty"`
	TransferID string `json:"transferId,omitempty"`
}

type UIDumpPayload struct {
	Serial string `json:"serial"`
}

type LogcatClearPayload struct {
	Serial string `json:"serial"`
}

type LogcatStartPayload struct {
	StreamID   string `json:"streamId"`
	Serial     string `json:"serial"`
	FilterSpec string `json:"filterSpec,omitempty"`
}

type ShellStartPayload struct {
	StreamID string `json:"streamId"`
	Serial   string `json:"serial"`
}

type StreamStopPayload struct {
	StreamID string `json:"streamId"`
}
