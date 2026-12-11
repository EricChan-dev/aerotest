package protocol

import "strings"

const (
	// DefaultProjectID is auto-seeded in SQLite so automation elements and test cases work out of the box.
	DefaultProjectID   = "proj_default"
	DefaultProjectName = "默认测试项目"

	// CtrlAutomationAction executes a direct/headless automation action on any online Android or iOS device.
	CtrlAutomationAction ControlType = "device.automation.action"
)

// LocatorStrategy identifies how an automation step or saved element resolves a target UINode.
type LocatorStrategy string

const (
	LocatorID              LocatorStrategy = "id"
	LocatorAccessibilityID LocatorStrategy = "accessibilityId"
	LocatorText            LocatorStrategy = "text"
	LocatorXPath           LocatorStrategy = "xpath"
	LocatorSemantic        LocatorStrategy = "semantic"
	LocatorCoordinates     LocatorStrategy = "coordinates"
)

// SemanticTarget captures multi-attribute semantic identity + normalized [0..1] canvas coordinates
// for cross-ROM, cross-resolution element matching and 1-to-N multi-device sync.
type SemanticTarget struct {
	PackageName         string  `json:"packageName,omitempty" yaml:"packageName,omitempty"`
	ResourceID          string  `json:"resourceId,omitempty" yaml:"resourceId,omitempty"`
	ResourceIDTail      string  `json:"resourceIdTail,omitempty" yaml:"resourceIdTail,omitempty"`
	Text                string  `json:"text,omitempty" yaml:"text,omitempty"`
	ContentDesc         string  `json:"contentDesc,omitempty" yaml:"contentDesc,omitempty"`
	ClassName           string  `json:"className,omitempty" yaml:"className,omitempty"`
	SemanticFingerprint string  `json:"semanticFingerprint,omitempty" yaml:"semanticFingerprint,omitempty"`
	NormX               float64 `json:"normX,omitempty" yaml:"normX,omitempty"`
	NormY               float64 `json:"normY,omitempty" yaml:"normY,omitempty"`
}

// ExtractResourceIDTail extracts the suffix after ":id/" from an Android resource-id
// (e.g. "com.app.debug:id/btn_login" -> "btn_login"), or returns "" when ":id/" is absent.
func ExtractResourceIDTail(resourceID string) string {
	trimmed := strings.TrimSpace(resourceID)
	if idx := strings.Index(trimmed, ":id/"); idx >= 0 {
		return strings.TrimSpace(trimmed[idx+4:])
	}
	return ""
}

// SavedElement represents a reusable UI element persisted in a project's element library.
type SavedElement struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	ProjectID   string          `json:"projectId"`
	Name        string          `json:"name"`
	Platform    string          `json:"platform"`
	Strategy    LocatorStrategy `json:"strategy"`
	Selector    string          `json:"selector"`
	Semantic    SemanticTarget  `json:"semantic"`
	CreatedAt   int64           `json:"createdAt"`
	UpdatedAt   int64           `json:"updatedAt"`
}

// StepType enumerates supported automation playback actions and assertions.
type StepType string

const (
	StepTap                StepType = "tap"
	StepDoubleTap          StepType = "doubleTap"
	StepLongPress          StepType = "longPress"
	StepSwipe              StepType = "swipe"
	StepInputText          StepType = "inputText"
	StepClearText          StepType = "clearText"
	StepKeyEvent           StepType = "keyEvent"
	StepLaunchApp          StepType = "launchApp"
	StepStopApp            StepType = "stopApp"
	StepWaitMs             StepType = "waitMs"
	StepAssertExists       StepType = "assertExists"
	StepAssertTextContains StepType = "assertTextContains"
	StepScreenshot         StepType = "screenshot"
	StepExtractText        StepType = "extractText"
	StepIfExistsTap        StepType = "ifExistsTap"
	StepIncludeCase        StepType = "includeCase"
)

// StepErrorPolicy controls whether a step failure aborts the test case or continues execution.
type StepErrorPolicy string

