import type {
  AILogDiagnosisResponse,
  AILogSource,
} from "@aerotest/protocol";
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Info,
  Loader2,
  RefreshCw,
  Sparkles,
  Wrench,
  X,
} from "lucide-react";
import React, { useCallback, useEffect, useRef, useState } from "react";
import { diagnoseLogsAI } from "../lib/api";

export interface AILogDiagnosisModalProps {
  open: boolean;
  onClose: () => void;
  source: AILogSource;
  deviceModel?: string;
  logs: string;
  title?: string;
}

function renderSeverityBadge(severity: string) {
  const norm = severity.toLowerCase();
  if (norm === "critical") {
    return (
      <span
        data-testid="ai-diag-severity-badge"
        className="inline-flex items-center gap-1 rounded-full border border-rose-500/40 bg-rose-500/15 px-2.5 py-0.5 font-mono text-[11px] font-bold uppercase text-rose-700 dark:text-rose-300"
      >
        <AlertCircle className="h-3.5 w-3.5" />
        <span>CRITICAL · 严重故障</span>
      </span>
    );
  }
  if (norm === "warning") {
    return (
      <span
        data-testid="ai-diag-severity-badge"
        className="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/15 px-2.5 py-0.5 font-mono text-[11px] font-bold uppercase text-amber-700 dark:text-amber-300"
      >
        <AlertTriangle className="h-3.5 w-3.5" />
        <span>WARNING · 风险告警</span>
      </span>
    );
  }
  return (
    <span
      data-testid="ai-diag-severity-badge"
      className="inline-flex items-center gap-1 rounded-full border border-sky-500/40 bg-sky-500/15 px-2.5 py-0.5 font-mono text-[11px] font-bold uppercase text-sky-700 dark:text-sky-300"
    >
      <Info className="h-3.5 w-3.5" />
      <span>INFO · 运行正常/提示</span>
    </span>
  );
}

