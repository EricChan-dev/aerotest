package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/apps/server/internal/automation"
	"github.com/EricChan-dev/aerotest/apps/server/internal/ee"
	"github.com/EricChan-dev/aerotest/apps/server/internal/hub"
	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	mcpActionTimeout            = 25 * time.Second
	mcpUIDumpTimeout            = 18 * time.Second
	mcpLogDumpTimeout           = 10 * time.Second
	mcpInstallTimeout           = 95 * time.Second
	mcpFilePushTimeout          = 95 * time.Second
	mcpTransferTTL              = 5 * time.Minute
	mcpVisionMaxDimension       = 1080
	mcpVisionJPEGQuality        = 76
	maxMCPDecodeImageDim        = 8192
	maxMCPDecodeImagePixels     = 33_554_432 // 32 Megapixels
	maxMCPInlineFileBytes       = 48 << 20   // 48 MiB decoded inline file limit
	defaultDumpHierarchyMaxNode = 180
	defaultReadDeviceLogsLines  = 80
)

var (
	mcpSafeTargetDirRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,240}$`)
	mcpIOSBundleIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,253}\.[A-Za-z0-9._-]+$`)
	mcpSafeFileNameRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,180}$`)
)

func isKnownMCPTool(name string) bool {
	switch name {
	case "list_devices",
		"acquire_device_lease",
		"release_device_lease",
		"capture_screenshot",
		"dump_ui_hierarchy",
		"read_device_logs",
		"install_app",
		"launch_app",
		"tap",
		"swipe",
		"input_text",
		"press_key",
		"push_file",
		"request_human_takeover",
		"export_session_to_testcase",
		"run_device_shell":
		return true
	default:
		return false
	}
}

func requiredPermissionForTool(name string) ee.Permission {
	switch name {
	case "list_devices", "capture_screenshot", "dump_ui_hierarchy", "read_device_logs":
		return ee.PermRead
	case "install_app":
		return ee.PermAppManage
	case "export_session_to_testcase":
		return ee.PermCaseWrite
	case "run_device_shell":
		return ee.PermShellAccess
	default:
		return ee.PermDeviceControl
	}
}

func allBuiltinToolDefinitions() []ToolDefinition {
	defs := append([]ToolDefinition(nil), allToolDefinitions()...)
	defs = append(defs, ToolDefinition{
		Name:        "run_device_shell",
		Description: "Execute a bounded one-shot shell command on an online Android or HarmonyOS device (exposed only under 'full' or explicit 'custom' MCP outbound profile).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"serial": map[string]any{
					"type":        "string",
					"description": "Target device serial.",
				},
				"command": map[string]any{
					"type":        "string",
					"description": "Shell command line to execute on the device.",
				},
				"timeoutMs": map[string]any{
					"type":        "integer",
					"description": "Optional execution timeout in milliseconds (default: 8000, max: 30000).",
				},
			},
			"required": []string{"serial", "command"},
		},
	})
	return defs
}

func allToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        "list_devices",
			Description: "List physical Android, iOS, and HarmonyOS devices in the current workspace, including battery, thermal healthAlert, FLAG_SECURE status, and active humanTakeoverReason.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"platform": map[string]any{
						"type":        "string",
						"description": "Optional platform filter: 'android', 'ios', or 'harmonyos'.",
						"enum":        []string{"android", "ios", "harmonyos"},
					},
					"state": map[string]any{
						"type":        "string",
						"description": "Optional state filter: 'IDLE', 'BUSY', or 'OFFLINE'.",
						"enum":        []string{"IDLE", "BUSY", "OFFLINE"},
					},
				},
			},
		},
		{
			Name:        "acquire_device_lease",
			Description: "Acquire an exclusive control lease on an online physical device and reset the recorded MCP Action Trace for that device.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"takeover": map[string]any{
						"type":        "boolean",
						"description": "Force takeover of an existing lease if authorized (same owner or workspace/system admin).",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "release_device_lease",
			Description: "Release an active device control lease by sessionId or serial and clear any active human takeover banner.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sessionId": map[string]any{
						"type":        "string",
						"description": "Active lease sessionId returned by acquire_device_lease.",
					},
					"serial": map[string]any{
						"type":        "string",
						"description": "Device serial or UDID whose active lease should be released.",
					},
				},
			},
		},
		{
			Name:        "capture_screenshot",
			Description: "Capture a live screenshot from an online physical device, resized to an LLM-friendly JPEG (max 1080px) along with physical resolution metadata.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "dump_ui_hierarchy",
			Description: "Dump the live Android (UIAutomator), iOS (WDA XCUITest), or HarmonyOS (uitest) UI accessibility hierarchy as an LLM-optimized compact semantic tree.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"compact": map[string]any{
						"type":        "boolean",
						"description": "Prune empty layout wrapper containers into a compact semantic tree (default: true).",
					},
					"maxNodes": map[string]any{
						"type":        "integer",
						"description": "Maximum number of semantic nodes to include when compact is true (default: 180).",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "read_device_logs",
			Description: "Read recent device logs (Android Logcat or HarmonyOS Hilog) with optional keyword or crash/exception filtering.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"lines": map[string]any{
						"type":        "integer",
						"description": "Maximum number of matching recent log lines to return (default: 80).",
					},
					"filter": map[string]any{
						"type":        "string",
						"description": "Optional case-insensitive keyword substring filter.",
					},
					"errorsOnly": map[string]any{
						"type":        "boolean",
						"description": "When true, filter to E/F priority, Fatal, Exception, ANR, and Crash lines.",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "install_app",
			Description: "Install an application package (.apk on Android, .hap/.hsp on HarmonyOS NEXT, .ipa on iOS) onto the device via direct-loopback filePath or remote-safe dataBase64 + fileName.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"filePath": map[string]any{
						"type":        "string",
						"description": "Local filesystem path to the .apk, .hap, .hsp, or .ipa file (allowed on direct loopback requests or automatically uploaded by `aerotest-server mcp` stdio proxy).",
					},
					"fileName": map[string]any{
						"type":        "string",
						"description": "Package file name including extension (e.g. 'app-debug.apk') when uploading via dataBase64.",
					},
					"dataBase64": map[string]any{
						"type":        "string",
						"description": "Base64-encoded package bytes for remote HTTP MCP clients.",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "launch_app",
			Description: "Launch an installed app by packageName / bundleName / bundleId on the device and record a launchApp step in the MCP Action Trace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"packageName": map[string]any{
						"type":        "string",
						"description": "Android package name, HarmonyOS bundle name, or iOS bundle identifier.",
					},
				},
				"required": []string{"serial", "packageName"},
			},
		},
		{
			Name:        "tap",
			Description: "Tap on the device using either semantic element selectors (text, resourceId, accessibilityId) or physical/normalized coordinates (x, y), recording the step into the MCP Action Trace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"x": map[string]any{
						"type":        "number",
						"description": "Optional X coordinate (physical pixels, or normalized [0..1] when both x and y are <= 1.0).",
					},
					"y": map[string]any{
						"type":        "number",
						"description": "Optional Y coordinate (physical pixels, or normalized [0..1] when both x and y are <= 1.0).",
					},
					"text": map[string]any{
						"type":        "string",
						"description": "Optional visible text label of the UI element to locate and tap.",
					},
					"resourceId": map[string]any{
						"type":        "string",
						"description": "Optional resource-id (or id tail / iOS name) of the UI element to locate and tap.",
					},
					"accessibilityId": map[string]any{
						"type":        "string",
						"description": "Optional content-desc / accessibility label of the UI element to locate and tap.",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "swipe",
			Description: "Perform a swipe/scroll gesture from (startX, startY) to (endX, endY) on the device and record a swipe step into the MCP Action Trace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"startX": map[string]any{
						"type":        "number",
						"description": "Start X coordinate (physical pixels or normalized [0..1]).",
					},
					"startY": map[string]any{
						"type":        "number",
						"description": "Start Y coordinate (physical pixels or normalized [0..1]).",
					},
					"endX": map[string]any{
						"type":        "number",
						"description": "End X coordinate (physical pixels or normalized [0..1]).",
					},
					"endY": map[string]any{
						"type":        "number",
						"description": "End Y coordinate (physical pixels or normalized [0..1]).",
					},
					"durationMs": map[string]any{
						"type":        "integer",
						"description": "Optional swipe duration in milliseconds (default: 300).",
					},
				},
				"required": []string{"serial", "startX", "startY", "endX", "endY"},
			},
		},
		{
			Name:        "input_text",
			Description: "Optionally focus a target input field by resourceId/targetText, inject UTF-8/Chinese text into the device, and record an inputText step into the MCP Action Trace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"text": map[string]any{
						"type":        "string",
						"description": "Text string to type (supports ASCII, Chinese, and Unicode).",
					},
					"resourceId": map[string]any{
						"type":        "string",
						"description": "Optional resource-id of the input field to tap before injecting text.",
					},
					"targetText": map[string]any{
						"type":        "string",
						"description": "Optional placeholder/text/content-desc of the input field to tap before injecting text.",
					},
				},
				"required": []string{"serial", "text"},
			},
		},
		{
			Name:        "press_key",
			Description: "Send a hardware or navigation key event ('HOME', 'BACK', 'ENTER', 'POWER', 'VOLUME_UP', 'VOLUME_DOWN', or numeric keyCode) and record a keyEvent step.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"key": map[string]any{
						"type":        "string",
						"description": "Key name ('HOME', 'BACK', 'ENTER', 'POWER', 'VOLUME_UP', 'VOLUME_DOWN', 'BACKSPACE', 'APP_SWITCH') or numeric keyCode.",
					},
				},
				"required": []string{"serial", "key"},
			},
		},
		{
			Name:        "push_file",
			Description: "Push a file onto the device Downloads directory (/sdcard/Download/ on Android or /data/local/tmp/Download/ on HarmonyOS) via direct-loopback filePath or remote-safe dataBase64 + fileName.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"filePath": map[string]any{
						"type":        "string",
						"description": "Local filesystem path to the file to push (allowed on direct loopback requests or automatically uploaded by `aerotest-server mcp` stdio proxy).",
					},
					"fileName": map[string]any{
						"type":        "string",
						"description": "Destination file name (e.g. 'qrcode.png') when uploading via dataBase64.",
					},
					"dataBase64": map[string]any{
						"type":        "string",
						"description": "Base64-encoded file bytes for remote HTTP MCP clients.",
					},
					"targetDir": map[string]any{
						"type":        "string",
						"description": "Optional destination directory on device (default: /sdcard/Download or /data/local/tmp/Download).",
					},
				},
				"required": []string{"serial"},
			},
		},
		{
			Name:        "request_human_takeover",
			Description: "Alert human engineers watching Web Studio / Device Hub to intervene via 60fps remote control (e.g. for SMS OTP, FaceID, liveness check, or CAPTCHA).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Target device serial or UDID.",
					},
					"reason": map[string]any{
						"type":        "string",
						"description": "Human-readable reason displayed on the Device Hub & Remote Studio takeover banner.",
					},
					"clear": map[string]any{
						"type":        "boolean",
						"description": "Set true to clear an active human takeover request banner.",
					},
				},
				"required": []string{"serial", "reason"},
			},
		},
		{
			Name:        "export_session_to_testcase",
			Description: "Persist the recorded MCP Action Trace for a device (or an explicit steps array) as a deterministic AeroTest TestCase for zero-token CI regression playback.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"serial": map[string]any{
						"type":        "string",
						"description": "Device serial whose recorded MCP Action Trace should be exported.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Name of the saved TestCase.",
					},
					"projectId": map[string]any{
						"type":        "string",
						"description": "Target automation project ID (default: 'proj_default').",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Optional TestCase description.",
					},
					"steps": map[string]any{
						"type":        "array",
						"description": "Optional explicit TestStep array overriding the recorded MCP Action Trace.",
						"items": map[string]any{
							"type": "object",
						},
					},
				},
				"required": []string{"serial", "name"},
			},
		},
	}
}

func (s *Server) executeToolCall(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	toolName string,
	rawArgs json.RawMessage,
) ToolCallResult {
	if s.hub == nil {
		return errorTextResult("mcp server: device hub is not configured")
	}
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	switch toolName {
	case "list_devices":
		return s.toolListDevices(principal, rawArgs)
	case "acquire_device_lease":
		return s.toolAcquireDeviceLease(ctx, httpReq, principal, rawArgs)
	case "release_device_lease":
		return s.toolReleaseDeviceLease(httpReq, principal, rawArgs)
	case "capture_screenshot":
		return s.toolCaptureScreenshot(ctx, principal, rawArgs)
	case "dump_ui_hierarchy":
		return s.toolDumpUIHierarchy(ctx, principal, rawArgs)
	case "read_device_logs":
		return s.toolReadDeviceLogs(ctx, principal, rawArgs)
	case "install_app":
		return s.toolInstallApp(ctx, httpReq, principal, rawArgs)
	case "launch_app":
		return s.toolLaunchApp(ctx, principal, rawArgs)
	case "tap":
		return s.toolTap(ctx, principal, rawArgs)
	case "swipe":
		return s.toolSwipe(ctx, principal, rawArgs)
	case "input_text":
		return s.toolInputText(ctx, principal, rawArgs)
	case "press_key":
		return s.toolPressKey(ctx, principal, rawArgs)
	case "push_file":
		return s.toolPushFile(ctx, httpReq, principal, rawArgs)
	case "request_human_takeover":
		return s.toolRequestHumanTakeover(httpReq, principal, rawArgs)
	case "export_session_to_testcase":
		return s.toolExportSessionToTestCase(ctx, httpReq, principal, rawArgs)
	case "run_device_shell":
		return s.toolRunDeviceShell(ctx, httpReq, principal, rawArgs)
	default:
		return errorTextResult("unknown tool %q", toolName)
	}
}

func (s *Server) resolveReadableOnlineDevice(
	principal auth.Principal,
	serial string,
) (protocol.DeviceSnapshot, hub.ControlSender, error) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return protocol.DeviceSnapshot{}, nil, errors.New("serial is required")
	}
	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("device %q not found in workspace %q", serial, principal.WorkspaceID)
	}
	if dev.State == protocol.DeviceStateOffline {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("device %q is currently OFFLINE", dev.Serial)
	}
	if dev.Lease != nil && dev.Lease.SessionID != "" && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID {
		s.hub.TouchLease(dev.Lease.SessionID)
	}
	ctrlSender, ok := s.hub.AgentControlSender(dev.AgentID)
	if !ok || ctrlSender == nil {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("agent for device %q is disconnected", dev.Serial)
	}
	return dev, ctrlSender, nil
}

func (s *Server) resolveControllableOnlineDevice(
	ctx context.Context,
	principal auth.Principal,
	serial string,
) (protocol.DeviceSnapshot, hub.ControlSender, error) {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return protocol.DeviceSnapshot{}, nil, errors.New("serial is required")
	}
	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("device %q not found in workspace %q", serial, principal.WorkspaceID)
	}
	if s.ee != nil {
		if err := s.ee.CheckDeviceBorrowAllowed(ctx, principal, dev.Serial); err != nil {
			return protocol.DeviceSnapshot{}, nil, err
		}
	}
	if dev.State == protocol.DeviceStateOffline {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("device %q is currently OFFLINE", dev.Serial)
	}
	if dev.State == protocol.DeviceStateBusy {
		isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
		if !isOwner {
			owner := "another user"
			if dev.Lease != nil {
				if n := strings.TrimSpace(dev.Lease.OwnerName); n != "" {
					owner = n
				} else if uid := strings.TrimSpace(dev.Lease.OwnerUserID); uid != "" {
					owner = uid
				}
			}
			return protocol.DeviceSnapshot{}, nil, fmt.Errorf("device %q is currently leased by %s; call acquire_device_lease with takeover=true first if authorized", dev.Serial, owner)
		}
		if dev.Lease.SessionID != "" {
			s.hub.TouchLease(dev.Lease.SessionID)
		}
	}
	ctrlSender, ok := s.hub.AgentControlSender(dev.AgentID)
	if !ok || ctrlSender == nil {
		return protocol.DeviceSnapshot{}, nil, fmt.Errorf("agent for device %q is disconnected", dev.Serial)
	}
	return dev, ctrlSender, nil
}

func (s *Server) sendControl(
	ctx context.Context,
	ctrlSender hub.ControlSender,
	timeout time.Duration,
	ctrlType protocol.ControlType,
	payload any,
) (protocol.ControlAckPayload, error) {
	reqID, err := randomMCPID("mcp_req_", 8)
	if err != nil {
		return protocol.ControlAckPayload{}, err
	}
	env, err := protocol.NewControlEnvelope(ctrlType, reqID, time.Now().UnixMilli(), payload)
	if err != nil {
		return protocol.ControlAckPayload{}, err
	}
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ack, err := ctrlSender(cCtx, env)
	if err != nil {
		return ack, err
	}
	if !ack.OK {
		msg := strings.TrimSpace(ack.Error)
		if msg == "" {
			msg = fmt.Sprintf("agent command %s failed", ctrlType)
		}
		return ack, errors.New(msg)
	}
	return ack, nil
}

func (s *Server) audit(r *http.Request, principal auth.Principal, action, targetType, targetID, detail string) {
	if s.recordAudit != nil {
		s.recordAudit(r, principal, action, targetType, targetID, detail)
	}
}

// --- 1. list_devices ---

func (s *Server) toolListDevices(principal auth.Principal, rawArgs json.RawMessage) ToolCallResult {
	var args struct {
		Platform string `json:"platform"`
		State    string `json:"state"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid list_devices arguments: %v", err)
	}
	wantPlatform := strings.ToLower(strings.TrimSpace(args.Platform))
	wantState := strings.ToUpper(strings.TrimSpace(args.State))

	allDevs := s.hub.ListDevices(principal.WorkspaceID)
	type mcpDeviceSummary struct {
		Serial              string              `json:"serial"`
		Alias               string              `json:"alias,omitempty"`
		Brand               string              `json:"brand,omitempty"`
		Model               string              `json:"model"`
		Platform            string              `json:"platform"`
		OSVersion           string              `json:"osVersion,omitempty"`
		State               protocol.DeviceState `json:"state"`
		Width               int                 `json:"width"`
		Height              int                 `json:"height"`
		Battery             int                 `json:"battery"`
		BatteryTempC        float64             `json:"batteryTempC,omitempty"`
		FullChargeSince     int64               `json:"fullChargeSince,omitempty"`
		HealthAlert         string              `json:"healthAlert,omitempty"`
		FlagSecure          bool                `json:"flagSecure,omitempty"`
		HumanTakeoverReason string              `json:"humanTakeoverReason,omitempty"`
		HumanTakeoverAt     int64               `json:"humanTakeoverAt,omitempty"`
		Lease               *protocol.LeaseInfo `json:"lease,omitempty"`
	}

	items := make([]mcpDeviceSummary, 0, len(allDevs))
	for _, d := range allDevs {
		plat := d.EffectivePlatform()
		if wantPlatform != "" && !strings.EqualFold(plat, wantPlatform) {
			continue
		}
		if wantState != "" && !strings.EqualFold(string(d.State), wantState) {
			continue
		}
		osVer := strings.TrimSpace(d.OSVersion)
		if osVer == "" {
			osVer = strings.TrimSpace(d.AndroidVersion)
		}
		items = append(items, mcpDeviceSummary{
			Serial:              d.Serial,
			Alias:               d.Alias,
			Brand:               d.Brand,
			Model:               d.Model,
			Platform:            plat,
			OSVersion:           osVer,
			State:               d.State,
			Width:               d.Width,
			Height:              d.Height,
			Battery:             d.Battery,
			BatteryTempC:        d.BatteryTempC,
			FullChargeSince:     d.FullChargeSince,
			HealthAlert:         d.HealthAlert,
			FlagSecure:          d.FlagSecure,
			HumanTakeoverReason: d.HumanTakeoverReason,
			HumanTakeoverAt:     d.HumanTakeoverAt,
			Lease:               d.Lease,
		})
	}

	return textResult(map[string]any{
		"workspaceId": principal.WorkspaceID,
		"count":       len(items),
		"devices":     items,
	})
}

