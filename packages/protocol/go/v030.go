package protocol

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// --- AeroTest v0.3.0: Workspace Entry Mode, Bidirectional MCP, Pluggable Plugins & Agentic Harness ---

const (
	EntryModeWorkbench  = "workbench"
	EntryModeHub        = "hub"
	EntryModeAutomation = "automation"
	EntryModeExtensions = "extensions"
)

// NormalizeWorkspaceEntryMode trims and lowercases raw, returning one of the 4 valid
// workspace entry modes or defaulting to EntryModeWorkbench ("workbench").
func NormalizeWorkspaceEntryMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case EntryModeWorkbench:
		return EntryModeWorkbench
	case EntryModeHub:
		return EntryModeHub
	case EntryModeAutomation:
		return EntryModeAutomation
	case EntryModeExtensions:
		return EntryModeExtensions
	default:
		return EntryModeWorkbench
	}
}

// --- Outbound MCP Profile ---

// MCPProfileMode controls which AeroTest device/automation/plugin tools are exposed over outbound MCP.
type MCPProfileMode string

const (
	MCPProfileReadonly MCPProfileMode = "readonly"
	MCPProfileStandard MCPProfileMode = "standard"
	MCPProfileFull     MCPProfileMode = "full"
	MCPProfileCustom   MCPProfileMode = "custom"
)

// NormalizeMCPProfileMode trims and lowercases raw, returning MCPProfileStandard when empty or unrecognized.
func NormalizeMCPProfileMode(raw string) MCPProfileMode {
	switch MCPProfileMode(strings.ToLower(strings.TrimSpace(raw))) {
	case MCPProfileReadonly:
		return MCPProfileReadonly
	case MCPProfileStandard:
		return MCPProfileStandard
	case MCPProfileFull:
		return MCPProfileFull
	case MCPProfileCustom:
		return MCPProfileCustom
	default:
		return MCPProfileStandard
	}
}

// MCPOutboundProfile configures the workspace-scoped outbound MCP tool exposure policy.
type MCPOutboundProfile struct {
	WorkspaceID       string         `json:"workspaceId"`
	Mode              MCPProfileMode `json:"mode"`
	AllowedTools      []string       `json:"allowedTools,omitempty"`
	ExposePluginTools bool           `json:"exposePluginTools"`
	UpdatedAt         int64          `json:"updatedAt"`
}

// --- Inbound External MCP Connector ---

// ExternalMCPTransport identifies the transport protocol used to reach an external MCP server.
type ExternalMCPTransport string

const (
	ExternalMCPTransportHTTP  ExternalMCPTransport = "http"
	ExternalMCPTransportStdio ExternalMCPTransport = "stdio"
)

