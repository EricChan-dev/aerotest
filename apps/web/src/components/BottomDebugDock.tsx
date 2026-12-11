import {
  ChevronDown,
  ChevronUp,
  Download,
  Eraser,
  Pause,
  Play,
  RefreshCw,
  ScrollText,
  Search,
  Sparkles,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  buildDeviceLogcatWsUrl,
  buildDeviceShellWsUrl,
  clearLogcat,
} from "../lib/api";
import { AILogDiagnosisModal } from "./AILogDiagnosisModal";

export type LogcatLevel = "V" | "D" | "I" | "W" | "E" | "F";

export interface ParsedLogcatLine {
  id: number;
  level: LogcatLevel;
  raw: string;
}

export const MAX_LOGCAT_LINES = 2000;
const MAX_SHELL_OUTPUT_CHARS = 64_000;

const THREADTIME_REGEX =
  /^\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\.\d+\s+\d+\s+\d+\s+([VDIWEFS])\s+/;
const BRIEF_LEVEL_REGEX = /^([VDIWEFS])\/[^:]+:/;

export function parseLogcatLine(raw: string, id: number): ParsedLogcatLine {
  const m1 = THREADTIME_REGEX.exec(raw) ?? BRIEF_LEVEL_REGEX.exec(raw);
  const code = m1?.[1];
  let level: LogcatLevel = "I";
  if (
    code === "V" ||
    code === "D" ||
    code === "I" ||
    code === "W" ||
    code === "E" ||
    code === "F"
  ) {
    level = code;
  } else if (code === "S") {
    level = "F";
  }
  return { id, level, raw };
}

function getLevelColorClass(level: LogcatLevel): string {
  switch (level) {
    case "E":
    case "F":
      return "text-rose-400";
    case "W":
      return "text-amber-300";
    case "I":
      return "text-sky-300";
    case "D":
      return "text-emerald-300";
    case "V":
    default:
      return "text-slate-400";
  }
}

const SHELL_SHORTCUT_CHIPS: readonly { label: string; cmd: string }[] = [
  { label: "机型型号", cmd: "getprop ro.product.model" },
  { label: "屏幕分辨率", cmd: "wm size" },
  { label: "电池状态", cmd: "dumpsys battery" },
  { label: "进程快照", cmd: "ps -A | head -n 25" },
  { label: "网卡 IP", cmd: "ip addr" },
];

const HARMONY_SHELL_SHORTCUT_CHIPS: readonly { label: string; cmd: string }[] = [
  { label: "鸿蒙应用包", cmd: "bm dump -a" },
  { label: "Ability 栈", cmd: "aa dump -a" },
  { label: "系统版本", cmd: "param get const.ohos.fullname" },
  { label: "电池状态", cmd: "hidumper -s 3302" },
];

export interface BottomDebugDockProps {
  serial: string;
  platform?: string;
  isHarmony?: boolean;
  disabled?: boolean;
  onExpandChange?: (expanded: boolean) => void;
}