// --- 2. acquire_device_lease ---

func (s *Server) toolAcquireDeviceLease(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial   string `json:"serial"`
		Takeover bool   `json:"takeover"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid acquire_device_lease arguments: %v", err)
	}
	serial := strings.TrimSpace(args.Serial)
	if serial == "" {
		return errorTextResult("serial is required")
	}

	if s.ee != nil {
		if err := s.ee.CheckDeviceBorrowAllowed(ctx, principal, serial); err != nil {
			return errorResult(err)
		}
	}

	pCtx := auth.ContextWithPrincipal(ctx, principal)
	sessRec, _, err := s.hub.AcquireLease(pCtx, hub.AcquireLeaseReq{
		WorkspaceID:     principal.WorkspaceID,
		Serial:          serial,
		OwnerUserID:     principal.UserID,
		OwnerName:       principal.Username,
		OwnerRole:       principal.Role,
		QualityPreset:   protocol.QualityHD,
		Takeover:        args.Takeover,
		MaxIdleOverride: DefaultMCPHeadlessLeaseIdle,
	})
	if err != nil {
		return errorResult(err)
	}

	s.ResetTraceForOwner(principal.WorkspaceID, sessRec.Serial, principal.UserID)
	s.audit(httpReq, principal, "mcp.lease.acquire", "device", sessRec.Serial, fmt.Sprintf("sessionId=%s takeover=%v", sessRec.SessionID, args.Takeover))

	devSnap, _ := s.hub.GetDevice(principal.WorkspaceID, sessRec.Serial)
	return textResult(map[string]any{
		"ok":        true,
		"sessionId": sessRec.SessionID,
		"leaseId":   sessRec.LeaseID,
		"serial":    sessRec.Serial,
		"model":     devSnap.Model,
		"platform":  devSnap.EffectivePlatform(),
		"width":     devSnap.Width,
		"height":    devSnap.Height,
	})
}

// --- 3. release_device_lease ---

func (s *Server) toolReleaseDeviceLease(
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		SessionID string `json:"sessionId"`
		Serial    string `json:"serial"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid release_device_lease arguments: %v", err)
	}
	sessionID := strings.TrimSpace(args.SessionID)
	serial := strings.TrimSpace(args.Serial)
	if sessionID == "" && serial == "" {
		return errorTextResult("either sessionId or serial is required")
	}

	if sessionID != "" && serial != "" {
		if sess, ok := s.hub.GetSession(sessionID); ok && !strings.EqualFold(sess.Serial, serial) {
			return errorTextResult("sessionId %q belongs to device %q, not %q", sessionID, sess.Serial, serial)
		}
	}

	if sessionID == "" && serial != "" {
		if dev, ok := s.hub.GetDevice(principal.WorkspaceID, serial); ok {
			serial = dev.Serial
			if dev.Lease != nil {
				sessionID = strings.TrimSpace(dev.Lease.SessionID)
			}
		}
	}

	var (
		released   bool
		sessRec    hub.SessionRecord
		ctrlSender hub.ControlSender
	)
	if sessionID != "" {
		var err error
		released, sessRec, ctrlSender, err = s.hub.ReleaseSessionByUser(sessionID, principal)
		if err != nil && !errors.Is(err, hub.ErrSessionNotFound) {
			return errorResult(err)
		}
		if released && sessRec.Serial != "" {
			serial = sessRec.Serial
		}
	}

	if released {
		_, _ = s.hub.SetHumanTakeover(principal.WorkspaceID, sessRec.Serial, "")
		if s.relay != nil {
			s.relay.CloseSession(sessRec.SessionID)
			s.relay.EvictDeviceRawStreams(sessRec.Serial, "")
		}
		if s.onSessionRelease != nil {
			s.onSessionRelease(sessRec, ctrlSender, "released_by_mcp")
		}
		s.audit(httpReq, principal, "mcp.lease.release", "session", sessRec.SessionID, fmt.Sprintf("serial=%s", sessRec.Serial))
	} else if serial != "" {
		dev, ok := s.hub.GetDevice(principal.WorkspaceID, serial)
		if !ok {
			return errorTextResult("device %q not found in workspace %q", serial, principal.WorkspaceID)
		}
		serial = dev.Serial
		isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
		if dev.State == protocol.DeviceStateBusy && !isOwner {
			return errorTextResult("forbidden: session %q not found and device %q is currently leased by another user", sessionID, dev.Serial)
		}
		if dev.State == protocol.DeviceStateIdle || isOwner {
			_, _ = s.hub.SetHumanTakeover(principal.WorkspaceID, dev.Serial, "")
		}
	}

	return textResult(map[string]any{
		"ok":        true,
		"released":  released,
		"sessionId": sessionID,
		"serial":    serial,
	})
}

