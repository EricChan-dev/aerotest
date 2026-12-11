import type { HarnessPreset } from "@aerotest/protocol";
import { Puzzle, Sparkles } from "lucide-react";
import React from "react";

export interface PresetStripProps {
  presets: HarnessPreset[];
  selectedPresetId?: string | null;
  disabled?: boolean;
  compact?: boolean;
  onSelectPreset: (preset: HarnessPreset) => void;
}

export const PresetStrip: React.FC<PresetStripProps> = ({
  presets,
  selectedPresetId,
  disabled = false,
  compact = false,
  onSelectPreset,
}) => {
  if (presets.length === 0) {
    return null;
  }

  return (
    <div
      data-testid="workbench-preset-strip"
      className={compact ? "flex flex-wrap gap-1.5" : "grid grid-cols-1 gap-1.5"}
    >
      {presets.map((preset) => {
        const isSelected = selectedPresetId === preset.id;
        return (
          <button
            key={preset.id}
            type="button"
            disabled={disabled}
            data-testid={`harness-preset-${preset.id}`}
            onClick={() => onSelectPreset(preset)}
            title={preset.description || preset.prompt}
            className={`group flex items-start justify-between gap-2 rounded-md border px-2.5 py-2 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
              isSelected
                ? "border-strong bg-elevated text-[var(--text-primary)]"
                : "border-subtle bg-surface text-[var(--text-secondary)] hover:border-strong hover:bg-elevated/60 hover:text-[var(--text-primary)]"
            } ${compact ? "py-1.5" : ""}`}
          >
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5">
                {preset.sourcePluginId ? (
                  <Puzzle className="h-3 w-3 shrink-0 text-[var(--text-muted)]" />
                ) : (
                  <Sparkles className="h-3 w-3 shrink-0 text-[var(--text-muted)]" />
                )}
                <span className="truncate text-xs font-medium text-[var(--text-primary)]">
                  {preset.title}
                </span>
                {preset.sourcePluginId && (
                  <span className="shrink-0 rounded border border-subtle bg-elevated px-1 py-[1px] font-mono text-[10px] text-[var(--text-muted)]">
                    插件 · {preset.sourcePluginId}
                  </span>
                )}
              </div>
              {!compact && preset.description && (
                <p className="mt-0.5 line-clamp-1 text-[11px] text-[var(--text-muted)]">
                  {preset.description}
                </p>
              )}
            </div>
            <span className="shrink-0 font-mono text-[10px] text-[var(--text-muted)]">
              ≤{preset.suggestedMaxSteps || 15}步
            </span>
          </button>
        );
      })}
    </div>
  );
};
