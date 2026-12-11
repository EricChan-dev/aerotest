package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

func TestResolveQualityPreset(t *testing.T) {
	tests := []struct {
		name        string
		preset      protocol.QualityPresetName
		wantMaxSize uint16
		wantBitRate uint32
		wantMaxFPS  uint16
	}{
		{
			name:        "fluent 540p",
			preset:      protocol.QualityFluent,
			wantMaxSize: 544, // 16-pixel macroblock aligned near 540p
			wantBitRate: 1_500_000,
			wantMaxFPS:  30,
		},
		{
			name:        "hd 720p",
			preset:      protocol.QualityHD,
			wantMaxSize: 720, // 720 % 16 == 0
			wantBitRate: 3_000_000,
			wantMaxFPS:  60,
		},
		{
			name:        "original 1080p",
			preset:      protocol.QualityOriginal,
			wantMaxSize: 1088, // 16-pixel macroblock aligned near 1080p
			wantBitRate: 6_000_000,
			wantMaxFPS:  60,
		},
		{
			name:        "unknown defaults to hd",
			preset:      protocol.QualityPresetName("invalid"),
			wantMaxSize: 720,
			wantBitRate: 3_000_000,
			wantMaxFPS:  60,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := protocol.ResolveQualityPreset(tc.preset)
			if cfg.MaxSize != tc.wantMaxSize || cfg.BitRate != tc.wantBitRate || cfg.MaxFPS != tc.wantMaxFPS {
				t.Fatalf("ResolveQualityPreset(%q) = %+v, want maxSize=%d bitRate=%d maxFPS=%d",
					tc.preset, cfg, tc.wantMaxSize, tc.wantBitRate, tc.wantMaxFPS)
			}
			if cfg.MaxSize%16 != 0 {
				t.Fatalf("MaxSize %d must be divisible by 16 for hardware H.264 macroblock alignment", cfg.MaxSize)
			}
		})
	}
}

func TestAlignMacroblock16(t *testing.T) {
	if got := protocol.AlignMacroblock16(1080); got != 1072 {
		t.Fatalf("AlignMacroblock16(1080) = %d, want 1072", got)
	}
	if got := protocol.AlignMacroblock16(1440); got != 1440 {
		t.Fatalf("AlignMacroblock16(1440) = %d, want 1440", got)
	}
	if got := protocol.AlignMacroblock16(100); got != 128 {
		t.Fatalf("AlignMacroblock16(100) = %d, want minimum 128", got)
	}
}

func TestDeviceSnapshotDefaultsAndJPEGFrame(t *testing.T) {
	legacy := protocol.DeviceSnapshot{Serial: "Qin2Pro1911000823", Brand: "Qin"}
	if got := legacy.EffectivePlatform(); got != protocol.PlatformAndroid {
		t.Fatalf("EffectivePlatform(legacy) = %q, want android", got)
	}
	if got := legacy.EffectiveConnectionType(); got != protocol.ConnectionUSB {
		t.Fatalf("EffectiveConnectionType(legacy) = %q, want usb", got)
	}

	iosDev := protocol.DeviceSnapshot{Serial: "0c1de807f3dfbb41d84756357b0fd96129326790", Brand: "Apple", ConnectionType: "Network"}
	if got := iosDev.EffectivePlatform(); got != protocol.PlatformIOS {
		t.Fatalf("EffectivePlatform(Apple) = %q, want ios", got)
	}
	if got := iosDev.EffectiveConnectionType(); got != protocol.ConnectionWiFi {
		t.Fatalf("EffectiveConnectionType(Network) = %q, want wifi", got)
	}

	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0xff, 0xd9}
	raw := protocol.EncodeJPEGFrame(42_000, jpeg)
	hdr, pl, err := protocol.DecodeFrame(raw)
	if err != nil {
		t.Fatalf("DecodeFrame(JPEG) error: %v", err)
	}
	if hdr.Type != protocol.FrameVideoJPEG || hdr.TimestampUs != 42_000 || len(pl) != len(jpeg) {
		t.Fatalf("unexpected decoded JPEG frame: hdr=%+v len=%d", hdr, len(pl))
	}
}

func TestDeviceSnapshotHarmonyOSPlatformAndDetection(t *testing.T) {
	nextDev := protocol.DeviceSnapshot{
		Serial:    "FMR0224912000888",
		Platform:  "HarmonyOS",
		Brand:     "HUAWEI",
		Model:     "ALN-AL00",
		OSVersion: "HarmonyOS NEXT 5.0.0",
	}
	if got := nextDev.EffectivePlatform(); got != protocol.PlatformHarmonyOS {
		t.Fatalf("EffectivePlatform(HarmonyOS NEXT) = %q, want %q", got, protocol.PlatformHarmonyOS)
	}
	if !nextDev.IsHarmonyOS() {
		t.Fatal("expected IsHarmonyOS() == true for HarmonyOS NEXT")
	}

	dualFrameworkDev := protocol.DeviceSnapshot{
		Serial:         "HMA-AL00-123",
		Platform:       protocol.PlatformAndroid,
		Brand:          "HUAWEI",
		AndroidVersion: "12",
		OSVersion:      "HarmonyOS 4.2.0",
		TouchFallback:  true,
	}
	if got := dualFrameworkDev.EffectivePlatform(); got != protocol.PlatformAndroid {
		t.Fatalf("EffectivePlatform(HarmonyOS 4.2 dual-framework) = %q, want android", got)
	}
	if !dualFrameworkDev.IsHarmonyOS() {
		t.Fatal("expected IsHarmonyOS() == true when OSVersion contains HarmonyOS")
	}

	plainAndroid := protocol.DeviceSnapshot{
		Serial:    "Pixel7",
		Platform:  protocol.PlatformAndroid,
		OSVersion: "Android 14",
	}
	if plainAndroid.IsHarmonyOS() {
		t.Fatal("expected IsHarmonyOS() == false for plain Android")
	}
}

func TestDeviceSnapshotHealthFlagSecureAndHumanTakeoverJSON(t *testing.T) {
	snap := protocol.DeviceSnapshot{
		Serial:              "R5CW123456A",
		WorkspaceID:         protocol.DefaultWorkspaceID,
		Platform:            protocol.PlatformAndroid,
		Model:               "SM-S9180",
		Battery:             100,
		BatteryTempC:        43.2,
		FullChargeSince:     1700000000000,
		HealthAlert:         protocol.HealthAlertHighTemp,
		FlagSecure:          true,
		HumanTakeoverReason: "请协助输入银行短信验证码",
		HumanTakeoverAt:     1700000050000,
		State:               protocol.DeviceStateBusy,
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal(DeviceSnapshot): %v", err)
	}

	var decoded protocol.DeviceSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(DeviceSnapshot): %v", err)
	}
	if decoded.BatteryTempC != 43.2 ||
		decoded.FullChargeSince != 1700000000000 ||
		decoded.HealthAlert != protocol.HealthAlertHighTemp ||
		!decoded.FlagSecure ||
		decoded.HumanTakeoverReason != "请协助输入银行短信验证码" ||
		decoded.HumanTakeoverAt != 1700000050000 {
		t.Fatalf("unexpected round-tripped DeviceSnapshot fields: %+v", decoded)
	}
}