// --- 4. capture_screenshot ---

func (s *Server) toolCaptureScreenshot(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial string `json:"serial"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid capture_screenshot arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveReadableOnlineDevice(principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	ack, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
		Serial: dev.Serial,
		Action: protocol.AutomationActionScreenshot,
	})
	if err != nil {
		return errorResult(err)
	}

	res, err := protocol.DecodeControlAckData[protocol.AutomationActionResult](ack)
	if err != nil {
		return errorResult(err)
	}
	rawBytes, err := decodeCleanB64(res.ScreenshotBase64)
	if err != nil || len(rawBytes) == 0 {
		return errorTextResult("agent returned empty or invalid base64 screenshot")
	}

	jpegBytes, outW, outH, err := resizeScreenshotForLLM(rawBytes, mcpVisionMaxDimension, mcpVisionJPEGQuality)
	if err != nil {
		return errorResult(err)
	}

	if s.onPreviewCapture != nil {
		s.onPreviewCapture(principal.WorkspaceID, dev.Serial, rawBytes)
	}

	summary := fmt.Sprintf("Screenshot of %s (%s, platform=%s, physicalResolution=%dx%d, imageResolution=%dx%d)",
		dev.Serial, dev.Model, dev.EffectivePlatform(), dev.Width, dev.Height, outW, outH)
	if dev.FlagSecure {
		summary += " [WARNING: FLAG_SECURE is active on the current foreground window; screenshot pixels may be blacked out by Android OS, while dump_ui_hierarchy and touch/input actions remain interactive]"
	}

	return ToolCallResult{
		Content: []ContentBlock{
			{
				Type:     "image",
				Data:     base64.StdEncoding.EncodeToString(jpegBytes),
				MIMEType: "image/jpeg",
			},
			{
				Type: "text",
				Text: summary,
			},
		},
	}
}

// --- 5. dump_ui_hierarchy ---

// CompactUINode is an LLM-optimized semantic UI tree node with empty layout containers pruned.
type CompactUINode struct {
	ID         string          `json:"id"`
	Class      string          `json:"class"`
	ResourceID string          `json:"resourceId,omitempty"`
	Text       string          `json:"text,omitempty"`
	Desc       string          `json:"desc,omitempty"`
	Bounds     [4]int          `json:"bounds"`
	Center     [2]int          `json:"center"`
	Clickable  bool            `json:"clickable"`
	Focusable  bool            `json:"focusable,omitempty"`
	Scrollable bool            `json:"scrollable,omitempty"`
	Checked    bool            `json:"checked,omitempty"`
	Children   []CompactUINode `json:"children,omitempty"`
}

// CompactUIHierarchy is the token-efficient UI dump payload returned by dump_ui_hierarchy(compact=true).
type CompactUIHierarchy struct {
	Serial        string          `json:"serial"`
	WindowTitle   string          `json:"windowTitle,omitempty"`
	Width         int             `json:"width"`
	Height        int             `json:"height"`
	DumpSource    string          `json:"dumpSource"`
	TotalNodes    int             `json:"totalNodes"`
	ReturnedNodes int             `json:"returnedNodes"`
	Truncated     bool            `json:"truncated,omitempty"`
	Nodes         []CompactUINode `json:"nodes"`
}

func (s *Server) toolDumpUIHierarchy(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial   string `json:"serial"`
		Compact  *bool  `json:"compact"`
		MaxNodes int    `json:"maxNodes"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid dump_ui_hierarchy arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveReadableOnlineDevice(principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	compact := true
	if args.Compact != nil {
		compact = *args.Compact
	}
	maxNodes := args.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultDumpHierarchyMaxNode
	} else if maxNodes > 1000 {
		maxNodes = 1000
	}

	ack, err := s.sendControl(ctx, ctrlSender, mcpUIDumpTimeout, protocol.CtrlUIDump, protocol.UIDumpPayload{
		Serial: dev.Serial,
	})
	if err != nil {
		return errorResult(err)
	}
	tree, err := protocol.DecodeControlAckData[protocol.UIHierarchyResult](ack)
	if err != nil {
		return errorResult(err)
	}

	if !compact {
		return textResult(tree)
	}
	return textResult(FormatCompactUIHierarchy(tree, maxNodes))
}

// FormatCompactUIHierarchy prunes empty layout wrapper containers and caps node count to fit LLM context windows cleanly.
func FormatCompactUIHierarchy(tree protocol.UIHierarchyResult, maxNodes int) CompactUIHierarchy {
	if maxNodes <= 0 {
		maxNodes = defaultDumpHierarchyMaxNode
	}
	totalRaw := countRawUINodes(&tree.Root)
	used := 0
	truncated := false

	var convert func(n protocol.UINode) []CompactUINode
	convert = func(n protocol.UINode) []CompactUINode {
		if used >= maxNodes {
			truncated = true
			return nil
		}

		keepSelf := shouldKeepCompactNode(n)
		if !keepSelf {
			var promoted []CompactUINode
			for _, child := range n.Children {
				if used >= maxNodes {
					truncated = true
					break
				}
				promoted = append(promoted, convert(child)...)
			}
			return promoted
		}

		used++
		b := n.Bounds
		cx := (b.Left + b.Right) / 2
		cy := (b.Top + b.Bottom) / 2
		desc := strings.TrimSpace(n.ContentDesc)
		txt := strings.TrimSpace(n.Text)
		if desc == txt {
			desc = ""
		}

		cn := CompactUINode{
			ID:         n.ID,
			Class:      shortenClassName(n.ClassName),
			ResourceID: strings.TrimSpace(n.ResourceID),
			Text:       txt,
			Desc:       desc,
			Bounds:     [4]int{b.Left, b.Top, b.Right, b.Bottom},
			Center:     [2]int{cx, cy},
			Clickable:  n.Clickable,
			Focusable:  n.Focusable,
			Scrollable: n.Scrollable,
			Checked:    n.Checked,
		}
		for _, child := range n.Children {
			if used >= maxNodes {
				truncated = true
				break
			}
			cn.Children = append(cn.Children, convert(child)...)
		}
		return []CompactUINode{cn}
	}

	nodes := convert(tree.Root)
	if nodes == nil {
		nodes = []CompactUINode{}
	}
	return CompactUIHierarchy{
		Serial:        tree.Serial,
		WindowTitle:   tree.WindowTitle,
		Width:         tree.Width,
		Height:        tree.Height,
		DumpSource:    tree.DumpSource,
		TotalNodes:    totalRaw,
		ReturnedNodes: used,
		Truncated:     truncated,
		Nodes:         nodes,
	}
}

