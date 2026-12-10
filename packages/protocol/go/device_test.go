package protocol_test

import (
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