const (
	StepErrorAbort    StepErrorPolicy = "abort"
	StepErrorContinue StepErrorPolicy = "continue"
)

// TestStep describes a single ordered step inside an automation TestCase.
type TestStep struct {
	ID             string          `json:"id" yaml:"id"`
	Order          int             `json:"order" yaml:"order"`
	Name           string          `json:"name" yaml:"name"`
	Type           StepType        `json:"type" yaml:"type"`
	Strategy       LocatorStrategy `json:"strategy,omitempty" yaml:"strategy,omitempty"`
	Selector       string          `json:"selector,omitempty" yaml:"selector,omitempty"`
	ElementID      string          `json:"elementId,omitempty" yaml:"elementId,omitempty"`
	Target         *SemanticTarget `json:"target,omitempty" yaml:"target,omitempty"`
	Text           string          `json:"text,omitempty" yaml:"text,omitempty"`
	KeyCode        int             `json:"keyCode,omitempty" yaml:"keyCode,omitempty"`
	PackageName    string          `json:"packageName,omitempty" yaml:"packageName,omitempty"`
	DurationMs     int             `json:"durationMs,omitempty" yaml:"durationMs,omitempty"`
	EndNormX       float64         `json:"endNormX,omitempty" yaml:"endNormX,omitempty"`
	EndNormY       float64         `json:"endNormY,omitempty" yaml:"endNormY,omitempty"`
	TimeoutMs      int             `json:"timeoutMs,omitempty" yaml:"timeoutMs,omitempty"`
	OnError        StepErrorPolicy `json:"onError,omitempty" yaml:"onError,omitempty"`
	SaveAs         string          `json:"saveAs,omitempty" yaml:"saveAs,omitempty"`
	ExtractPattern string          `json:"extractPattern,omitempty" yaml:"extractPattern,omitempty"`
	RefCaseID      string          `json:"refCaseId,omitempty" yaml:"refCaseId,omitempty"`
}

// TestCase describes an ordered automation test case scoped to a Workspace and Project.
type TestCase struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspaceId"`
	ProjectID   string     `json:"projectId"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Platform    string     `json:"platform"`
	Folder      string     `json:"folder,omitempty"`
	Priority    string     `json:"priority,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Steps       []TestStep `json:"steps"`
	CreatedAt   int64      `json:"createdAt"`
	UpdatedAt   int64      `json:"updatedAt"`
}

// PopupWatcherRule configures automatic dismissal of unexpected permission or promo dialogs during test runs.
type PopupWatcherRule struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MatchText string `json:"matchText"`
	Action    string `json:"action,omitempty"`
	Enabled   bool   `json:"enabled"`
}

// Project groups saved UI elements, test cases, test suites, and playback reports within a Workspace.
type Project struct {
	ID            string             `json:"id"`
	WorkspaceID   string             `json:"workspaceId"`
	Name          string             `json:"name"`
	Description   string             `json:"description"`
	Variables     map[string]string  `json:"variables,omitempty"`
	PopupWatchers []PopupWatcherRule `json:"popupWatchers,omitempty"`
	Archived      bool               `json:"archived,omitempty"`
	CreatedAt     int64              `json:"createdAt"`
	UpdatedAt     int64              `json:"updatedAt,omitempty"`
}

const (
	StepStatusPass    = "PASS"
	StepStatusFail    = "FAIL"
	StepStatusHealed  = "HEALED"
	StepStatusSkipped = "SKIPPED"

	TestRunStatusRunning = "RUNNING"
	TestRunStatusPassed  = "PASSED"
	TestRunStatusFailed  = "FAILED"
)