func countRawUINodes(n *protocol.UINode) int {
	if n == nil {
		return 0
	}
	total := 1
	for i := range n.Children {
		total += countRawUINodes(&n.Children[i])
	}
	return total
}

func shouldKeepCompactNode(n protocol.UINode) bool {
	clsLower := strings.ToLower(strings.TrimSpace(n.ClassName))
	if clsLower == "hierarchy" || clsLower == "root" {
		return false
	}
	if n.Clickable || n.Focusable || n.Checkable || n.Scrollable || n.Checked {
		return true
	}
	if strings.TrimSpace(n.Text) != "" || strings.TrimSpace(n.ContentDesc) != "" || strings.TrimSpace(n.ResourceID) != "" {
		return true
	}
	return false
}

func shortenClassName(cls string) string {
	trimmed := strings.TrimSpace(cls)
	if strings.HasPrefix(trimmed, "XCUIElementType") && len(trimmed) > len("XCUIElementType") {
		return trimmed[len("XCUIElementType"):]
	}
	if idx := strings.LastIndexByte(trimmed, '.'); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

// --- 6. read_device_logs ---

func (s *Server) toolReadDeviceLogs(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial     string `json:"serial"`
		Lines      int    `json:"lines"`
		Filter     string `json:"filter"`
		ErrorsOnly bool   `json:"errorsOnly"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid read_device_logs arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveReadableOnlineDevice(principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	wantLines := args.Lines
	if wantLines <= 0 {
		wantLines = defaultReadDeviceLogsLines
	} else if wantLines > 500 {
		wantLines = 500
	}

	fetchLines := wantLines
	if args.ErrorsOnly || strings.TrimSpace(args.Filter) != "" {
		fetchLines = max(wantLines*6, 400)
		if fetchLines > 2000 {
			fetchLines = 2000
		}
	}

	ack, err := s.sendControl(ctx, ctrlSender, mcpLogDumpTimeout, protocol.CtrlLogcatDump, protocol.LogcatDumpPayload{
		Serial: dev.Serial,
		Lines:  fetchLines,
	})
	if err != nil {
		return errorResult(err)
	}
	dumpRes, err := protocol.DecodeControlAckData[protocol.LogcatDumpResult](ack)
	if err != nil {
		return errorResult(err)
	}

	filterLower := strings.ToLower(strings.TrimSpace(args.Filter))
	matched := make([]string, 0, min(len(dumpRes.Lines), wantLines))
	for _, line := range dumpRes.Lines {
		if args.ErrorsOnly && !isErrorOrCrashLogLine(line) {
			continue
		}
		if filterLower != "" && !strings.Contains(strings.ToLower(line), filterLower) {
			continue
		}
		matched = append(matched, line)
	}
	if len(matched) > wantLines {
		matched = matched[len(matched)-wantLines:]
	}

	return textResult(map[string]any{
		"serial":     dev.Serial,
		"platform":   dev.EffectivePlatform(),
		"lineCount":  len(matched),
		"errorsOnly": args.ErrorsOnly,
		"filter":     strings.TrimSpace(args.Filter),
		"lines":      matched,
	})
}

func isErrorOrCrashLogLine(line string) bool {
	if strings.Contains(line, " E ") ||
		strings.Contains(line, " F ") ||
		strings.Contains(line, "\tE\t") ||
		strings.Contains(line, "\tF\t") ||
		strings.Contains(line, " E/") ||
		strings.Contains(line, " F/") {
		return true
	}
	lower := strings.ToLower(line)
	for _, kw := range []string{
		"fatal exception",
		"androidruntime",
		"exception",
		"error:",
		"anr in",
		"crash",
		"sigsegv",
		"sigabrt",
		"panic:",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// --- 7. install_app ---

func (s *Server) toolInstallApp(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial     string `json:"serial"`
		FilePath   string `json:"filePath"`
		FileName   string `json:"fileName"`
		DataBase64 string `json:"dataBase64"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid install_app arguments: %v", err)
	}

	localPath := strings.TrimSpace(args.FilePath)
	rawB64 := strings.TrimSpace(args.DataBase64)
	if localPath != "" && rawB64 != "" {
		return errorTextResult("provide either filePath (direct loopback only) or dataBase64, not both")
	}
	if localPath == "" && rawB64 == "" {
		return errorTextResult("either filePath (direct loopback only) or dataBase64 + fileName is required")
	}
	// CRITICAL: verify direct unproxied loopback BEFORE touching filesystem or probing device/file existence!
	if localPath != "" {
		if err := verifyDirectLoopbackRequest(httpReq); err != nil {
			return errorResult(err)
		}
	}

	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}
	platform := dev.EffectivePlatform()

	var (
		resolvedPath string
		fileName     string
		sizeBytes    int64
		cleanupTmp   func()
	)
	if rawB64 != "" {
		defaultName := defaultInstallFileName(platform)
		cleanName, fnErr := sanitizeUploadedFileName(args.FileName, defaultName)
		if fnErr != nil {
			return errorResult(fnErr)
		}
		ext := strings.ToLower(filepath.Ext(cleanName))
		if err := validatePackageExt(platform, ext); err != nil {
			return errorResult(err)
		}
		tmpPath, writtenSize, tmpErr := writeBoundedBase64TempFile(rawB64, "aerotest-mcp-pkg-*"+ext, true)
		if tmpErr != nil {
			return errorResult(tmpErr)
		}
		resolvedPath = tmpPath
		fileName = cleanName
		sizeBytes = writtenSize
		cleanupTmp = func() { _ = os.Remove(tmpPath) }
	} else {
		// Direct loopback filePath: validate extension & lexical sensitive-path rules BEFORE os.Lstat!
		ext := strings.ToLower(filepath.Ext(localPath))
		if err := validatePackageExt(platform, ext); err != nil {
			return errorResult(err)
		}
		if err := checkSensitiveServerLocalPath(localPath); err != nil {
			return errorResult(err)
		}
		safePath, safeName, safeSize, safeErr := resolveSafeLoopbackLocalFile(localPath, true)
		if safeErr != nil {
			return errorResult(safeErr)
		}
		if strings.TrimSpace(args.FileName) != "" {
			cleanName, fnErr := sanitizeUploadedFileName(args.FileName, safeName)
			if fnErr != nil {
				return errorResult(fnErr)
			}
			if err := validatePackageExt(platform, strings.ToLower(filepath.Ext(cleanName))); err != nil {
				return errorResult(err)
			}
			safeName = cleanName
		}
		resolvedPath = safePath
		fileName = safeName
		sizeBytes = safeSize
	}
	if cleanupTmp != nil {
		defer cleanupTmp()
	}

	pl := protocol.AppInstallPayload{
		Serial:   dev.Serial,
		FileName: fileName,
	}
	isEmbedded := false
	if agInfo, ok := s.hub.AgentInfo(dev.AgentID); ok && agInfo.Embedded {
		isEmbedded = true
		pl.LocalPath = resolvedPath
	}

	var transferID string
	if s.registerTransfer != nil {
		tID, tErr := s.registerTransfer(resolvedPath, fileName, mcpTransferTTL)
		if tErr != nil && !isEmbedded {
			return errorResult(tErr)
		}
		transferID = tID
		pl.TransferID = transferID
	} else if !isEmbedded {
		pl.LocalPath = resolvedPath
	}
	defer func() {
		if transferID != "" && s.deleteTransfer != nil {
			s.deleteTransfer(transferID)
		}
	}()

	if _, err := s.sendControl(ctx, ctrlSender, mcpInstallTimeout, protocol.CtrlAppInstall, pl); err != nil {
		return errorResult(err)
	}
	s.audit(httpReq, principal, "mcp.app.install", "device", dev.Serial, fmt.Sprintf("fileName=%s", fileName))

	return textResult(map[string]any{
		"ok":        true,
		"serial":    dev.Serial,
		"platform":  platform,
		"fileName":  fileName,
		"sizeBytes": sizeBytes,
	})
}

func validatePackageExt(platform, ext string) error {
	switch platform {
	case protocol.PlatformHarmonyOS:
		if ext == ".hap" || ext == ".hsp" {
			return nil
		}
		return fmt.Errorf("HarmonyOS device requires .hap or .hsp package (got %q)", ext)
	case protocol.PlatformIOS:
		if ext == ".ipa" {
			return nil
		}
		return fmt.Errorf("iOS device requires .ipa package (got %q)", ext)
	default:
		if ext == ".apk" {
			return nil
		}
		return fmt.Errorf("Android device requires .apk package (got %q)", ext)
	}
}

// --- 8. launch_app ---