// ExternalToolSummary caches metadata for an external MCP tool discovered from a connector.
type ExternalToolSummary struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// ExternalMCPConnector describes an inbound external MCP server mounted into a workspace.
type ExternalMCPConnector struct {
	ID          string                `json:"id"`
	WorkspaceID string                `json:"workspaceId"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	Enabled     bool                  `json:"enabled"`
	Transport   ExternalMCPTransport  `json:"transport"`
	EndpointURL string                `json:"endpointUrl,omitempty"`
	Headers     map[string]string     `json:"headers,omitempty"`
	Command     string                `json:"command,omitempty"`
	Args        []string              `json:"args,omitempty"`
	Env         map[string]string     `json:"env,omitempty"`
	TimeoutMs   int                   `json:"timeoutMs"`
	CachedTools []ExternalToolSummary `json:"cachedTools,omitempty"`
	LastSyncAt  int64                 `json:"lastSyncAt,omitempty"`
	LastError   string                `json:"lastError,omitempty"`
	CreatedAt   int64                 `json:"createdAt"`
	UpdatedAt   int64                 `json:"updatedAt"`
}

// --- Pluggable Plugins ---

// PluginKind categorizes the execution mechanism of an AeroTest plugin.
type PluginKind string

const (
	PluginKindPresetSkill  PluginKind = "preset-skill"
	PluginKindWebhookTool  PluginKind = "webhook-tool"
	PluginKindScriptRunner PluginKind = "script-runner"
)

// PluginHookEvent enumerates lifecycle hooks a plugin can subscribe to during Harness or automation execution.
type PluginHookEvent string

const (
	HookOnTaskStart       PluginHookEvent = "onTaskStart"
	HookOnStepError       PluginHookEvent = "onStepError"
	HookOnCrashDetected   PluginHookEvent = "onCrashDetected"
	HookOnThermalAlert    PluginHookEvent = "onThermalAlert"
	HookAfterTaskComplete PluginHookEvent = "afterTaskComplete"
)

// PluginPresetSpec defines a reusable Agentic Harness preset contributed by a plugin.
type PluginPresetSpec struct {
	ID                string `json:"id" yaml:"id"`
	Title             string `json:"title" yaml:"title"`
	Description       string `json:"description,omitempty" yaml:"description,omitempty"`
	Prompt            string `json:"prompt" yaml:"prompt"`
	Category          string `json:"category,omitempty" yaml:"category,omitempty"`
	SuggestedMaxSteps int    `json:"suggestedMaxSteps,omitempty" yaml:"suggestedMaxSteps,omitempty"`
}

// PluginToolSpec defines a callable tool contributed by a plugin (webhook, local script, or composite steps).
type PluginToolSpec struct {
	Name           string            `json:"name" yaml:"name"`
	Description    string            `json:"description" yaml:"description"`
	InputSchema    map[string]any    `json:"inputSchema,omitempty" yaml:"inputSchema,omitempty"`
	EndpointURL    string            `json:"endpointUrl,omitempty" yaml:"endpointUrl,omitempty"`
	Method         string            `json:"method,omitempty" yaml:"method,omitempty"`
	Headers        map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	Runtime        string            `json:"runtime,omitempty" yaml:"runtime,omitempty"`
	ScriptPath     string            `json:"scriptPath,omitempty" yaml:"scriptPath,omitempty"`
	CompositeSteps []TestStep        `json:"compositeSteps,omitempty" yaml:"compositeSteps,omitempty"`
}

// PluginHookSpec defines an event hook handler (webhook or script) declared by a plugin.
type PluginHookSpec struct {
	Event       PluginHookEvent `json:"event" yaml:"event"`
	EndpointURL string          `json:"endpointUrl,omitempty" yaml:"endpointUrl,omitempty"`
	Secret      string          `json:"secret,omitempty" yaml:"secret,omitempty"`
	Runtime     string          `json:"runtime,omitempty" yaml:"runtime,omitempty"`
	ScriptPath  string          `json:"scriptPath,omitempty" yaml:"scriptPath,omitempty"`
}

// PluginManifest represents a declarative plugin specification (manifest.yaml or JSON payload).
type PluginManifest struct {
	ID                  string             `json:"id" yaml:"id"`
	Name                string             `json:"name" yaml:"name"`
	Version             string             `json:"version" yaml:"version"`
	Author              string             `json:"author,omitempty" yaml:"author,omitempty"`
	Kind                PluginKind         `json:"kind" yaml:"kind"`
	Description         string             `json:"description,omitempty" yaml:"description,omitempty"`
	Enabled             bool               `json:"enabled" yaml:"enabled"`
	ExposeToMCP         bool               `json:"exposeToMcp" yaml:"exposeToMcp"`
	SystemPromptSnippet string             `json:"systemPromptSnippet,omitempty" yaml:"systemPromptSnippet,omitempty"`
	Presets             []PluginPresetSpec `json:"presets,omitempty" yaml:"presets,omitempty"`
	Tools               []PluginToolSpec   `json:"tools,omitempty" yaml:"tools,omitempty"`
	Hooks               []PluginHookSpec   `json:"hooks,omitempty" yaml:"hooks,omitempty"`
}

var (
	pluginIDPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,62}$`)
	pluginToolNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
)

