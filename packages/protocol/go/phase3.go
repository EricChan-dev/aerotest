package protocol

// --- Phase 3: AI Suite Contracts (Case Generation, Locator Self-Healing, Report Analysis, Log Diagnostics) ---

// AIProviderType enumerates supported BYOK and enterprise intranet LLM gateway providers.
type AIProviderType string

const (
	AIProviderOpenAI   AIProviderType = "openai"
	AIProviderDeepSeek AIProviderType = "deepseek"
	AIProviderQwen     AIProviderType = "qwen"
	AIProviderGemini   AIProviderType = "gemini"
	AIProviderCustom   AIProviderType = "custom"

	// AIClearAPIKeySentinel instructs PUT /api/v1/ai/config to clear the persisted API key.
	AIClearAPIKeySentinel = "__CLEAR__"

	AIEngineLLM               = "llm"
	AIEngineHeuristicDOM      = "heuristic_dom"
	AIEngineHeuristicRules    = "heuristic_rules"
	AIEngineHeuristicSelfHeal = "heuristic_self_heal"

	AILogSourceLogcat  = "logcat"
	AILogSourceSidecar = "sidecar"
	AILogSourceServer  = "server"
	AILogSourceTestRun = "test_run"

	AISeverityInfo     = "info"
	AISeverityWarning  = "warning"
	AISeverityCritical = "critical"
)

// AIConfig represents the workspace-scoped AI engine configuration (never exposing the raw API key).
type AIConfig struct {
	WorkspaceID       string         `json:"workspaceId"`
	Provider          AIProviderType `json:"provider"`
	BaseURL           string         `json:"baseUrl"`
	Model             string         `json:"model"`
	VisionModel       string         `json:"visionModel"`
	APIKeyMasked      string         `json:"apiKeyMasked"`
	HasAPIKey         bool           `json:"hasApiKey"`
	EnableSelfHealing bool           `json:"enableSelfHealing"`
	UpdatedAt         int64          `json:"updatedAt"`
}

// AIConfigUpdateRequest updates a workspace's AI provider, models, API key ("" keeps existing, "__CLEAR__" clears), and self-healing toggle.
type AIConfigUpdateRequest struct {
	Provider          AIProviderType `json:"provider"`
	BaseURL           string         `json:"baseUrl"`
	Model             string         `json:"model"`
	VisionModel       string         `json:"visionModel,omitempty"`
	APIKey            string         `json:"apiKey,omitempty"`
	EnableSelfHealing bool           `json:"enableSelfHealing"`
}

// AIGenerateCaseRequest generates a runnable TestCase from natural-language intent and optional live device UI hierarchy.
type AIGenerateCaseRequest struct {
	ProjectID string `json:"projectId,omitempty"`
	Name      string `json:"name,omitempty"`
	Prompt    string `json:"prompt"`
	Platform  string `json:"platform,omitempty"`
	Serial    string `json:"serial,omitempty"`
}

// AIGenerateCaseResponse returns the generated TestCase alongside the engine tier ("llm" | "heuristic_dom") and notes.
type AIGenerateCaseResponse struct {
	TestCase   TestCase `json:"testCase"`
	EngineUsed string   `json:"engineUsed"`
	Notes      string   `json:"notes"`
}

// AILogDiagnosisRequest submits raw device Logcat, desktop sidecar, server, or test run logs for AI root-cause diagnosis.
type AILogDiagnosisRequest struct {
	Source      string `json:"source"`
	DeviceModel string `json:"deviceModel,omitempty"`
	Logs        string `json:"logs"`
}

// AILogDiagnosisResponse returns structured root-cause analysis, severity, category, and actionable remediation steps.
type AILogDiagnosisResponse struct {
	Summary         string   `json:"summary"`
	RootCause       string   `json:"rootCause"`
	Severity        string   `json:"severity"`
	Category        string   `json:"category"`
	Recommendations []string `json:"recommendations"`
	EngineUsed      string   `json:"engineUsed"`
	AnalyzedAt      int64    `json:"analyzedAt"`
}

// AIRunAnalysisResponse returns deep root-cause diagnosis for an automation TestRun and persists AISummary on the run.
type AIRunAnalysisResponse struct {
	RunID           string   `json:"runId"`
	Summary         string   `json:"summary"`
	RootCause       string   `json:"rootCause"`
	Recommendations []string `json:"recommendations"`
	EngineUsed      string   `json:"engineUsed"`
}

// --- Phase 3: Enterprise Multi-Tenant RBAC, SSO, Approval, Audit, Watermark & Cloud Billing / WebRTC Contracts ---