func (s *Server) toolLaunchApp(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial      string `json:"serial"`
		PackageName string `json:"packageName"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid launch_app arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}
	pkg := strings.TrimSpace(args.PackageName)
	if pkg == "" {
		return errorTextResult("packageName is required")
	}
	if dev.EffectivePlatform() == protocol.PlatformIOS {
		if !mcpIOSBundleIDRe.MatchString(pkg) {
			return errorTextResult("invalid iOS bundleId %q", pkg)
		}
	} else if err := protocol.ValidatePackageName(pkg); err != nil {
		return errorResult(err)
	}

	if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAppLaunch, protocol.AppPackagePayload{
		Serial:      dev.Serial,
		PackageName: pkg,
	}); err != nil {
		return errorResult(err)
	}

	s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
		Name:        "Launch " + pkg,
		Type:        protocol.StepLaunchApp,
		PackageName: pkg,
	})

	return textResult(map[string]any{
		"ok":          true,
		"serial":      dev.Serial,
		"packageName": pkg,
	})
}

// --- 9. tap ---

func (s *Server) toolTap(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial          string   `json:"serial"`
		X               *float64 `json:"x"`
		Y               *float64 `json:"y"`
		Text            string   `json:"text"`
		ResourceID      string   `json:"resourceId"`
		AccessibilityID string   `json:"accessibilityId"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid tap arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	devW, devH := effectiveDeviceDimensions(dev)
	hasSemantic := strings.TrimSpace(args.Text) != "" ||
		strings.TrimSpace(args.ResourceID) != "" ||
		strings.TrimSpace(args.AccessibilityID) != ""

	if hasSemantic {
		node, matchedBy, strategy, selector, treeW, treeH, locErr := s.locateSemanticElement(
			ctx, ctrlSender, dev.Serial, args.ResourceID, args.Text, args.AccessibilityID,
		)
		if locErr != nil {
			return errorResult(locErr)
		}
		if treeW > 0 && treeH > 0 {
			devW, devH = treeW, treeH
		}
		cx, cy := boundsCenter(node.Bounds)
		if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionTap,
			X:      cx,
			Y:      cy,
		}); err != nil {
			return errorResult(err)
		}

		semTarget := buildSemanticTargetFromNode(*node, cx, cy, devW, devH)
		s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
			Name:     fmt.Sprintf("Tap %s", describeSelector(selector, node)),
			Type:     protocol.StepTap,
			Strategy: strategy,
			Selector: selector,
			Target:   &semTarget,
		})

		return textResult(map[string]any{
			"ok":         true,
			"serial":     dev.Serial,
			"matchedBy":  matchedBy,
			"clickedX":   cx,
			"clickedY":   cy,
			"bounds":     node.Bounds,
			"resourceId": node.ResourceID,
			"text":       node.Text,
		})
	}

	if args.X == nil || args.Y == nil {
		return errorTextResult("tap requires either semantic selectors (text, resourceId, accessibilityId) or coordinates (x, y)")
	}
	px, py, normX, normY := resolvePixelAndNormCoords(*args.X, *args.Y, devW, devH)
	if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
		Serial: dev.Serial,
		Action: protocol.AutomationActionTap,
		X:      px,
		Y:      py,
	}); err != nil {
		return errorResult(err)
	}

	s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
		Name:     fmt.Sprintf("Tap (%d, %d)", px, py),
		Type:     protocol.StepTap,
		Strategy: protocol.LocatorCoordinates,
		Selector: fmt.Sprintf("%d,%d", px, py),
		Target: &protocol.SemanticTarget{
			NormX: normX,
			NormY: normY,
		},
	})

	return textResult(map[string]any{
		"ok":       true,
		"serial":   dev.Serial,
		"clickedX": px,
		"clickedY": py,
		"normX":    normX,
		"normY":    normY,
	})
}

// --- 10. swipe ---

func (s *Server) toolSwipe(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial     string   `json:"serial"`
		StartX     *float64 `json:"startX"`
		StartY     *float64 `json:"startY"`
		EndX       *float64 `json:"endX"`
		EndY       *float64 `json:"endY"`
		DurationMs int      `json:"durationMs"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid swipe arguments: %v", err)
	}
	if args.StartX == nil || args.StartY == nil || args.EndX == nil || args.EndY == nil {
		return errorTextResult("swipe requires startX, startY, endX, and endY")
	}
	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	devW, devH := effectiveDeviceDimensions(dev)
	isNorm := isNormalizedPair(*args.StartX, *args.StartY) && isNormalizedPair(*args.EndX, *args.EndY)
	var sx, sy, ex, ey int
	var sNormX, sNormY, eNormX, eNormY float64
	if isNorm {
		sNormX, sNormY = clamp01(*args.StartX), clamp01(*args.StartY)
		eNormX, eNormY = clamp01(*args.EndX), clamp01(*args.EndY)
		sx, sy = int(math.Round(sNormX*float64(devW))), int(math.Round(sNormY*float64(devH)))
		ex, ey = int(math.Round(eNormX*float64(devW))), int(math.Round(eNormY*float64(devH)))
	} else {
		sx, sy = int(math.Round(*args.StartX)), int(math.Round(*args.StartY))
		ex, ey = int(math.Round(*args.EndX)), int(math.Round(*args.EndY))
		sNormX, sNormY = clamp01(float64(sx)/float64(devW)), clamp01(float64(sy)/float64(devH))
		eNormX, eNormY = clamp01(float64(ex)/float64(devW)), clamp01(float64(ey)/float64(devH))
	}

	dur := args.DurationMs
	if dur <= 0 {
		dur = 300
	}

	if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
		Serial:     dev.Serial,
		Action:     protocol.AutomationActionSwipe,
		X:          sx,
		Y:          sy,
		EndX:       ex,
		EndY:       ey,
		DurationMs: dur,
	}); err != nil {
		return errorResult(err)
	}

	s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
		Name:     fmt.Sprintf("Swipe (%d,%d)->(%d,%d)", sx, sy, ex, ey),
		Type:     protocol.StepSwipe,
		Strategy: protocol.LocatorCoordinates,
		Target: &protocol.SemanticTarget{
			NormX: sNormX,
			NormY: sNormY,
		},
		EndNormX:   eNormX,
		EndNormY:   eNormY,
		DurationMs: dur,
	})

	return textResult(map[string]any{
		"ok":         true,
		"serial":     dev.Serial,
		"startX":     sx,
		"startY":     sy,
		"endX":       ex,
		"endY":       ey,
		"durationMs": dur,
	})
}

// --- 11. input_text ---

func (s *Server) toolInputText(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial     string `json:"serial"`
		Text       string `json:"text"`
		ResourceID string `json:"resourceId"`
		TargetText string `json:"targetText"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid input_text arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	devW, devH := effectiveDeviceDimensions(dev)
	step := protocol.TestStep{
		Name: fmt.Sprintf("Input text %q", args.Text),
		Type: protocol.StepInputText,
		Text: args.Text,
	}

	var tapX, tapY int
	var matchedBy string
	if strings.TrimSpace(args.ResourceID) != "" || strings.TrimSpace(args.TargetText) != "" {
		node, by, strategy, selector, treeW, treeH, locErr := s.locateSemanticElement(
			ctx, ctrlSender, dev.Serial, args.ResourceID, args.TargetText, "",
		)
		if locErr != nil {
			return errorResult(locErr)
		}
		if treeW > 0 && treeH > 0 {
			devW, devH = treeW, treeH
		}
		tapX, tapY = boundsCenter(node.Bounds)
		matchedBy = by
		if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
			Serial: dev.Serial,
			Action: protocol.AutomationActionTap,
			X:      tapX,
			Y:      tapY,
		}); err != nil {
			return errorResult(err)
		}
		semTarget := buildSemanticTargetFromNode(*node, tapX, tapY, devW, devH)
		step.Strategy = strategy
		step.Selector = selector
		step.Target = &semTarget
	}

	if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
		Serial: dev.Serial,
		Action: protocol.AutomationActionInputText,
		X:      tapX,
		Y:      tapY,
		Text:   args.Text,
	}); err != nil {
		return errorResult(err)
	}

	s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, step)

	out := map[string]any{
		"ok":     true,
		"serial": dev.Serial,
		"text":   args.Text,
	}
	if matchedBy != "" {
		out["matchedBy"] = matchedBy
		out["focusedX"] = tapX
		out["focusedY"] = tapY
	}
	return textResult(out)
}

// --- 12. press_key ---

