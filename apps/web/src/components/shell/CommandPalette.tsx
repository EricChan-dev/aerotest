import type { DeviceSnapshot, HarnessPreset } from "@aerotest/protocol";
import {
  Bot,
  FlaskConical,
  LayoutGrid,
  MonitorSmartphone,
  Moon,
  Puzzle,
  Search,
  Smartphone,
  Sparkles,
  Sun,
  Wrench,
} from "lucide-react";
import React, { useEffect, useMemo, useRef, useState } from "react";
import type { StudioNavView } from "../../stores/navigationStore";
import { useThemeStore } from "../../stores/themeStore";

export interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  devices: DeviceSnapshot[];
  presets?: HarnessPreset[];
  onSelectView: (view: StudioNavView) => void;
  onSelectDevice?: (device: DeviceSnapshot) => void;
  onRunPreset?: (preset: HarnessPreset) => void;
  onOpenAIConfig: () => void;
  onOpenUpdaterDiag: () => void;
}

interface PaletteCommandItem {
  id: string;
  group: "视图" | "在线真机" | "Harness 预设" | "系统操作";
  label: string;
  subtitle?: string;
  keywords: string;
  shortcut?: string;
  icon: React.ReactNode;
  onSelect: () => void;
}

function fuzzyMatch(query: string, text: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) {
    return true;
  }
  const haystack = text.toLowerCase();
  if (haystack.includes(q)) {
    return true;
  }
  // Simple subsequence fuzzy match
  let qi = 0;
  for (let i = 0; i < haystack.length && qi < q.length; i += 1) {
    if (haystack[i] === q[qi]) {
      qi += 1;
    }
  }
  return qi === q.length;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  onClose,
  devices,
  presets = [],
  onSelectView,
  onSelectDevice,
  onRunPreset,
  onOpenAIConfig,
  onOpenUpdaterDiag,
}) => {
  const { theme, toggleTheme } = useThemeStore();
  const [query, setQuery] = useState("");
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const allItems = useMemo<PaletteCommandItem[]>(() => {
    const viewItems: PaletteCommandItem[] = [
      {
        id: "nav-workbench",
        group: "视图",
        label: "切换至 AI 工作台",
        subtitle: "Harness 自主执行流 + 实时画布",
        keywords: "ai workbench harness 工作台 协同",
        shortcut: "⌘1",
        icon: <Sparkles className="h-3.5 w-3.5" />,
        onSelect: () => onSelectView("workbench"),
      },
      {
        id: "nav-hub",
        group: "视图",
        label: "切换至 设备矩阵",
        subtitle: "查看所有在线真机与群控状态",
        keywords: "hub devices 设备 矩阵 中心",
        shortcut: "⌘2",
        icon: <LayoutGrid className="h-3.5 w-3.5" />,
        onSelect: () => onSelectView("hub"),
      },
      {
        id: "nav-remote",
        group: "视图",
        label: "切换至 远控精调台",
        subtitle: "60fps 极速投屏与控件树调试",
        keywords: "remote studio 远控 投屏 调试",
        shortcut: "⌘3",
        icon: <MonitorSmartphone className="h-3.5 w-3.5" />,
        onSelect: () => onSelectView("remote"),
      },
      {
        id: "nav-automation",
        group: "视图",
        label: "切换至 测试工程与套件",
        subtitle: "回归用例库、测试套件与执行报告",
        keywords: "automation test cases suites 自动化 报告 套件",
        shortcut: "⌘4",
        icon: <FlaskConical className="h-3.5 w-3.5" />,
        onSelect: () => onSelectView("automation"),
      },
      {
        id: "nav-extensions",
        group: "视图",
        label: "切换至 插件、MCP 与空间设置",
        subtitle: "双向 MCP、热插拔插件与企业工作区治理",
        keywords: "extensions plugins mcp enterprise 插件 设置 空间 企业",
        shortcut: "⌘5",
        icon: <Puzzle className="h-3.5 w-3.5" />,
        onSelect: () => onSelectView("extensions"),
      },
    ];

    const onlineDevices = devices.filter((d) => d.state !== "OFFLINE");
    const deviceItems: PaletteCommandItem[] = onlineDevices.map((dev) => ({
      id: `dev-${dev.serial}`,
      group: "在线真机",
      label: dev.alias || dev.model || dev.serial,
      subtitle: `${dev.serial} · ${dev.platform || "android"} · ${dev.state}`,
      keywords: `${dev.alias ?? ""} ${dev.model} ${dev.serial} ${dev.platform ?? ""} 真机 设备`,
      icon: <Smartphone className="h-3.5 w-3.5" />,
      onSelect: () => {
        if (onSelectDevice) {
          onSelectDevice(dev);
        } else {
          onSelectView("workbench");
        }
      },
    }));

    const presetItems: PaletteCommandItem[] = presets.map((preset) => ({
      id: `preset-${preset.id}`,
      group: "Harness 预设",
      label: preset.title,
      subtitle: preset.description || preset.prompt,
      keywords: `${preset.id} ${preset.title} ${preset.description ?? ""} ${preset.category ?? ""} 预设 harness`,
      icon: <Sparkles className="h-3.5 w-3.5" />,
      onSelect: () => {
        if (onRunPreset) {
          onRunPreset(preset);
        } else {
          onSelectView("workbench");
        }
      },
    }));

    const systemItems: PaletteCommandItem[] = [
      {
        id: "sys-toggle-theme",
        group: "系统操作",
        label:
          theme === "dark"
            ? "切换为纸感浅色主题 (Paper Light)"
            : "切换为哑光深色主题 (Matte Graphite Dark)",
        subtitle: "Precision Studio 外观模式",
        keywords: "theme dark light 主题 浅色 深色 切换",
        icon:
          theme === "dark" ? (
            <Sun className="h-3.5 w-3.5" />
          ) : (
            <Moon className="h-3.5 w-3.5" />
          ),
        onSelect: () => toggleTheme(),
      },
      {
        id: "sys-ai-config",
        group: "系统操作",
        label: "打开 AI 模型配置",
        subtitle: "配置 OpenAI / DeepSeek / Qwen / Gemini 模型与密钥",
        keywords: "ai config llm model api key 模型 配置",
        icon: <Bot className="h-3.5 w-3.5" />,
        onSelect: () => onOpenAIConfig(),
      },
      {
        id: "sys-updater-diag",
        group: "系统操作",
        label: "打开热更新与诊断中心",
        subtitle: "检查组件热更新或导出脱敏诊断包",
        keywords: "update diagnostics bundle 热更新 诊断 日志",
        icon: <Wrench className="h-3.5 w-3.5" />,
        onSelect: () => onOpenUpdaterDiag(),
      },
    ];

    return [...viewItems, ...deviceItems, ...presetItems, ...systemItems];
  }, [
    devices,
    presets,
    theme,
    toggleTheme,
    onSelectView,
    onSelectDevice,
    onRunPreset,
    onOpenAIConfig,
    onOpenUpdaterDiag,
  ]);

  const filteredItems = useMemo(() => {
    if (!query.trim()) {
      return allItems;
    }
    return allItems.filter((item) =>
      fuzzyMatch(query, `${item.label} ${item.subtitle ?? ""} ${item.keywords}`)
    );
  }, [allItems, query]);

  useEffect(() => {
    if (open) {
      setQuery("");
      setSelectedIndex(0);
      const timer = setTimeout(() => {
        inputRef.current?.focus();
      }, 10);
      return () => clearTimeout(timer);
    }
  }, [open]);

  useEffect(() => {
    if (selectedIndex >= filteredItems.length) {
      setSelectedIndex(0);
    }
  }, [filteredItems.length, selectedIndex]);

  if (!open) {
    return null;
  }

  const executeItem = (item: PaletteCommandItem) => {
    onClose();
    item.onSelect();
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
      return;
    }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (filteredItems.length > 0) {
        setSelectedIndex((prev) => (prev + 1) % filteredItems.length);
      }
      return;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      if (filteredItems.length > 0) {
        setSelectedIndex(
          (prev) => (prev - 1 + filteredItems.length) % filteredItems.length
        );
      }
      return;
    }
    if (e.key === "Enter") {
      e.preventDefault();
      const target = filteredItems[selectedIndex];
      if (target) {
        executeItem(target);
      }
    }
  };

  return (
    <div
      data-testid="command-palette-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="命令面板"
      onClick={onClose}
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/45 px-4 pt-20 backdrop-blur-[2px]"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-lg overflow-hidden rounded-xl border border-strong bg-surface shadow-2xl"
      >
        <div className="flex items-center gap-2 border-b border-subtle px-3.5 py-2.5">
          <Search className="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]" />
          <input
            ref={inputRef}
            data-testid="command-palette-input"
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setSelectedIndex(0);
            }}
            onKeyDown={handleKeyDown}
            placeholder="跳转视图、选择在线真机、运行 Harness 预设或切换主题..."
            className="w-full bg-transparent text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:outline-none"
          />
          <kbd className="rounded border border-subtle bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-muted)]">
            ESC
          </kbd>
        </div>

        <div
          data-testid="command-palette-list"
          className="max-h-[340px] overflow-y-auto p-1.5"
        >
          {filteredItems.length === 0 ? (
            <div className="px-3 py-8 text-center text-xs text-[var(--text-muted)]">
              未找到匹配「{query}」的命令或设备
            </div>
          ) : (
            filteredItems.map((item, idx) => {
              const isSelected = idx === selectedIndex;
              return (
                <button
                  key={item.id}
                  type="button"
                  data-testid={`cmd-item-${item.id}`}
                  onMouseEnter={() => setSelectedIndex(idx)}
                  onClick={() => executeItem(item)}
                  className={`flex w-full items-center justify-between gap-3 rounded-md px-2.5 py-2 text-left text-xs transition-colors ${
                    isSelected
                      ? "bg-elevated text-[var(--text-primary)]"
                      : "text-[var(--text-secondary)] hover:bg-elevated/60"
                  }`}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span className="shrink-0 text-[var(--text-muted)]">
                      {item.icon}
                    </span>
                    <div className="min-w-0">
                      <div className="truncate font-medium text-[var(--text-primary)]">
                        {item.label}
                      </div>
                      {item.subtitle && (
                        <div className="truncate text-[11px] text-[var(--text-muted)]">
                          {item.subtitle}
                        </div>
                      )}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <span className="font-mono text-[10px] text-[var(--text-muted)]">
                      {item.group}
                    </span>
                    {item.shortcut && (
                      <kbd className="rounded border border-subtle bg-surface px-1 py-0.5 font-mono text-[10px] text-[var(--text-secondary)]">
                        {item.shortcut}
                      </kbd>
                    )}
                  </div>
                </button>
              );
            })
          )}
        </div>
      </div>
    </div>
  );
};