export const BottomDebugDock: React.FC<BottomDebugDockProps> = ({
  serial,
  platform,
  isHarmony = false,
  disabled = false,
  onExpandChange,
}) => {
  const isHarmonyMode =
    isHarmony || (platform || "").trim().toLowerCase() === "harmonyos";
  const activeShortcutChips = isHarmonyMode
    ? HARMONY_SHELL_SHORTCUT_CHIPS
    : SHELL_SHORTCUT_CHIPS;
  const logTabTitle = isHarmonyMode ? "Hilog 实时日志" : "实时 Logcat";
  const shellTabTitle = isHarmonyMode ? "HDC Shell 终端" : "ADB Shell 终端";
  const [expanded, setExpanded] = useState(false);
  const [activeTab, setActiveTab] = useState<"logcat" | "shell">("logcat");

  // Lazy activation flags: WebSockets only open after the user expands a tab
  const [logcatActivated, setLogcatActivated] = useState(false);
  const [shellActivated, setShellActivated] = useState(false);
  const [logcatReconnectEpoch, setLogcatReconnectEpoch] = useState(0);
  const [shellReconnectEpoch, setShellReconnectEpoch] = useState(0);

  // Logcat state
  const [logcatStatus, setLogcatStatus] = useState<
    "idle" | "connecting" | "connected" | "closed"
  >("idle");
  const [logLines, setLogLines] = useState<ParsedLogcatLine[]>([]);
  const [levelFilter, setLevelFilter] = useState<"ALL" | "V" | "D" | "I" | "W" | "E">("ALL");
  const [keyword, setKeyword] = useState("");
  const [paused, setPaused] = useState(false);
  const [clearingDeviceLog, setClearingDeviceLog] = useState(false);
  const [aiDiagOpen, setAiDiagOpen] = useState(false);
  const [diagLogsSnapshot, setDiagLogsSnapshot] = useState("");

  const logSeqRef = useRef(0);
  const logContainerRef = useRef<HTMLDivElement | null>(null);
  const logcatWsRef = useRef<WebSocket | null>(null);

  // Shell state
  const [shellStatus, setShellStatus] = useState<
    "idle" | "connecting" | "connected" | "closed"
  >("idle");
  const [shellOutput, setShellOutput] = useState("");
  const [shellInput, setShellInput] = useState("");
  const [cmdHistory, setCmdHistory] = useState<string[]>([]);
  const [historyCursor, setHistoryCursor] = useState<number>(-1);

  const shellWsRef = useRef<WebSocket | null>(null);
  const shellOutputRef = useRef<HTMLPreElement | null>(null);

  const updateExpanded = useCallback(
    (next: boolean) => {
      setExpanded(next);
      onExpandChange?.(next);
    },
    [onExpandChange]
  );

  // Reset buffers when switching to a different device serial
  useEffect(() => {
    setLogLines([]);
    setShellOutput("");
    setLogcatStatus("idle");
    setShellStatus("idle");
  }, [serial]);

  // Trigger lazy connection as soon as dock is expanded on the active tab
  useEffect(() => {
    if (!expanded || disabled) {
      return;
    }
    if (activeTab === "logcat") {
      setLogcatActivated(true);
    } else {
      setShellActivated(true);
    }
  }, [expanded, activeTab, disabled]);

  const appendRawLogcatText = useCallback(
    (chunkText: string, carryRef: { current: string }) => {
      if (!chunkText) {
        return;
      }
      const combined = carryRef.current + chunkText;
      const parts = combined.split("\n");
      carryRef.current = parts.pop() ?? "";

      const parsedBatch: ParsedLogcatLine[] = [];
      for (const rawPart of parts) {
        const cleaned = rawPart.replace(/\r$/, "");
        if (!cleaned.trim()) {
          continue;
        }
        logSeqRef.current += 1;
        parsedBatch.push(parseLogcatLine(cleaned, logSeqRef.current));
      }

      if (parsedBatch.length === 0) {
        return;
      }

      setLogLines((prev) => {
        const merged = prev.concat(parsedBatch);
        return merged.length > MAX_LOGCAT_LINES
          ? merged.slice(merged.length - MAX_LOGCAT_LINES)
          : merged;
      });
    },
    []
  );

  // Lazy Live Logcat WebSocket lifecycle + unmount cleanup
  useEffect(() => {
    if (!logcatActivated || !serial || disabled) {
      return;
    }

    let disposed = false;
    let ws: WebSocket | null = null;
    const decoder = new TextDecoder("utf-8");
    const carryRef = { current: "" };

    setLogcatStatus("connecting");

    void buildDeviceLogcatWsUrl(serial)
      .then((wsUrl) => {
        if (disposed) {
          return;
        }
        const socket = new WebSocket(wsUrl);
        socket.binaryType = "arraybuffer";
        ws = socket;
        logcatWsRef.current = socket;

        socket.onopen = () => {
          if (!disposed) {
            setLogcatStatus("connected");
          }
        };

        socket.onmessage = (ev: MessageEvent) => {
          if (disposed) {
            return;
          }
          if (ev.data instanceof ArrayBuffer) {
            const decoded = decoder.decode(new Uint8Array(ev.data), {
              stream: true,
            });
            appendRawLogcatText(decoded, carryRef);
          } else if (ArrayBuffer.isView(ev.data)) {
            const decoded = decoder.decode(ev.data, { stream: true });
            appendRawLogcatText(decoded, carryRef);
          } else if (typeof ev.data === "string") {
            appendRawLogcatText(ev.data, carryRef);
          }
        };

        socket.onerror = () => {
          if (!disposed) {
            setLogcatStatus("closed");
          }
        };

        socket.onclose = () => {
          if (!disposed) {
            const tail = decoder.decode();
            if (tail) {
              appendRawLogcatText(`${tail}\n`, carryRef);
            }
            setLogcatStatus("closed");
          }
        };
      })
      .catch(() => {
        if (!disposed) {
          setLogcatStatus("closed");
        }
      });

    return () => {
      disposed = true;
      if (logcatWsRef.current === ws) {
        logcatWsRef.current = null;
      }
      if (ws) {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        try {
          ws.close();
        } catch {
          // Ignore close errors
        }
      }
    };
  }, [
    logcatActivated,
    serial,
    disabled,
    logcatReconnectEpoch,
    appendRawLogcatText,
  ]);

  const appendShellText = useCallback((text: string) => {
    if (!text) {
      return;
    }
    setShellOutput((prev) => {
      const next = prev + text.replace(/\r\n/g, "\n");
      return next.length > MAX_SHELL_OUTPUT_CHARS
        ? next.slice(next.length - MAX_SHELL_OUTPUT_CHARS)
        : next;
    });
  }, []);

  // Lazy Interactive ADB Shell WebSocket lifecycle + unmount cleanup
  useEffect(() => {
    if (!shellActivated || !serial || disabled) {
      return;
    }

    let disposed = false;
    let ws: WebSocket | null = null;
    const decoder = new TextDecoder("utf-8");

    setShellStatus("connecting");

    void buildDeviceShellWsUrl(serial)
      .then((wsUrl) => {
        if (disposed) {
          return;
        }
        const socket = new WebSocket(wsUrl);
        socket.binaryType = "arraybuffer";
        ws = socket;
        shellWsRef.current = socket;

        socket.onopen = () => {
          if (!disposed) {
            setShellStatus("connected");
          }
        };

        socket.onmessage = (ev: MessageEvent) => {
          if (disposed) {
            return;
          }
          if (ev.data instanceof ArrayBuffer) {
            appendShellText(
              decoder.decode(new Uint8Array(ev.data), { stream: true })
            );
          } else if (ArrayBuffer.isView(ev.data)) {
            appendShellText(decoder.decode(ev.data, { stream: true }));
          } else if (typeof ev.data === "string") {
            appendShellText(ev.data);
          }
        };

        socket.onerror = () => {
          if (!disposed) {
            setShellStatus("closed");
          }
        };

        socket.onclose = () => {
          if (!disposed) {
            const tail = decoder.decode();
            if (tail) {
              appendShellText(tail);
            }
            setShellStatus("closed");
          }
        };
      })
      .catch(() => {
        if (!disposed) {
          setShellStatus("closed");
        }
      });

    return () => {
      disposed = true;
      if (shellWsRef.current === ws) {
        shellWsRef.current = null;
      }
      if (ws) {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        try {
          ws.close();
        } catch {
          // Ignore close errors
        }
      }
    };
  }, [shellActivated, serial, disabled, shellReconnectEpoch, appendShellText]);

  const filteredLogLines = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return logLines.filter((item) => {
      if (levelFilter !== "ALL") {
        if (levelFilter === "E") {
          if (item.level !== "E" && item.level !== "F") {
            return false;
          }
        } else if (item.level !== levelFilter) {
          return false;
        }
      }
      if (q && !item.raw.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [logLines, levelFilter, keyword]);

  // Auto-scroll Logcat when not paused
  useEffect(() => {
    if (!expanded || activeTab !== "logcat" || paused) {
      return;
    }
    const el = logContainerRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [filteredLogLines, expanded, activeTab, paused]);

  // Auto-scroll Shell output
  useEffect(() => {
    if (!expanded || activeTab !== "shell") {
      return;
    }
    const el = shellOutputRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [shellOutput, expanded, activeTab]);

  const handleClearDeviceLogcat = async () => {
    if (clearingDeviceLog) {
      return;
    }
    setClearingDeviceLog(true);
    try {
      await clearLogcat(serial);
      setLogLines([]);
    } catch {
      // Even if remote logcat -c fails, still allow clearing local view
      setLogLines([]);
    } finally {
      setClearingDeviceLog(false);
    }
  };

  const handleExportLogFile = () => {
    if (filteredLogLines.length === 0) {
      return;
    }
    const content = `${filteredLogLines.map((l) => l.raw).join("\n")}\n`;
    const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `logcat-${serial}-${Date.now()}.log`;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const executeShellCommand = (rawCmd: string) => {
    const cmd = rawCmd.trim();
    if (!cmd) {
      return;
    }
    const ws = shellWsRef.current;
    if (!ws || ws.readyState !== 1) {
      return;
    }
    appendShellText(`$ ${cmd}\n`);
    ws.send(`${cmd}\n`);
    setCmdHistory((prev) => {
      if (prev[prev.length - 1] === cmd) {
        return prev;
      }
      const next = [...prev, cmd];
      return next.length > 50 ? next.slice(next.length - 50) : next;
    });
    setHistoryCursor(-1);
    setShellInput("");
  };

  const handleShellKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      executeShellCommand(shellInput);
      return;
    }
    if (e.key === "ArrowUp") {
      if (cmdHistory.length === 0) {
        return;
      }
      e.preventDefault();
      const nextIdx =
        historyCursor < 0
          ? cmdHistory.length - 1
          : Math.max(0, historyCursor - 1);
      setHistoryCursor(nextIdx);
      setShellInput(cmdHistory[nextIdx] ?? "");
      return;
    }
    if (e.key === "ArrowDown") {
      if (cmdHistory.length === 0 || historyCursor < 0) {
        return;
      }
      e.preventDefault();
      const nextIdx = historyCursor + 1;
      if (nextIdx >= cmdHistory.length) {
        setHistoryCursor(-1);
        setShellInput("");
      } else {
        setHistoryCursor(nextIdx);
        setShellInput(cmdHistory[nextIdx] ?? "");
      }
    }
  };

  return (
    <section
      aria-label="底部终端与日志调试坞"
      className={`flex w-full shrink-0 flex-col border-t border-subtle bg-surface transition-[height] duration-150 ${
        expanded ? "h-[260px]" : "h-9"
      }`}
    >
      {/* Top 36px Header Strip */}
      <div className="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-subtle/60 bg-canvas/70 px-3">
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => {
              setActiveTab("logcat");
              if (!expanded) {
                updateExpanded(true);
              }
            }}
            className={`inline-flex h-6 items-center gap-1.5 rounded-md px-2 text-xs font-medium transition-colors ${
              expanded && activeTab === "logcat"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <ScrollText className="h-3.5 w-3.5" />
            <span>{logTabTitle}</span>
            {logLines.length > 0 && (
              <span className="rounded bg-slate-500/15 px-1 font-mono text-[10px] text-[var(--text-muted)] tabular-nums">
                {logLines.length}
              </span>
            )}
          </button>

          <button
            type="button"
            onClick={() => {
              setActiveTab("shell");
              if (!expanded) {
                updateExpanded(true);
              }
            }}
            className={`inline-flex h-6 items-center gap-1.5 rounded-md px-2 text-xs font-medium transition-colors ${
              expanded && activeTab === "shell"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <Terminal className="h-3.5 w-3.5" />
            <span>{shellTabTitle}</span>
          </button>
        </div>

        {/* Context Toolbar Inside Header When Expanded */}
        <div className="flex items-center gap-1.5">
          {expanded && activeTab === "logcat" && (
            <>
              <div
                role="group"
                aria-label="Logcat 日志级别筛选"
                className="hidden sm:inline-flex items-center gap-0.5 rounded-md border border-subtle bg-surface p-0.5 font-mono text-[10px]"
              >
                {(["ALL", "V", "D", "I", "W", "E"] as const).map((lv) => (
                  <button
                    key={lv}
                    type="button"
                    onClick={() =>
                      setLevelFilter((cur) =>
                        cur === lv && lv !== "ALL" ? "ALL" : lv
                      )
                    }
                    className={`rounded px-1.5 py-0.2 font-semibold transition-colors ${
                      levelFilter === lv
                        ? "bg-blue-600 text-white"
                        : "text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                    }`}
                  >
                    {lv === "ALL" ? "全部" : lv}
                  </button>
                ))}
              </div>

              <div className="relative flex items-center">
                <Search className="pointer-events-none absolute left-2 h-3 w-3 text-[var(--text-muted)]" />
                <input
                  type="text"
                  value={keyword}
                  onChange={(e) => setKeyword(e.target.value)}
                  placeholder="过滤关键字..."
                  aria-label="过滤 Logcat 关键字"
                  className="h-6 w-32 rounded-md border border-subtle bg-surface pl-6 pr-5 text-[11px] text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none sm:w-40"
                />
                {keyword && (
                  <button
                    type="button"
                    aria-label="清除日志过滤"
                    onClick={() => setKeyword("")}
                    className="absolute right-1.5 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                  >
                    <X className="h-3 w-3" />
                  </button>
                )}
              </div>

              <button
                type="button"
                onClick={() => setPaused((p) => !p)}
                className={`inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition-colors ${
                  paused
                    ? "border-amber-500/50 bg-amber-500/15 text-amber-700 dark:text-amber-300"
                    : "border-subtle bg-surface text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                {paused ? (
                  <>
                    <Play className="h-3 w-3" />
                    <span>继续</span>
                  </>
                ) : (
                  <>
                    <Pause className="h-3 w-3" />
                    <span>暂停滚动</span>
                  </>
                )}
              </button>

              <button
                type="button"
                disabled={clearingDeviceLog}
                onClick={() => void handleClearDeviceLogcat()}
                title="执行 logcat -c 清空手机缓冲区"
                className="inline-flex h-6 items-center gap-1 rounded-md border border-subtle bg-surface px-2 text-[11px] font-medium text-[var(--text-secondary)] hover:text-rose-600 dark:hover:text-rose-400 disabled:opacity-50"
              >
                <Trash2 className="h-3 w-3" />
                <span>清空手机日志</span>
              </button>

              <button
                type="button"
                onClick={() => {
                  const snapshot = (
                    filteredLogLines.length > 0 ? filteredLogLines : logLines
                  )
                    .slice(-180)
                    .map((item) => item.raw)
                    .join("\n");
                  setDiagLogsSnapshot(snapshot);
                  setAiDiagOpen(true);
                }}
                data-testid="logcat-ai-diagnose-btn"
                title="使用 AI 排障助手分析当前 Logcat 日志"
                className="inline-flex h-6 items-center gap-1 rounded-md border border-indigo-500/40 bg-indigo-500/15 px-2 text-[11px] font-semibold text-indigo-700 transition-colors hover:bg-indigo-600 hover:text-white dark:text-indigo-300 dark:hover:bg-indigo-600 dark:hover:text-white"
              >
                <Sparkles className="h-3 w-3" />
                <span>✨ AI 智能排障</span>
              </button>

              <button
                type="button"
                disabled={filteredLogLines.length === 0}
                onClick={handleExportLogFile}
                title="导出当前日志为 .log 文件"
                className="inline-flex h-6 items-center gap-1 rounded-md border border-subtle bg-surface px-2 text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] disabled:opacity-40"
              >
                <Download className="h-3 w-3" />
                <span>导出 .log</span>
              </button>

              {logcatStatus === "closed" && (
                <button
                  type="button"
                  onClick={() => setLogcatReconnectEpoch((n) => n + 1)}
                  title="重连 Logcat 流"
                  className="inline-flex h-6 items-center gap-1 rounded-md border border-blue-500/40 bg-blue-500/10 px-2 text-[11px] font-medium text-blue-600 dark:text-blue-400"
                >
                  <RefreshCw className="h-3 w-3" />
                  <span>重连</span>
                </button>
              )}
            </>
          )}

          {expanded && activeTab === "shell" && (
            <>
              <div className="hidden md:flex items-center gap-1">
                {activeShortcutChips.map((chip) => (
                  <button
                    key={chip.cmd}
                    type="button"
                    disabled={shellStatus !== "connected"}
                    onClick={() => executeShellCommand(chip.cmd)}
                    title={chip.cmd}
                    className="rounded-md border border-subtle bg-surface px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-secondary)] transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    {chip.cmd}
                  </button>
                ))}
              </div>

              <button
                type="button"
                onClick={() => setShellOutput("")}
                className="inline-flex h-6 items-center gap-1 rounded-md border border-subtle bg-surface px-2 text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              >
                <Eraser className="h-3 w-3" />
                <span>清屏</span>
              </button>

              {shellStatus === "closed" && (
                <button
                  type="button"
                  onClick={() => setShellReconnectEpoch((n) => n + 1)}
                  className="inline-flex h-6 items-center gap-1 rounded-md border border-blue-500/40 bg-blue-500/10 px-2 text-[11px] font-medium text-blue-600 dark:text-blue-400"
                >
                  <RefreshCw className="h-3 w-3" />
                  <span>重连</span>
                </button>
              )}
            </>
          )}

          <button
            type="button"
            aria-expanded={expanded}
            aria-label={expanded ? "收起调试坞" : "展开调试坞"}
            onClick={() => updateExpanded(!expanded)}
            className="inline-flex h-6 w-6 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-surface hover:text-[var(--text-primary)]"
          >
            {expanded ? (
              <ChevronDown className="h-4 w-4" />
            ) : (
              <ChevronUp className="h-4 w-4" />
            )}
          </button>
        </div>
      </div>

      {/* Expanded Body Area */}
      {expanded && (
        <div className="flex min-h-0 flex-1 flex-col bg-slate-950 text-slate-100">
          {activeTab === "logcat" ? (
            <div
              ref={logContainerRef}
              data-testid="logcat-scroll-viewport"
              className="min-h-0 flex-1 overflow-y-auto px-3 py-2 font-mono text-[11px] leading-relaxed"
            >
              {filteredLogLines.length === 0 ? (
                <div className="flex h-full items-center justify-center text-xs text-slate-500">
                  {logcatStatus === "connecting"
                    ? `正在连接设备${logTabTitle}流...`
                    : logLines.length > 0
                      ? "当前过滤条件下无匹配日志"
                      : `等待设备输出 ${isHarmonyMode ? "Hilog" : "Logcat"} 日志...`}
                </div>
              ) : (
                filteredLogLines.map((item) => (
                  <div
                    key={item.id}
                    className={`whitespace-pre-wrap break-all ${getLevelColorClass(item.level)}`}
                  >
                    {item.raw}
                  </div>
                ))
              )}
            </div>
          ) : (
            <div className="flex min-h-0 flex-1 flex-col">
              {/* Mobile/narrow shortcut strip if md hidden */}
              <div className="flex md:hidden items-center gap-1 overflow-x-auto border-b border-slate-800 px-2.5 py-1">
                {activeShortcutChips.map((chip) => (
                  <button
                    key={chip.cmd}
                    type="button"
                    disabled={shellStatus !== "connected"}
                    onClick={() => executeShellCommand(chip.cmd)}
                    className="shrink-0 rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-300 disabled:opacity-45"
                  >
                    {chip.label}
                  </button>
                ))}
              </div>

              <pre
                ref={shellOutputRef}
                data-testid="shell-terminal-output"
                className="min-h-0 flex-1 overflow-y-auto whitespace-pre-wrap break-all px-3 py-2 font-mono text-xs leading-relaxed text-slate-200"
              >
                {shellOutput ||
                  (shellStatus === "connecting"
                    ? `正在建立交互式 ${isHarmonyMode ? "HDC" : "ADB"} Shell 会话...\n`
                    : `已接入 ${isHarmonyMode ? "HarmonyOS HDC" : "Android ADB"} Shell，输入命令并按回车执行。\n`)}
              </pre>

              <div className="flex h-8 shrink-0 items-center gap-2 border-t border-slate-800 bg-slate-900/95 px-3 font-mono text-xs">
                <span
                  className={`font-bold ${
                    shellStatus === "connected"
                      ? "text-emerald-400"
                      : "text-slate-500"
                  }`}
                >
                  $
                </span>
                <input
                  type="text"
                  value={shellInput}
                  onChange={(e) => setShellInput(e.target.value)}
                  onKeyDown={handleShellKeyDown}
                  disabled={shellStatus !== "connected"}
                  placeholder={
                    shellStatus === "connected"
                      ? "输入 shell 命令 (回车发送，↑/↓ 切换历史)..."
                      : `等待 ${isHarmonyMode ? "HDC" : "ADB"} Shell 连接就绪...`
                  }
                  aria-label={
                    isHarmonyMode
                      ? "HDC Shell 命令输入框"
                      : "ADB Shell 命令输入框"
                  }
                  className="h-full flex-1 bg-transparent text-xs text-slate-100 placeholder:text-slate-500 focus:outline-none disabled:cursor-not-allowed"
                />
              </div>
            </div>
          )}
        </div>
      )}
      <AILogDiagnosisModal
        open={aiDiagOpen}
        onClose={() => setAiDiagOpen(false)}
        source="logcat"
        deviceModel={serial}
        title="实时 Logcat AI 智能排障助手"
        logs={diagLogsSnapshot}
      />
    </section>
  );
};
