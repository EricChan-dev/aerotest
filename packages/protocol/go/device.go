package protocol

import "strings"

// DefaultWorkspaceID 是开源社区版单工作区默认标识；企业版通过 AuthProvider 注入多租户 WorkspaceID。
const DefaultWorkspaceID = "default"

const (
	PlatformAndroid   = "android"
	PlatformIOS       = "ios"
	PlatformHarmonyOS = "harmonyos"

	ConnectionUSB  = "usb"
	ConnectionWiFi = "wifi"
)

type DeviceState string

const (
	DeviceStateOffline DeviceState = "OFFLINE"
	DeviceStateIdle    DeviceState = "IDLE"
	DeviceStateBusy    DeviceState = "BUSY"
)

const (
	HealthAlertNone                = ""
	HealthAlertHighTemp            = "high_temp"
	HealthAlertProlongedFullCharge = "prolonged_full_charge"
)

type LeaseInfo struct {
	SessionID    string `json:"sessionId"`
	LeaseID      string `json:"leaseId"`
	OwnerUserID  string `json:"ownerUserId"`
	OwnerName    string `json:"ownerName"`
	AcquiredAt   int64  `json:"acquiredAt"`
	LastActiveAt int64  `json:"lastActiveAt"`
}

type DeviceSnapshot struct {
	Serial              string      `json:"serial"`
	WorkspaceID         string      `json:"workspaceId"`
	AgentID             string      `json:"agentId"`
	Alias               string      `json:"alias"`
	Platform            string      `json:"platform"`
	ConnectionType      string      `json:"connectionType,omitempty"`
	WDAURL              string      `json:"wdaUrl,omitempty"`
	Brand               string      `json:"brand"`
	Model               string      `json:"model"`
	AndroidVersion      string      `json:"androidVersion"`
	OSVersion           string      `json:"osVersion,omitempty"`
	SDKInt              int         `json:"sdkInt"`
	ABI                 string      `json:"abi"`
	Width               int         `json:"width"`
	Height              int         `json:"height"`
	Battery             int         `json:"battery"`
	BatteryTempC        float64     `json:"batteryTempC,omitempty"`
	FullChargeSince     int64       `json:"fullChargeSince,omitempty"`
	HealthAlert         string      `json:"healthAlert,omitempty"`
	FlagSecure          bool        `json:"flagSecure,omitempty"`
	HumanTakeoverReason string      `json:"humanTakeoverReason,omitempty"`
	HumanTakeoverAt     int64       `json:"humanTakeoverAt,omitempty"`
	TouchFallback       bool        `json:"touchFallback,omitempty"`
	State               DeviceState `json:"state"`
	Lease               *LeaseInfo  `json:"lease,omitempty"`
	LastOnlineAt        int64       `json:"lastOnlineAt"`
}

// EffectivePlatform returns "harmonyos", "ios", or "android" (defaulting backward-compatibly to "android", or "ios" when Brand is Apple).
func (d DeviceSnapshot) EffectivePlatform() string {
	trimmed := strings.TrimSpace(d.Platform)
	if strings.EqualFold(trimmed, PlatformHarmonyOS) {
		return PlatformHarmonyOS
	}
	switch strings.ToLower(trimmed) {
	case PlatformIOS:
		return PlatformIOS
	case PlatformAndroid:
		return PlatformAndroid
	}
	if strings.EqualFold(strings.TrimSpace(d.Brand), "Apple") {
		return PlatformIOS
	}
	return PlatformAndroid
}

// IsHarmonyOS returns true when the device is HarmonyOS NEXT (platform == "harmonyos")
// or HarmonyOS 2.0–4.2 dual-framework (OSVersion contains "harmonyos").
func (d DeviceSnapshot) IsHarmonyOS() bool {
	return d.EffectivePlatform() == PlatformHarmonyOS ||
		strings.Contains(strings.ToLower(d.OSVersion), "harmonyos")
}

// EffectiveConnectionType returns "wifi" or "usb" (defaulting backward-compatibly to "usb").
func (d DeviceSnapshot) EffectiveConnectionType() string {
	switch strings.ToLower(strings.TrimSpace(d.ConnectionType)) {
	case ConnectionWiFi, "network":
		return ConnectionWiFi
	default:
		return ConnectionUSB
	}
}

type AgentInfo struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Version     string `json:"version"`
	Embedded    bool   `json:"embedded"`
	LastSeenAt  int64  `json:"lastSeenAt"`
}

type QualityPresetName string

const (
	QualityFluent   QualityPresetName = "fluent"
	QualityHD       QualityPresetName = "hd"
	QualityOriginal QualityPresetName = "original"
)

type QualityConfig struct {
	MaxSize uint16 `json:"maxSize"`
	BitRate uint32 `json:"bitRate"`
	MaxFPS  uint16 `json:"maxFps"`
}

func ResolveQualityPreset(preset QualityPresetName) QualityConfig {
	switch preset {
	case QualityFluent:
		return QualityConfig{MaxSize: 544, BitRate: 1_500_000, MaxFPS: 30}
	case QualityOriginal:
		return QualityConfig{MaxSize: 1088, BitRate: 6_000_000, MaxFPS: 60}
	case QualityHD:
		fallthrough
	default:
		return QualityConfig{MaxSize: 720, BitRate: 3_000_000, MaxFPS: 60}
	}
}

// AlignMacroblock16 将分辨率向下对齐至 16 的整数倍（下限 128），避免展锐等硬件 H.264 编码器报宏块尺寸异常。
func AlignMacroblock16(size uint16) uint16 {
	if size < 128 {
		return 128
	}
	return size &^ 15
}