export const AILogDiagnosisModal: React.FC<AILogDiagnosisModalProps> = ({
  open,
  onClose,
  source,
  deviceModel,
  logs,
  title = "AI 智能日志排障助手",
}) => {
  const [logDraft, setLogDraft] = useState(logs);
  const [analyzing, setAnalyzing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<AILogDiagnosisResponse | null>(null);

  const wasOpenRef = useRef(false);
  const reqIdRef = useRef(0);

  useEffect(() => {
    return () => {
      reqIdRef.current += 1;
    };
  }, []);

  const runDiagnosis = useCallback(
    async (rawText: string) => {
      const trimmed = rawText.trim();
      const reqId = ++reqIdRef.current;
      if (!trimmed) {
        setAnalyzing(false);
        setError("暂无可分析的日志内容，请先采集或粘贴异常日志片段");
        return;
      }
      setAnalyzing(true);
      setError(null);
      try {
        const resp = await diagnoseLogsAI({
          source,
          deviceModel,
          logs: trimmed,
        });
        if (reqId !== reqIdRef.current) {
          return;
        }
        setResult(resp);
      } catch (err) {
        if (reqId !== reqIdRef.current) {
          return;
        }
        setError(err instanceof Error ? err.message : "AI 日志排障请求失败");
      } finally {
        if (reqId === reqIdRef.current) {
          setAnalyzing(false);
        }
      }
    },
    [source, deviceModel]
  );

  useEffect(() => {
    if (!open) {
      if (wasOpenRef.current) {
        wasOpenRef.current = false;
        reqIdRef.current += 1;
        setAnalyzing(false);
      }
      return;
    }
    if (!wasOpenRef.current) {
      wasOpenRef.current = true;
      setLogDraft(logs);
      setResult(null);
      setError(null);
      if (logs.trim().length > 0) {
        void runDiagnosis(logs);
      }
    }
  }, [open, logs, runDiagnosis]);

  if (!open) {
    return null;
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      data-testid="ai-log-diagnosis-modal"
      className="fixed inset-0 z-[60] flex items-center justify-center bg-slate-950/65 p-4 backdrop-blur-sm"
    >
      <div className="flex max-h-[88vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
        <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600/15 text-indigo-600 dark:text-indigo-400">
              <Sparkles className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                {title}
              </h2>
              <p className="text-[11px] text-[var(--text-muted)]">
                数据源: <code className="font-mono">{source}</code>
                {deviceModel ? ` · 设备: ${deviceModel}` : ""}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭 AI 排障弹窗"
            className="rounded-lg p-1.5 text-[var(--text-muted)] hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
          {error && (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3.5 py-2.5 text-rose-700 dark:text-rose-300"
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}

          {analyzing ? (
            <div className="flex flex-col items-center justify-center gap-2.5 rounded-xl border border-subtle bg-canvas/45 py-10">
              <Loader2 className="h-6 w-6 animate-spin text-indigo-500" />
              <span className="font-medium text-[var(--text-secondary)]">
                正在解析异常堆栈、系统错误码与根因链路...
              </span>
            </div>
          ) : (
            result && (
              <div
                data-testid="ai-log-diagnosis-result"
                className="space-y-3.5 rounded-xl border border-indigo-500/30 bg-indigo-500/5 p-4"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {renderSeverityBadge(result.severity)}
                    <span
                      data-testid="ai-diag-category-badge"
                      className="rounded-md border border-subtle bg-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-[var(--text-primary)]"
                    >
                      {result.category}
                    </span>
                  </div>
                  <span className="rounded-full bg-indigo-500/15 px-2.5 py-0.5 font-mono text-[10px] font-semibold text-indigo-700 dark:text-indigo-300">
                    {result.engineUsed === "llm"
                      ? "LLM 大模型深度诊断"
                      : "离线启发式专家规则"}
                  </span>
                </div>

                <div>
                  <div className="text-[11px] font-semibold text-[var(--text-muted)]">
                    故障结论摘要
                  </div>
                  <p className="mt-1 text-sm font-semibold text-[var(--text-primary)]">
                    {result.summary}
                  </p>
                </div>

                <div className="rounded-xl border border-subtle bg-surface p-3">
                  <div className="text-[11px] font-semibold text-[var(--text-muted)]">
                    技术根因剖析 (Root Cause)
                  </div>
                  <p className="mt-1 whitespace-pre-wrap leading-relaxed text-[var(--text-primary)]">
                    {result.rootCause}
                  </p>
                </div>

                <div className="rounded-xl border border-subtle bg-surface p-3">
                  <div className="flex items-center gap-1.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                    <Wrench className="h-3.5 w-3.5" />
                    <span>分步修复与排查建议 ({result.recommendations.length})</span>
                  </div>
                  <ol className="mt-2 space-y-1.5">
                    {result.recommendations.map((rec, idx) => (
                      <li
                        key={`${idx}-${rec.slice(0, 16)}`}
                        className="flex items-start gap-2 leading-relaxed text-[var(--text-primary)]"
                      >
                        <span className="mt-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 font-mono text-[10px] font-bold text-emerald-700 dark:text-emerald-300">
                          {idx + 1}
                        </span>
                        <span>{rec}</span>
                      </li>
                    ))}
                  </ol>
                </div>
              </div>
            )
          )}

          {/* Editable Log Excerpt Box for Re-Diagnosis */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-medium text-[var(--text-secondary)]">
                待诊断日志片段 (可编辑或粘贴补充异常栈)
              </span>
              <button
                type="button"
                disabled={analyzing || !logDraft.trim()}
                onClick={() => void runDiagnosis(logDraft)}
                data-testid="ai-rerun-log-diag-btn"
                className="inline-flex h-7 items-center gap-1 rounded-lg bg-indigo-600 px-2.5 text-[11px] font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
              >
                <RefreshCw
                  className={`h-3 w-3 ${analyzing ? "animate-spin" : ""}`}
                />
                <span>重新 AI 诊断</span>
              </button>
            </div>
            <textarea
              rows={5}
              value={logDraft}
              onChange={(e) => setLogDraft(e.target.value)}
              placeholder="粘贴 AndroidRuntime FATAL EXCEPTION / ANR / MediaCodec / Sidecar 错误日志..."
              aria-label="待诊断日志文本"
              className="w-full rounded-xl border border-subtle bg-slate-950 p-3 font-mono text-[11px] leading-relaxed text-slate-200 focus:border-indigo-500 focus:outline-none"
            />
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-subtle bg-canvas/60 px-5 py-3 text-xs">
          <div className="flex items-center gap-1.5 text-[11px] text-[var(--text-muted)]">
            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
            <span>支持 Android Crash/ANR/OOM/MediaCodec 与 iOS WDA/usbmuxd 诊断</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="h-8 rounded-lg border border-subtle bg-surface px-3.5 font-medium text-[var(--text-primary)] hover:border-indigo-500/40"
          >
            完成
          </button>
        </div>
      </div>
    </div>
  );
};