func (s *Server) toolPressKey(
	ctx context.Context,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial string          `json:"serial"`
		Key    json.RawMessage `json:"key"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid press_key arguments: %v", err)
	}
	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	keyCode, keyLabel, kErr := parseKeyArgument(args.Key)
	if kErr != nil {
		return errorResult(kErr)
	}

	if _, err := s.sendControl(ctx, ctrlSender, mcpActionTimeout, protocol.CtrlAutomationAction, protocol.AutomationActionPayload{
		Serial:  dev.Serial,
		Action:  protocol.AutomationActionKeyEvent,
		KeyCode: keyCode,
	}); err != nil {
		return errorResult(err)
	}

	s.AppendTraceStepForOwner(principal.WorkspaceID, dev.Serial, principal.UserID, protocol.TestStep{
		Name:    "Press key " + keyLabel,
		Type:    protocol.StepKeyEvent,
		KeyCode: keyCode,
	})

	return textResult(map[string]any{
		"ok":      true,
		"serial":  dev.Serial,
		"key":     keyLabel,
		"keyCode": keyCode,
	})
}

func parseKeyArgument(raw json.RawMessage) (int, string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, "", errors.New("key is required")
	}
	var num int
	if err := json.Unmarshal(trimmed, &num); err == nil && num > 0 {
		return num, strconv.Itoa(num), nil
	}
	var str string
	if err := json.Unmarshal(trimmed, &str); err != nil {
		return 0, "", fmt.Errorf("invalid key %s", string(trimmed))
	}
	upper := strings.ToUpper(strings.TrimSpace(str))
	upper = strings.TrimPrefix(upper, "KEYCODE_")
	switch upper {
	case "HOME":
		return 3, "HOME", nil
	case "BACK":
		return 4, "BACK", nil
	case "ENTER", "RETURN":
		return 66, "ENTER", nil
	case "POWER":
		return 26, "POWER", nil
	case "VOLUME_UP", "VOLUMEUP":
		return 24, "VOLUME_UP", nil
	case "VOLUME_DOWN", "VOLUMEDOWN":
		return 25, "VOLUME_DOWN", nil
	case "VOLUME_MUTE", "MUTE":
		return 164, "VOLUME_MUTE", nil
	case "BACKSPACE", "DEL", "DELETE":
		return 67, "BACKSPACE", nil
	case "APP_SWITCH", "RECENTS", "RECENT":
		return 187, "APP_SWITCH", nil
	case "WAKEUP":
		return 224, "WAKEUP", nil
	default:
		if parsed, pErr := strconv.Atoi(upper); pErr == nil && parsed > 0 {
			return parsed, upper, nil
		}
		return 0, "", fmt.Errorf("unsupported key %q (expected HOME, BACK, ENTER, POWER, VOLUME_UP, VOLUME_DOWN, or numeric keyCode)", str)
	}
}

// --- 13. push_file ---

func (s *Server) toolPushFile(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial     string `json:"serial"`
		FilePath   string `json:"filePath"`
		FileName   string `json:"fileName"`
		DataBase64 string `json:"dataBase64"`
		TargetDir  string `json:"targetDir"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid push_file arguments: %v", err)
	}

	localPath := strings.TrimSpace(args.FilePath)
	rawB64 := strings.TrimSpace(args.DataBase64)
	if localPath != "" && rawB64 != "" {
		return errorTextResult("provide either filePath (direct loopback only) or dataBase64, not both")
	}
	if localPath == "" && rawB64 == "" {
		return errorTextResult("either filePath (direct loopback only) or dataBase64 + fileName is required")
	}
	// CRITICAL: verify direct unproxied loopback BEFORE touching filesystem or probing device/file existence!
	if localPath != "" {
		if err := verifyDirectLoopbackRequest(httpReq); err != nil {
			return errorResult(err)
		}
		if err := checkSensitiveServerLocalPath(localPath); err != nil {
			return errorResult(err)
		}
	}

	dev, ctrlSender, err := s.resolveControllableOnlineDevice(ctx, principal, args.Serial)
	if err != nil {
		return errorResult(err)
	}

	platform := dev.EffectivePlatform()
	if platform != protocol.PlatformAndroid && platform != protocol.PlatformHarmonyOS {
		return errorTextResult("push_file is not supported on platform %q", platform)
	}

	targetDir := strings.TrimSpace(args.TargetDir)
	if targetDir == "" {
		if platform == protocol.PlatformHarmonyOS {
			targetDir = "/data/local/tmp/Download"
		} else {
			targetDir = "/sdcard/Download"
		}
	} else {
		cleaned, dErr := validateMCPTargetDir(targetDir)
		if dErr != nil {
			return errorResult(dErr)
		}
		targetDir = cleaned
	}

	var (
		resolvedPath string
		fileName     string
		cleanupTmp   func()
	)
	if rawB64 != "" {
		cleanName, fnErr := sanitizeUploadedFileName(args.FileName, "upload.bin")
		if fnErr != nil {
			return errorResult(fnErr)
		}
		ext := strings.ToLower(filepath.Ext(cleanName))
		tmpPath, _, tmpErr := writeBoundedBase64TempFile(rawB64, "aerotest-mcp-push-*"+ext, false)
		if tmpErr != nil {
			return errorResult(tmpErr)
		}
		resolvedPath = tmpPath
		fileName = cleanName
		cleanupTmp = func() { _ = os.Remove(tmpPath) }
	} else {
		safePath, safeName, _, safeErr := resolveSafeLoopbackLocalFile(localPath, false)
		if safeErr != nil {
			return errorResult(safeErr)
		}
		if strings.TrimSpace(args.FileName) != "" {
			cleanName, fnErr := sanitizeUploadedFileName(args.FileName, safeName)
			if fnErr != nil {
				return errorResult(fnErr)
			}
			safeName = cleanName
		}
		resolvedPath = safePath
		fileName = safeName
	}
	if cleanupTmp != nil {
		defer cleanupTmp()
	}

	pl := protocol.FilePushPayload{
		Serial:    dev.Serial,
		FileName:  fileName,
		TargetDir: targetDir,
	}
	isEmbedded := false
	if agInfo, ok := s.hub.AgentInfo(dev.AgentID); ok && agInfo.Embedded {
		isEmbedded = true
		pl.LocalPath = resolvedPath
	}

	var transferID string
	if s.registerTransfer != nil {
		tID, tErr := s.registerTransfer(resolvedPath, fileName, mcpTransferTTL)
		if tErr != nil && !isEmbedded {
			return errorResult(tErr)
		}
		transferID = tID
		pl.TransferID = transferID
	} else if !isEmbedded {
		pl.LocalPath = resolvedPath
	}
	defer func() {
		if transferID != "" && s.deleteTransfer != nil {
			s.deleteTransfer(transferID)
		}
	}()

	ack, err := s.sendControl(ctx, ctrlSender, mcpFilePushTimeout, protocol.CtrlFilePush, pl)
	if err != nil {
		return errorResult(err)
	}
	pushRes, err := protocol.DecodeControlAckData[protocol.FilePushResult](ack)
	if err != nil {
		return errorResult(err)
	}
	s.audit(httpReq, principal, "mcp.file.push", "device", dev.Serial, fmt.Sprintf("remotePath=%s size=%d", pushRes.RemotePath, pushRes.SizeBytes))

	return textResult(map[string]any{
		"ok":         true,
		"serial":     dev.Serial,
		"fileName":   fileName,
		"remotePath": pushRes.RemotePath,
		"sizeBytes":  pushRes.SizeBytes,
	})
}

func validateMCPTargetDir(raw string) (string, error) {
	cleaned := path.Clean(strings.TrimSpace(raw))
	if !strings.HasPrefix(cleaned, "/") || strings.Contains(raw, "..") || !mcpSafeTargetDirRe.MatchString(cleaned) {
		return "", fmt.Errorf("invalid targetDir %q", raw)
	}
	for _, root := range []string{"/sdcard", "/storage/emulated/0", "/data/local/tmp"} {
		if cleaned == root || strings.HasPrefix(cleaned, root+"/") {
			return cleaned, nil
		}
	}
	return "", fmt.Errorf("invalid targetDir %q: must be under /sdcard or /data/local/tmp", raw)
}

// --- 14. request_human_takeover ---

func (s *Server) toolRequestHumanTakeover(
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	var args struct {
		Serial string `json:"serial"`
		Reason string `json:"reason"`
		Clear  bool   `json:"clear"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid request_human_takeover arguments: %v", err)
	}
	serial := strings.TrimSpace(args.Serial)
	if serial == "" {
		return errorTextResult("serial is required")
	}

	dev, exists := s.hub.GetDevice(principal.WorkspaceID, serial)
	if !exists {
		return errorTextResult("device %q not found in workspace %q", serial, principal.WorkspaceID)
	}
	if dev.State == protocol.DeviceStateBusy {
		isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
		if !isOwner {
			return errorTextResult("device %q is currently leased by another user; call acquire_device_lease with takeover=true first if authorized", dev.Serial)
		}
		if dev.Lease.SessionID != "" {
			s.hub.TouchLease(dev.Lease.SessionID)
		}
	}

	reason := strings.TrimSpace(args.Reason)
	if args.Clear {
		reason = ""
	} else if reason == "" {
		return errorTextResult("reason must not be empty unless clear=true")
	}

	updated, err := s.hub.SetHumanTakeover(principal.WorkspaceID, dev.Serial, reason)
	if err != nil {
		return errorResult(err)
	}
	s.audit(httpReq, principal, "mcp.human_takeover", "device", dev.Serial, fmt.Sprintf("reason=%q", updated.HumanTakeoverReason))

	return textResult(map[string]any{
		"ok":                  true,
		"serial":              updated.Serial,
		"humanTakeoverReason": updated.HumanTakeoverReason,
		"humanTakeoverAt":     updated.HumanTakeoverAt,
	})
}

// --- 15. export_session_to_testcase ---

func (s *Server) toolExportSessionToTestCase(
	ctx context.Context,
	httpReq *http.Request,
	principal auth.Principal,
	rawArgs json.RawMessage,
) ToolCallResult {
	if s.store == nil {
		return errorTextResult("persistence store is not configured")
	}

	var args struct {
		Serial      string              `json:"serial"`
		Name        string              `json:"name"`
		ProjectID   string              `json:"projectId"`
		Description string              `json:"description"`
		Steps       []protocol.TestStep `json:"steps"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return errorTextResult("invalid export_session_to_testcase arguments: %v", err)
	}
	serial := strings.TrimSpace(args.Serial)
	name := strings.TrimSpace(args.Name)
	if serial == "" || name == "" {
		return errorTextResult("serial and name are required")
	}

	steps := args.Steps
	if len(steps) == 0 {
		if dev, ok := s.hub.GetDevice(principal.WorkspaceID, serial); ok && dev.State == protocol.DeviceStateBusy {
			isOwner := dev.Lease != nil && principal.UserID != "" && dev.Lease.OwnerUserID == principal.UserID
			if !isOwner {
				return errorTextResult("forbidden: device %q is currently leased by another user", dev.Serial)
			}
		}
		recorded, traceOwnerID, hasTrace := s.RecordedTraceWithOwner(principal.WorkspaceID, serial)
		if !hasTrace || len(recorded) == 0 {
			return errorTextResult("no recorded MCP Action Trace found for device %q and no explicit steps array provided", serial)
		}
		callerID := strings.TrimSpace(principal.UserID)
		if traceOwnerID != "" && traceOwnerID != callerID {
			return errorTextResult("forbidden: recorded MCP Action Trace for device %q belongs to another user", serial)
		}
		steps = recorded
	}

	normalizedSteps := make([]protocol.TestStep, len(steps))
	for i, st := range steps {
		st = cloneStep(st)
		st.Order = i + 1
		if strings.TrimSpace(st.ID) == "" {
			st.ID = fmt.Sprintf("step_%d", i+1)
		}
		if strings.TrimSpace(st.Name) == "" {
			st.Name = fmt.Sprintf("Step %d (%s)", i+1, st.Type)
		}
		normalizedSteps[i] = st
	}

	projectID := strings.TrimSpace(args.ProjectID)
	if projectID == "" {
		projectID = protocol.DefaultProjectID
	}
	if _, pErr := s.store.GetProject(ctx, principal.WorkspaceID, projectID); pErr != nil {
		if errors.Is(pErr, store.ErrNotFound) && projectID == protocol.DefaultProjectID {
			nowMs := time.Now().UnixMilli()
			_ = s.store.CreateProject(ctx, protocol.Project{
				ID:          protocol.DefaultProjectID,
				WorkspaceID: principal.WorkspaceID,
				Name:        protocol.DefaultProjectName,
				Description: "Auto-initialized default project",
				CreatedAt:   nowMs,
				UpdatedAt:   nowMs,
			})
		} else {
			return errorTextResult("project %q not found: %v", projectID, pErr)
		}
	}

	platform := protocol.PlatformAndroid
	if dev, ok := s.hub.GetDevice(principal.WorkspaceID, serial); ok {
		platform = dev.EffectivePlatform()
	}

	caseID, err := randomMCPID("tc_mcp_", 8)
	if err != nil {
		return errorResult(err)
	}
	desc := strings.TrimSpace(args.Description)
	if desc == "" {
		desc = fmt.Sprintf("Exported from AeroTest MCP session on device %s", serial)
	}
	nowMs := time.Now().UnixMilli()

	tc := protocol.TestCase{
		ID:          caseID,
		WorkspaceID: principal.WorkspaceID,
		ProjectID:   projectID,
		Name:        name,
		Description: desc,
		Platform:    platform,
		Tags:        []string{"mcp-generated"},
		Steps:       normalizedSteps,
		CreatedAt:   nowMs,
		UpdatedAt:   nowMs,
	}
	if err := s.store.CreateOrUpdateTestCase(ctx, tc); err != nil {
		return errorResult(err)
	}
	s.audit(httpReq, principal, "mcp.testcase.export", "test_case", tc.ID, fmt.Sprintf("serial=%s steps=%d", serial, len(normalizedSteps)))

	return textResult(map[string]any{
		"ok":        true,
		"caseId":    tc.ID,
		"projectId": tc.ProjectID,
		"name":      tc.Name,
		"platform":  tc.Platform,
		"stepCount": len(tc.Steps),
	})
}