// StepRunResult records execution outcome, matched locator metadata, self-healing details, and optional screenshot.
type StepRunResult struct {
	StepID           string    `json:"stepId"`
	Order            int       `json:"order"`
	Name             string    `json:"name"`
	Type             StepType  `json:"type"`
	Status           string    `json:"status"`
	MatchedBy        string    `json:"matchedBy,omitempty"`
	ResolvedBounds   *UIBounds `json:"resolvedBounds,omitempty"`
	HealingReason    string    `json:"healingReason,omitempty"`
	Error            string    `json:"error,omitempty"`
	ScreenshotBase64 string    `json:"screenshotBase64,omitempty"`
	ExtractedVar     string    `json:"extractedVar,omitempty"`
	ExtractedValue   string    `json:"extractedValue,omitempty"`
	DismissedPopups  []string  `json:"dismissedPopups,omitempty"`
	DurationMs       int64     `json:"durationMs"`
}

// TestSuite groups ordered business cases with optional global setup/teardown cases and CI webhook trigger token.
type TestSuite struct {
	ID             string   `json:"id"`
	WorkspaceID    string   `json:"workspaceId"`
	ProjectID      string   `json:"projectId"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	SetupCaseID    string   `json:"setupCaseId,omitempty"`
	CaseIDs        []string `json:"caseIds"`
	TeardownCaseID string   `json:"teardownCaseId,omitempty"`
	WebhookToken   string   `json:"webhookToken,omitempty"`
	CreatedAt      int64    `json:"createdAt"`
	UpdatedAt      int64    `json:"updatedAt"`
}

// TestSuiteRun tracks an aggregated multi-device suite execution and references individual per-device TestRun IDs.
type TestSuiteRun struct {
	ID            string   `json:"id"`
	WorkspaceID   string   `json:"workspaceId"`
	ProjectID     string   `json:"projectId"`
	SuiteID       string   `json:"suiteId"`
	SuiteName     string   `json:"suiteName"`
	TriggerSource string   `json:"triggerSource"`
	DeviceSerials []string `json:"deviceSerials"`
	Status        string   `json:"status"`
	TotalRuns     int      `json:"totalRuns"`
	PassedRuns    int      `json:"passedRuns"`
	FailedRuns    int      `json:"failedRuns"`
	HealedSteps   int      `json:"healedSteps"`
	RunIDs        []string `json:"runIds"`
	StartedAt     int64    `json:"startedAt"`
	FinishedAt    int64    `json:"finishedAt"`
}

// ProjectBundle encapsulates a complete portable project export/import package (JSON or YAML).
type ProjectBundle struct {
	Version    string         `json:"version"`
	ExportedAt int64          `json:"exportedAt"`
	Project    Project        `json:"project"`
	Elements   []SavedElement `json:"elements"`
	Cases      []TestCase     `json:"cases"`
	Suites     []TestSuite    `json:"suites"`
}

// TestRun stores a per-device automation playback run and its step-level report.
type TestRun struct {
	ID           string          `json:"id"`
	WorkspaceID  string          `json:"workspaceId"`
	ProjectID    string          `json:"projectId"`
	CaseID       string          `json:"caseId"`
	CaseName     string          `json:"caseName"`
	DeviceSerial string          `json:"deviceSerial"`
	DeviceModel  string          `json:"deviceModel"`
	Status       string          `json:"status"`
	TotalSteps   int             `json:"totalSteps"`
	PassedSteps  int             `json:"passedSteps"`
	FailedSteps  int             `json:"failedSteps"`
	HealedSteps  int             `json:"healedSteps"`
	Steps        []StepRunResult `json:"steps"`
	AISummary    string          `json:"aiSummary,omitempty"`
	StartedAt    int64           `json:"startedAt"`
	FinishedAt   int64           `json:"finishedAt"`
}

const (
	AutomationActionTap        = "tap"
	AutomationActionDoubleTap  = "doubleTap"
	AutomationActionLongPress  = "longPress"
	AutomationActionSwipe      = "swipe"
	AutomationActionInputText  = "inputText"
	AutomationActionClearText  = "clearText"
	AutomationActionKeyEvent   = "keyEvent"
	AutomationActionScreenshot = "screenshot"
)

// AutomationActionPayload is sent from Server -> Agent via CtrlAutomationAction ("device.automation.action").
type AutomationActionPayload struct {
	Serial     string `json:"serial"`
	Action     string `json:"action"`
	X          int    `json:"x,omitempty"`
	Y          int    `json:"y,omitempty"`
	EndX       int    `json:"endX,omitempty"`
	EndY       int    `json:"endY,omitempty"`
	DurationMs int    `json:"durationMs,omitempty"`
	KeyCode    int    `json:"keyCode,omitempty"`
	Text       string `json:"text,omitempty"`
}

// AutomationActionResult is returned in ControlAckPayload.Data for CtrlAutomationAction.
type AutomationActionResult struct {
	ScreenshotBase64 string `json:"screenshotBase64,omitempty"`
}

// SyncGroup binds one Master device to N Follower devices for real-time semantic 1-to-N multi-device testing.
type SyncGroup struct {
	ID                 string   `json:"id"`
	WorkspaceID        string   `json:"workspaceId"`
	OwnerUserID        string   `json:"ownerUserId"`
	MasterSerial       string   `json:"masterSerial"`
	FollowerSerials    []string `json:"followerSerials"`
	CoordinateFallback bool     `json:"coordinateFallback"`
	CreatedAt          int64    `json:"createdAt"`
}

// SyncDispatchRequest broadcasts a semantic UI action or gesture from Master across all Followers in a SyncGroup.
type SyncDispatchRequest struct {
	Action     string          `json:"action"`
	Target     *SemanticTarget `json:"target,omitempty"`
	NormX      float64         `json:"normX,omitempty"`
	NormY      float64         `json:"normY,omitempty"`
	EndNormX   float64         `json:"endNormX,omitempty"`
	EndNormY   float64         `json:"endNormY,omitempty"`
	DurationMs int             `json:"durationMs,omitempty"`
	Text       string          `json:"text,omitempty"`
	KeyCode    int             `json:"keyCode,omitempty"`
}

const (
	SyncMatchedByResourceID         = "resourceId"
	SyncMatchedByResourceIDTail     = "resourceIdTail"
	SyncMatchedByText               = "text"
	SyncMatchedByContentDesc        = "contentDesc"
	SyncMatchedBySemantic           = "semantic"
	SyncMatchedByCoordinateFallback = "coordinateFallback"
	SyncMatchedByDirectAction       = "directAction"
	SyncMatchedByNotFound           = "notFound"
)

// FollowerSyncOutcome reports per-follower semantic resolution and execution telemetry for a SyncDispatchRequest.
type FollowerSyncOutcome struct {
	Serial      string `json:"serial"`
	OK          bool   `json:"ok"`
	MatchedBy   string `json:"matchedBy"`
	MatchedNode string `json:"matchedNode,omitempty"`
	ClickedX    int    `json:"clickedX,omitempty"`
	ClickedY    int    `json:"clickedY,omitempty"`
	LatencyMs   int64  `json:"latencyMs"`
	Error       string `json:"error,omitempty"`
}

const (
	UpdateComponentWeb          = "web"
	UpdateComponentAgent        = "agent"
	UpdateComponentScrcpyServer = "scrcpy-server"

	UpdateStateIdle        = "idle"
	UpdateStateChecking    = "checking"
	UpdateStateDownloading = "downloading"
	UpdateStateVerifying   = "verifying"
	UpdateStateReady       = "ready"
	UpdateStateFailed      = "failed"
)

// UpdateManifestItem describes a downloadable component artifact advertised by AEROTEST_UPDATE_FEED_URL.
type UpdateManifestItem struct {
	Component    string `json:"component"`
	Version      string `json:"version"`
	DownloadURL  string `json:"downloadUrl"`
	SHA256       string `json:"sha256"`
	ReleaseNotes string `json:"releaseNotes,omitempty"`
}

// UpdateStatus tracks live state and SHA-256 verification progress of the AeroTest hot updater.
type UpdateStatus struct {
	State       string `json:"state"`
	Component   string `json:"component,omitempty"`
	Version     string `json:"version,omitempty"`
	ProgressPct int    `json:"progressPct"`
	Message     string `json:"message,omitempty"`
	UpdatedAt   int64  `json:"updatedAt"`
}