const (
	WorkspacePlanCommunity  = "community"
	WorkspacePlanCloudPro   = "cloud_pro"
	WorkspacePlanEnterprise = "enterprise"

	SSOProtocolOIDC = "oidc"
	SSOProtocolLDAP = "ldap"

	ApprovalStatusPending  = "PENDING"
	ApprovalStatusApproved = "APPROVED"
	ApprovalStatusRejected = "REJECTED"
)

// WorkspaceInfo describes a multi-tenant workspace, its subscription plan, concurrency quota, and metered usage.
type WorkspaceInfo struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Plan              string `json:"plan"`
	DefaultEntryMode  string `json:"defaultEntryMode,omitempty"`
	MaxConcurrentRuns int    `json:"maxConcurrentRuns"`
	MonthlyAICredits  int    `json:"monthlyAiCredits"`
	UsedAICredits     int    `json:"usedAiCredits"`
	UsedDeviceMinutes int64  `json:"usedDeviceMinutes"`
	CreatedAt         int64  `json:"createdAt"`
}

// WorkspaceRole enumerates fine-grained enterprise RBAC roles within a workspace.
type WorkspaceRole string

const (
	RoleSuperAdmin     WorkspaceRole = "super_admin"
	RoleWorkspaceAdmin WorkspaceRole = "workspace_admin"
	RoleQAEngineer     WorkspaceRole = "qa_engineer"
	RoleDeveloper      WorkspaceRole = "developer"
	RoleViewer         WorkspaceRole = "viewer"
)

// WorkspaceMember binds a user to a workspace with an assigned WorkspaceRole.
type WorkspaceMember struct {
	WorkspaceID string        `json:"workspaceId"`
	UserID      string        `json:"userId"`
	Username    string        `json:"username"`
	Role        WorkspaceRole `json:"role"`
	AddedAt     int64         `json:"addedAt"`
}

// SSOConfig describes workspace-scoped OIDC or LDAP Single Sign-On configuration.
type SSOConfig struct {
	WorkspaceID     string        `json:"workspaceId"`
	Enabled         bool          `json:"enabled"`
	Protocol        string        `json:"protocol"`
	IssuerURL       string        `json:"issuerUrl"`
	ClientID        string        `json:"clientId"`
	HasClientSecret bool          `json:"hasClientSecret"`
	AllowedDomains  []string      `json:"allowedDomains"`
	DefaultRole     WorkspaceRole `json:"defaultRole"`
	UpdatedAt       int64         `json:"updatedAt"`
}

// DeviceApproval tracks a device borrow request and its approval lifecycle.
type DeviceApproval struct {
	ID              string `json:"id"`
	WorkspaceID     string `json:"workspaceId"`
	Serial          string `json:"serial"`
	RequesterUserID string `json:"requesterUserId"`
	RequesterName   string `json:"requesterName"`
	Reason          string `json:"reason"`
	DurationMinutes int    `json:"durationMinutes"`
	Status          string `json:"status"`
	ReviewerName    string `json:"reviewerName,omitempty"`
	ReviewedAt      int64  `json:"reviewedAt,omitempty"`
	ExpiresAt       int64  `json:"expiresAt,omitempty"`
	CreatedAt       int64  `json:"createdAt"`
}

// AuditLogEntry records an immutable enterprise security & operational audit event.
type AuditLogEntry struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ActorUserID string `json:"actorUserId"`
	ActorName   string `json:"actorName"`
	ActorRole   string `json:"actorRole"`
	Action      string `json:"action"`
	TargetType  string `json:"targetType"`
	TargetID    string `json:"targetId"`
	Detail      string `json:"detail"`
	RemoteIP    string `json:"remoteIp"`
	CreatedAt   int64  `json:"createdAt"`
}

// WatermarkPolicy configures dynamic anti-leakage overlay watermarks on remote device streams.
type WatermarkPolicy struct {
	WorkspaceID   string  `json:"workspaceId"`
	Enabled       bool    `json:"enabled"`
	ShowUsername  bool    `json:"showUsername"`
	ShowIP        bool    `json:"showIp"`
	ShowTimestamp bool    `json:"showTimestamp"`
	CustomText    string  `json:"customText"`
	Opacity       float64 `json:"opacity"`
}

// WebRTCICEServer represents a STUN or TURN ICE server entry returned during WebRTC signaling.
type WebRTCICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// WebRTCOfferRequest carries a browser RTCSessionDescriptionInit SDP offer to establish a P2P H.264 + DataChannel session.
type WebRTCOfferRequest struct {
	SDP  string `json:"sdp"`
	Type string `json:"type"`
}

// WebRTCAnswerResponse returns the server's SDP answer and STUN/TURN ICE server list.
type WebRTCAnswerResponse struct {
	SDP        string            `json:"sdp"`
	Type       string            `json:"type"`
	ICEServers []WebRTCICEServer `json:"iceServers"`
}