// --- Semantic UI Element Lookup & Image Helpers ---

func (s *Server) locateSemanticElement(
	ctx context.Context,
	ctrlSender hub.ControlSender,
	serial, resourceID, text, accessibilityID string,
) (node *protocol.UINode, matchedBy string, strategy protocol.LocatorStrategy, selector string, width, height int, err error) {
	ack, dumpErr := s.sendControl(ctx, ctrlSender, mcpUIDumpTimeout, protocol.CtrlUIDump, protocol.UIDumpPayload{
		Serial: serial,
	})
	if dumpErr != nil {
		return nil, "", "", "", 0, 0, dumpErr
	}
	tree, decErr := protocol.DecodeControlAckData[protocol.UIHierarchyResult](ack)
	if decErr != nil {
		return nil, "", "", "", 0, 0, decErr
	}

	resID := strings.TrimSpace(resourceID)
	txt := strings.TrimSpace(text)
	accID := strings.TrimSpace(accessibilityID)

	// 1. Primary exact locator strategies
	if resID != "" {
		if n, by, lErr := automation.LocateNode(tree, protocol.LocatorID, resID, nil); lErr == nil && n != nil {
			return n, by, protocol.LocatorID, resID, tree.Width, tree.Height, nil
		}
	}
	if accID != "" {
		if n, by, lErr := automation.LocateNode(tree, protocol.LocatorAccessibilityID, accID, nil); lErr == nil && n != nil {
			return n, by, protocol.LocatorAccessibilityID, accID, tree.Width, tree.Height, nil
		}
	}
	if txt != "" {
		if n, by, lErr := automation.LocateNode(tree, protocol.LocatorText, txt, nil); lErr == nil && n != nil {
			return n, by, protocol.LocatorText, txt, tree.Width, tree.Height, nil
		}
	}

	// 2. Multi-attribute semantic scorer
	sem := protocol.SemanticTarget{
		ResourceID:     resID,
		ResourceIDTail: protocol.ExtractResourceIDTail(resID),
		Text:           txt,
		ContentDesc:    accID,
	}
	if sem.ContentDesc == "" {
		sem.ContentDesc = txt
	}
	if n, by, lErr := automation.LocateNode(tree, protocol.LocatorSemantic, "", &sem); lErr == nil && n != nil {
		strat, sel := chooseRecordedStrategy(resID, txt, accID, *n)
		return n, by, strat, sel, tree.Width, tree.Height, nil
	}

	// 3. Case-insensitive substring fallback for text / accessibilityId
	needle := txt
	if needle == "" {
		needle = accID
	}
	if needle != "" {
		needleLower := strings.ToLower(needle)
		if found := findNodeSubstringDFS(&tree.Root, needleLower); found != nil {
			strat, sel := chooseRecordedStrategy(resID, txt, accID, *found)
			return found, "textContains", strat, sel, tree.Width, tree.Height, nil
		}
	}

	return nil, "", "", "", tree.Width, tree.Height, fmt.Errorf("element not found on device %s (resourceId=%q text=%q accessibilityId=%q)", serial, resID, txt, accID)
}

func chooseRecordedStrategy(resID, txt, accID string, matched protocol.UINode) (protocol.LocatorStrategy, string) {
	if resID != "" {
		return protocol.LocatorID, resID
	}
	if strings.TrimSpace(matched.ResourceID) != "" {
		return protocol.LocatorID, strings.TrimSpace(matched.ResourceID)
	}
	if strings.TrimSpace(matched.Text) != "" {
		return protocol.LocatorText, strings.TrimSpace(matched.Text)
	}
	if accID != "" || strings.TrimSpace(matched.ContentDesc) != "" {
		sel := strings.TrimSpace(matched.ContentDesc)
		if sel == "" {
			sel = accID
		}
		return protocol.LocatorAccessibilityID, sel
	}
	return protocol.LocatorText, txt
}

func findNodeSubstringDFS(n *protocol.UINode, needleLower string) *protocol.UINode {
	if n == nil {
		return nil
	}
	// Prefer deeper leaf/interactive child matches over outer root containers.
	for i := range n.Children {
		if childMatch := findNodeSubstringDFS(&n.Children[i], needleLower); childMatch != nil {
			return childMatch
		}
	}
	if strings.ToLower(strings.TrimSpace(n.ClassName)) == "hierarchy" {
		return nil
	}
	if strings.Contains(strings.ToLower(n.Text), needleLower) ||
		strings.Contains(strings.ToLower(n.ContentDesc), needleLower) {
		cp := *n
		return &cp
	}
	return nil
}

func buildSemanticTargetFromNode(n protocol.UINode, cx, cy, devW, devH int) protocol.SemanticTarget {
	var normX, normY float64
	if devW > 0 {
		normX = clamp01(float64(cx) / float64(devW))
	}
	if devH > 0 {
		normY = clamp01(float64(cy) / float64(devH))
	}
	return protocol.SemanticTarget{
		PackageName:         n.PackageName,
		ResourceID:          n.ResourceID,
		ResourceIDTail:      protocol.ExtractResourceIDTail(n.ResourceID),
		Text:                n.Text,
		ContentDesc:         n.ContentDesc,
		ClassName:           n.ClassName,
		SemanticFingerprint: n.Locators.SemanticFingerprint,
		NormX:               normX,
		NormY:               normY,
	}
}

func describeSelector(selector string, node *protocol.UINode) string {
	if s := strings.TrimSpace(selector); s != "" {
		return s
	}
	if node != nil {
		if node.Text != "" {
			return node.Text
		}
		if node.ResourceID != "" {
			return node.ResourceID
		}
	}
	return "element"
}

func effectiveDeviceDimensions(dev protocol.DeviceSnapshot) (int, int) {
	w, h := dev.Width, dev.Height
	if w <= 0 {
		w = 1080
	}
	if h <= 0 {
		h = 2400
	}
	return w, h
}

func boundsCenter(b protocol.UIBounds) (int, int) {
	return (b.Left + b.Right) / 2, (b.Top + b.Bottom) / 2
}

func isNormalizedPair(x, y float64) bool {
	return x >= 0 && x <= 1.0 && y >= 0 && y <= 1.0 && (x < 1.0 || y < 1.0)
}

func resolvePixelAndNormCoords(x, y float64, devW, devH int) (px, py int, normX, normY float64) {
	if isNormalizedPair(x, y) {
		normX, normY = clamp01(x), clamp01(y)
		px = int(math.Round(normX * float64(devW)))
		py = int(math.Round(normY * float64(devH)))
		return px, py, normX, normY
	}
	px = int(math.Round(x))
	py = int(math.Round(y))
	normX = clamp01(float64(px) / float64(devW))
	normY = clamp01(float64(py) / float64(devH))
	return px, py, normX, normY
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*10000) / 10000
}

func decodeCleanB64(b64 string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(b64))
	if cleaned == "" {
		return nil, errors.New("empty base64 payload")
	}
	return base64.StdEncoding.DecodeString(cleaned)
}

func resizeScreenshotForLLM(raw []byte, maxDim, quality int) ([]byte, int, int, error) {
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\r', '\n'}) {
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode screenshot image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxMCPDecodeImageDim || cfg.Height > maxMCPDecodeImageDim ||
		int64(cfg.Width)*int64(cfg.Height) > maxMCPDecodeImagePixels {
		return nil, 0, 0, fmt.Errorf("screenshot dimensions %dx%d exceed safe decode limit (%dx%d / 32MP)",
			cfg.Width, cfg.Height, maxMCPDecodeImageDim, maxMCPDecodeImageDim)
	}
	srcImg, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode screenshot image: %w", err)
	}
	b := srcImg.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, errors.New("invalid zero-dimension screenshot")
	}

	scale := 1.0
	if maxDim > 0 && (srcW > maxDim || srcH > maxDim) {
		if srcW >= srcH {
			scale = float64(maxDim) / float64(srcW)
		} else {
			scale = float64(maxDim) / float64(srcH)
		}
	}

	outImg := srcImg
	outW, outH := srcW, srcH
	if scale < 0.999 {
		outW = max(1, int(math.Round(float64(srcW)*scale)))
		outH = max(1, int(math.Round(float64(srcH)*scale)))
		outImg = bilinearDownscale(srcImg, outW, outH)
	} else if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff && len(raw) <= 512*1024 {
		return bytes.Clone(raw), outW, outH, nil
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, fmt.Errorf("encode screenshot jpeg: %w", err)
	}
	return buf.Bytes(), outW, outH, nil
}