func validateRelativeScriptPath(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.ContainsRune(raw, '\x00') {
		return errors.New("scriptPath must not contain NUL bytes")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("scriptPath must not be whitespace-only")
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || filepath.IsAbs(trimmed) {
		return fmt.Errorf("scriptPath %q must be relative and must not start with '/' or '\\'", raw)
	}
	if len(trimmed) >= 2 && ((trimmed[0] >= 'a' && trimmed[0] <= 'z') || (trimmed[0] >= 'A' && trimmed[0] <= 'Z')) && trimmed[1] == ':' {
		return fmt.Errorf("scriptPath %q must not contain a drive prefix", raw)
	}
	segments := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '/' || r == '\\'
	})
	for _, seg := range segments {
		if seg == ".." {
			return fmt.Errorf("scriptPath %q must not contain '..' path traversal segments", raw)
		}
	}
	normalized := strings.ReplaceAll(trimmed, `\`, "/")
	cleaned := path.Clean(normalized)
	if cleaned == "." {
		return fmt.Errorf("scriptPath %q must point to a script file, not '.'", raw)
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("scriptPath %q resolves outside plugin directory", raw)
	}
	return nil
}

// Validate checks manifest ID, Name, Kind, tool names, hook events, and relative ScriptPath safety.
func (m PluginManifest) Validate() error {
	if !pluginIDPattern.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q: must match ^[a-z0-9][a-z0-9_-]{1,62}$", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("plugin name must not be empty")
	}
	switch m.Kind {
	case PluginKindPresetSkill, PluginKindWebhookTool, PluginKindScriptRunner:
	default:
		return fmt.Errorf("invalid plugin kind %q", m.Kind)
	}

	for i, tool := range m.Tools {
		if !pluginToolNamePattern.MatchString(tool.Name) {
			return fmt.Errorf("invalid plugin tool[%d] name %q: must match ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$", i, tool.Name)
		}
		if err := validateRelativeScriptPath(tool.ScriptPath); err != nil {
			return fmt.Errorf("invalid plugin tool[%d] (%s): %w", i, tool.Name, err)
		}
	}

	for i, hook := range m.Hooks {
		switch hook.Event {
		case HookOnTaskStart, HookOnStepError, HookOnCrashDetected, HookOnThermalAlert, HookAfterTaskComplete:
		default:
			return fmt.Errorf("invalid plugin hook[%d] event %q", i, hook.Event)
		}
		if err := validateRelativeScriptPath(hook.ScriptPath); err != nil {
			return fmt.Errorf("invalid plugin hook[%d] (%s): %w", i, hook.Event, err)
		}
	}
	return nil
}

// InstalledPluginRecord represents a workspace-installed plugin persisted from disk or the store API.
type InstalledPluginRecord struct {
	WorkspaceID string         `json:"workspaceId"`
	PluginID    string         `json:"pluginId"`
	Source      string         `json:"source"`
	DirPath     string         `json:"dirPath,omitempty"`
	Enabled     bool           `json:"enabled"`
	Manifest    PluginManifest `json:"manifest"`
	InstalledAt int64          `json:"installedAt"`
	UpdatedAt   int64          `json:"updatedAt"`
}

// --- Agentic Harness Models ---

// HarnessSessionStatus tracks the lifecycle state of an autonomous Agentic Harness session.
type HarnessSessionStatus string

const (
	HarnessStatusPending      HarnessSessionStatus = "PENDING"
	HarnessStatusRunning      HarnessSessionStatus = "RUNNING"
	HarnessStatusWaitingHuman HarnessSessionStatus = "WAITING_HUMAN"
	HarnessStatusPaused       HarnessSessionStatus = "PAUSED"
	HarnessStatusCompleted    HarnessSessionStatus = "COMPLETED"
	HarnessStatusFailed       HarnessSessionStatus = "FAILED"
	HarnessStatusCancelled    HarnessSessionStatus = "CANCELLED"
)

// HarnessPreset describes a built-in or plugin-contributed prompt template for Agentic Harness tasks.
type HarnessPreset struct {
	ID                string `json:"id"`
	Title             string `json:"title"`
	Description       string `json:"description,omitempty"`
	Prompt            string `json:"prompt"`
	Category          string `json:"category,omitempty"`
	SuggestedMaxSteps int    `json:"suggestedMaxSteps"`
	SourcePluginID    string `json:"sourcePluginId,omitempty"`
}

// HarnessStep records one sense-think-act iteration inside a HarnessSession.
type HarnessStep struct {
	Index            int            `json:"index"`
	Phase            string         `json:"phase"`
	Thought          string         `json:"thought"`
	ToolName         string         `json:"toolName,omitempty"`
	ToolSource       string         `json:"toolSource,omitempty"`
	ToolInput        map[string]any `json:"toolInput,omitempty"`
	ToolOutput       string         `json:"toolOutput,omitempty"`
	Status           string         `json:"status"`
	Error            string         `json:"error,omitempty"`
	ScreenshotBase64 string         `json:"screenshotBase64,omitempty"`
	RecordedStep     *TestStep      `json:"recordedStep,omitempty"`
	StartedAt        int64          `json:"startedAt"`
	DurationMs       int64          `json:"durationMs"`
}

// HarnessMessage represents a human or agent conversational turn attached to a HarnessSession.
type HarnessMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp int64  `json:"timestamp"`
}

// HarnessSession tracks an end-to-end Agentic Harness run with multi-device and human-in-the-loop state.
type HarnessSession struct {
	ID               string               `json:"id"`
	WorkspaceID      string               `json:"workspaceId"`
	ProjectID        string               `json:"projectId,omitempty"`
	PrimarySerial    string               `json:"primarySerial"`
	SecondarySerials []string             `json:"secondarySerials,omitempty"`
	PresetID         string               `json:"presetId,omitempty"`
	Goal             string               `json:"goal"`
	Status           HarnessSessionStatus `json:"status"`
	WaitReason       string               `json:"waitReason,omitempty"`
	Summary          string               `json:"summary,omitempty"`
	MaxSteps         int                  `json:"maxSteps"`
	CurrentStep      int                  `json:"currentStep"`
	PlannerMode      string               `json:"plannerMode"`
	Messages         []HarnessMessage     `json:"messages,omitempty"`
	Steps            []HarnessStep        `json:"steps,omitempty"`
	ExportedCaseID   string               `json:"exportedCaseId,omitempty"`
	CreatedBy        string               `json:"createdBy,omitempty"`
	StartedAt        int64                `json:"startedAt"`
	UpdatedAt        int64                `json:"updatedAt"`
	FinishedAt       int64                `json:"finishedAt,omitempty"`
}

// HarnessEvent streams real-time session and step transitions to subscribed Workbench / Hub clients.
type HarnessEvent struct {
	Seq       int64           `json:"seq"`
	Type      string          `json:"type"`
	Timestamp int64           `json:"timestamp"`
	Session   *HarnessSession `json:"session,omitempty"`
	Step      *HarnessStep    `json:"step,omitempty"`
	Message   string          `json:"message,omitempty"`
}