// verifyDirectLoopbackRequest enforces that server-local `filePath` access in MCP `install_app` and `push_file`
// is ONLY permitted on direct, unproxied loopback HTTP connections:
//  1. RemoteAddr IP must be 127.0.0.1 or ::1 (loopback)
//  2. Host (and any Origin / Referer headers) must be loopback (127.0.0.1, localhost, or ::1)
//  3. ZERO Forwarded, X-Forwarded-*, X-Real-IP, CF-Connecting-IP, or True-Client-IP headers may exist
func verifyDirectLoopbackRequest(r *http.Request) error {
	if r == nil {
		return errors.New("forbidden: server-local filePath is restricted to direct unproxied loopback requests; provide dataBase64 + fileName instead")
	}

	for hdrName := range r.Header {
		lower := strings.ToLower(strings.TrimSpace(hdrName))
		if lower == "forwarded" ||
			lower == "x-real-ip" ||
			lower == "cf-connecting-ip" ||
			lower == "true-client-ip" ||
			strings.HasPrefix(lower, "x-forwarded-") {
			return errors.New("forbidden: server-local filePath is disabled behind reverse proxies; provide dataBase64 + fileName instead")
		}
	}

	remoteIP, ok := parseLoopbackRemoteAddr(r.RemoteAddr)
	if !ok || !remoteIP.IsLoopback() {
		return errors.New("forbidden: server-local filePath is restricted to direct loopback clients (127.0.0.1 / ::1); provide dataBase64 + fileName instead")
	}

	hostOnly, hostOK := extractMCPHostOnly(r.Host)
	if !hostOK || !isMCPLoopbackHostname(hostOnly) {
		return errors.New("forbidden: server-local filePath requires a loopback Host header; provide dataBase64 + fileName instead")
	}

	for _, hdrKey := range []string{"Origin", "Referer"} {
		for _, rawVal := range r.Header[hdrKey] {
			trimmed := strings.TrimSpace(rawVal)
			if trimmed == "" {
				return fmt.Errorf("forbidden: empty %s header on server-local filePath request", hdrKey)
			}
			u, err := url.Parse(trimmed)
			if err != nil || u.Host == "" || !isMCPLoopbackHostname(u.Hostname()) {
				return fmt.Errorf("forbidden: non-loopback %s header on server-local filePath request", hdrKey)
			}
		}
	}

	return nil
}

func parseLoopbackRemoteAddr(remoteAddr string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return netip.Addr{}, false
	}
	host := trimmed
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	clean := ip.WithZone("").Unmap()
	if clean != netip.MustParseAddr("127.0.0.1") && clean != netip.MustParseAddr("::1") {
		return netip.Addr{}, false
	}
	return clean, true
}

func extractMCPHostOnly(hostPort string) (string, bool) {
	trimmed := strings.TrimSpace(hostPort)
	if trimmed == "" {
		return "", false
	}
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		h = strings.Trim(h, "[]")
		return h, h != ""
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
		return inner, inner != ""
	}
	if strings.Contains(trimmed, ":") {
		return "", false
	}
	return trimmed, true
}

func isMCPLoopbackHostname(h string) bool {
	clean := strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]"))
	return clean == "127.0.0.1" || clean == "::1" || clean == "localhost"
}

func checkSensitiveServerLocalPath(rawPath string) error {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return errors.New("invalid empty or null-byte filePath")
	}
	clean := filepath.ToSlash(filepath.Clean(trimmed))
	lower := strings.ToLower(clean)
	baseLower := strings.ToLower(filepath.Base(clean))

	for _, blockedPrefix := range []string{
		"/etc/",
		"/private/etc/",
		"/var/run/",
		"/private/var/run/",
		"/run/",
		"/proc/",
		"/sys/",
		"/dev/",
		"/root/",
		"/boot/",
	} {
		dirTrim := strings.TrimSuffix(blockedPrefix, "/")
		if lower == dirTrim || strings.HasPrefix(lower, blockedPrefix) {
			return fmt.Errorf("forbidden: access to sensitive system path %q is blocked", blockedPrefix)
		}
	}

	for _, seg := range strings.Split(lower, "/") {
		switch seg {
		case ".ssh", ".aws", ".gnupg", ".kube", ".git", ".docker":
			return fmt.Errorf("forbidden: access to sensitive credential/repository directory %q is blocked", seg)
		}
	}

	if strings.Contains(lower, "aerotest.db") ||
		baseLower == ".env" ||
		strings.HasPrefix(baseLower, ".env.") ||
		strings.HasSuffix(baseLower, ".env") ||
		baseLower == "id_rsa" ||
		baseLower == "id_ed25519" ||
		baseLower == "id_ecdsa" ||
		baseLower == "authorized_keys" ||
		baseLower == "known_hosts" ||
		baseLower == "passwd" ||
		baseLower == "shadow" ||
		baseLower == "master.passwd" ||
		baseLower == "sudoers" {
		return fmt.Errorf("forbidden: access to sensitive file %q is blocked", filepath.Base(clean))
	}

	return nil
}

func resolveSafeLoopbackLocalFile(localPath string, requireNonEmpty bool) (resolvedPath string, fileName string, sizeBytes int64, err error) {
	if err := checkSensitiveServerLocalPath(localPath); err != nil {
		return "", "", 0, err
	}
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return "", "", 0, fmt.Errorf("resolve filePath: %w", err)
	}
	if err := checkSensitiveServerLocalPath(absPath); err != nil {
		return "", "", 0, err
	}

	linfo, statErr := os.Lstat(absPath)
	if statErr != nil {
		return "", "", 0, fmt.Errorf("filePath %q is not accessible", filepath.Base(absPath))
	}
	if !linfo.Mode().IsRegular() {
		return "", "", 0, fmt.Errorf("filePath %q must be a regular file (symlinks and directories are rejected)", filepath.Base(absPath))
	}
	if requireNonEmpty && linfo.Size() == 0 {
		return "", "", 0, fmt.Errorf("filePath %q must not be empty", filepath.Base(absPath))
	}

	realPath, symErr := filepath.EvalSymlinks(absPath)
	if symErr != nil {
		return "", "", 0, fmt.Errorf("resolve symlinks for %q: %w", filepath.Base(absPath), symErr)
	}
	if err := checkSensitiveServerLocalPath(realPath); err != nil {
		return "", "", 0, err
	}
	rinfo, rErr := os.Stat(realPath)
	if rErr != nil || !rinfo.Mode().IsRegular() {
		return "", "", 0, fmt.Errorf("resolved filePath %q must be a regular file", filepath.Base(absPath))
	}
	if requireNonEmpty && rinfo.Size() == 0 {
		return "", "", 0, fmt.Errorf("filePath %q must not be empty", filepath.Base(absPath))
	}

	cleanName, fnErr := sanitizeUploadedFileName(filepath.Base(absPath), "upload.bin")
	if fnErr != nil {
		return "", "", 0, fnErr
	}
	return realPath, cleanName, rinfo.Size(), nil
}

func defaultInstallFileName(platform string) string {
	switch platform {
	case protocol.PlatformHarmonyOS:
		return "package.hap"
	case protocol.PlatformIOS:
		return "package.ipa"
	default:
		return "package.apk"
	}
}

func sanitizeUploadedFileName(rawName, fallback string) (string, error) {
	trimmed := strings.TrimSpace(rawName)
	if trimmed == "" {
		trimmed = fallback
	}
	base := filepath.Base(strings.ReplaceAll(trimmed, "\\", "/"))
	if base == "" || base == "." || base == ".." {
		return "", errors.New("invalid fileName")
	}
	if !mcpSafeFileNameRe.MatchString(base) {
		var b strings.Builder
		for _, r := range base {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		base = strings.Trim(b.String(), "._")
		if base == "" {
			base = fallback
		}
	}
	if err := checkSensitiveServerLocalPath(base); err != nil {
		return "", err
	}
	return base, nil
}

func writeBoundedBase64TempFile(rawB64, pattern string, requireNonEmpty bool) (string, int64, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, strings.TrimSpace(rawB64))
	if cleaned == "" {
		return "", 0, errors.New("dataBase64 must not be empty")
	}
	if base64.StdEncoding.DecodedLen(len(cleaned)) > maxMCPInlineFileBytes+4 {
		return "", 0, fmt.Errorf("dataBase64 exceeds maximum %d MiB limit", maxMCPInlineFileBytes>>20)
	}
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
		if err != nil {
			return "", 0, fmt.Errorf("invalid dataBase64 payload: %w", err)
		}
	}
	if len(decoded) > maxMCPInlineFileBytes {
		return "", 0, fmt.Errorf("decoded file size %d bytes exceeds maximum %d MiB limit", len(decoded), maxMCPInlineFileBytes>>20)
	}
	if requireNonEmpty && len(decoded) == 0 {
		return "", 0, errors.New("decoded file payload must not be empty")
	}

	tmpFile, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", 0, fmt.Errorf("create temp upload file: %w", err)
	}
	tmpPath := tmpFile.Name()
	n, wErr := tmpFile.Write(decoded)
	cErr := tmpFile.Close()
	if wErr != nil || cErr != nil || n != len(decoded) {
		_ = os.Remove(tmpPath)
		if wErr != nil {
			return "", 0, fmt.Errorf("write temp upload file: %w", wErr)
		}
		return "", 0, fmt.Errorf("close temp upload file: %v", cErr)
	}
	return tmpPath, int64(len(decoded)), nil
}

func bilinearDownscale(src image.Image, dstW, dstH int) *image.RGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	minX, minY := b.Min.X, b.Min.Y
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*yRatio - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		if y0 < 0 {
			y0, fy = 0, 0
		}
		if y1 >= srcH {
			y1 = srcH - 1
		}
		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*xRatio - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			x1 := x0 + 1
			if x0 < 0 {
				x0, fx = 0, 0
			}
			if x1 >= srcW {
				x1 = srcW - 1
			}

			r00, g00, b00, a00 := src.At(minX+x0, minY+y0).RGBA()
			r10, g10, b10, a10 := src.At(minX+x1, minY+y0).RGBA()
			r01, g01, b01, a01 := src.At(minX+x0, minY+y1).RGBA()
			r11, g11, b11, a11 := src.At(minX+x1, minY+y1).RGBA()

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11 + 128) / 257),
				G: uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11 + 128) / 257),
				B: uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11 + 128) / 257),
				A: uint8((float64(a00)*w00 + float64(a10)*w10 + float64(a01)*w01 + float64(a11)*w11 + 128) / 257),
			})
		}
	}
	return dst
}

func randomMCPID(prefix string, numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(buf), nil
}
