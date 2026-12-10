import type { WebViewTarget } from "@aerotest/protocol";
import {
  AlertCircle,
  ArrowRight,
  Check,
  Code2,
  Copy,
  Globe,
  Loader2,
  Play,
  RefreshCw,
  RotateCw,
  Trash2,
} from "lucide-react";
import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  buildWebViewCdpWsUrl,
  evalWebView,
  listWebViews,
} from "../lib/api";
import { copyTextToHostClipboard } from "../lib/clipboard";

export interface WebViewPanelProps {
  serial: string;
  platform?: string;
  disabled?: boolean;
}

interface ConsoleEntry {
  id: number;
  expression: string;
  output: string;
  isError: boolean;
  ts: number;
}

const QUICK_SNIPPETS = [
  { label: "页面标题", expr: "document.title" },
  { label: "当前 URL", expr: "location.href" },
  { label: "UserAgent", expr: "navigator.userAgent" },
  { label: "Cookie", expr: "document.cookie" },
];

export const WebViewPanel: React.FC<WebViewPanelProps> = ({
  serial,
  platform = "android",
  disabled = false,
}) => {
  const [targets, setTargets] = useState<WebViewTarget[]>([]);
  const [selectedKey, setSelectedKey] = useState<string>("");
  const [loadingTargets, setLoadingTargets] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [navUrl, setNavUrl] = useState("");
  const [navBusy, setNavBusy] = useState(false);

  const [exprInput, setExprInput] = useState("document.title");
  const [evaluating, setEvaluating] = useState(false);
  const [consoleEntries, setConsoleEntries] = useState<ConsoleEntry[]>([]);

  const [cdpWsUrl, setCdpWsUrl] = useState<string>("");
  const [copiedCdpUrl, setCopiedCdpUrl] = useState(false);

  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const navRefreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        clearTimeout(copyTimerRef.current);
        copyTimerRef.current = null;
      }
      if (navRefreshTimerRef.current !== null) {
        clearTimeout(navRefreshTimerRef.current);
        navRefreshTimerRef.current = null;
      }
    };
  }, []);

  const makeTargetKey = (t: WebViewTarget) => `${t.socketName}::${t.id}`;

  const loadTargets = useCallback(async () => {
    if (!serial || disabled) {
      return;
    }
    setLoadingTargets(true);
    setError(null);
    try {
      const list = await listWebViews(serial);
      setTargets(list);
      setSelectedKey((prev) => {
        if (prev && list.some((t) => makeTargetKey(t) === prev)) {
          return prev;
        }
        return list[0] ? makeTargetKey(list[0]) : "";
      });
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "扫描设备 WebView 调试目标失败"
      );
    } finally {
      setLoadingTargets(false);
    }
  }, [serial, disabled]);

  useEffect(() => {
    setTargets([]);
    setSelectedKey("");
    setConsoleEntries([]);
    setCdpWsUrl("");
    void loadTargets();
  }, [serial, loadTargets]);

  const activeTarget =
    targets.find((t) => makeTargetKey(t) === selectedKey) ?? targets[0] ?? null;

  useEffect(() => {
    if (!activeTarget) {
      setCdpWsUrl("");
      return;
    }
    setNavUrl(activeTarget.url || "");
    let cancelled = false;
    void buildWebViewCdpWsUrl(
      serial,
      activeTarget.socketName,
      activeTarget.id
    )
      .then((url) => {
        if (!cancelled) {
          setCdpWsUrl(url);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [serial, activeTarget]);

  const handleCopyCdpWs = async () => {
    if (!activeTarget) {
      return;
    }
    try {
      const url =
        cdpWsUrl ||
        (await buildWebViewCdpWsUrl(
          serial,
          activeTarget.socketName,
          activeTarget.id
        ));
      setCdpWsUrl(url);
      const ok = await copyTextToHostClipboard(url);
      if (ok) {
        setCopiedCdpUrl(true);
        if (copyTimerRef.current !== null) {
          clearTimeout(copyTimerRef.current);
        }
        copyTimerRef.current = setTimeout(() => {
          copyTimerRef.current = null;
          setCopiedCdpUrl(false);
        }, 1600);
      }
    } catch {
      // Ignore clipboard failure
    }
  };

  const runExpression = async (expression: string) => {
    const trimmed = expression.trim();
    if (!activeTarget || !trimmed || evaluating || disabled) {
      return;
    }
    setEvaluating(true);
    setError(null);
    try {
      const res = await evalWebView(serial, {
        socketName: activeTarget.socketName,
        targetId: activeTarget.id,
        expression: trimmed,
      });
      setConsoleEntries((prev) => [
        ...prev.slice(-39),
        {
          id: Date.now() + Math.random(),
          expression: trimmed,
          output: res.result ?? "",
          isError: Boolean(res.isError),
          ts: Date.now(),
        },
      ]);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "JS 执行失败";
      setConsoleEntries((prev) => [
        ...prev.slice(-39),
        {
          id: Date.now() + Math.random(),
          expression: trimmed,
          output: msg,
          isError: true,
          ts: Date.now(),
        },
      ]);
    } finally {
      setEvaluating(false);
    }
  };

  const handleNavigate = async (e: React.FormEvent) => {
    e.preventDefault();
    const targetUrl = navUrl.trim();
    if (!activeTarget || !targetUrl || navBusy || disabled) {
      return;
    }
    setNavBusy(true);
    setError(null);
    try {
      const res = await evalWebView(serial, {
        socketName: activeTarget.socketName,
        targetId: activeTarget.id,
        expression: `__cdp__:Page.navigate:${targetUrl}`,
      });
      if (res.isError) {
        setError(res.result || "页面跳转失败");
        return;
      }
      if (navRefreshTimerRef.current !== null) {
        clearTimeout(navRefreshTimerRef.current);
      }
      navRefreshTimerRef.current = setTimeout(() => {
        navRefreshTimerRef.current = null;
        void loadTargets();
      }, 500);
    } catch (err) {
      setError(err instanceof Error ? err.message : "页面跳转失败");
    } finally {
      setNavBusy(false);
    }
  };

  const handleReloadPage = async () => {
    if (!activeTarget || navBusy || disabled) {
      return;
    }
    setNavBusy(true);
    setError(null);
    try {
      const res = await evalWebView(serial, {
        socketName: activeTarget.socketName,
        targetId: activeTarget.id,
        expression: "__cdp__:Page.reload",
      });
      if (res.isError) {
        setError(res.result || "刷新页面失败");
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "刷新页面失败");
    } finally {
      setNavBusy(false);
    }
  };

  const isIOS = platform === "ios";

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      {/* Header & Target Discovery */}
      <div className="flex items-center justify-between gap-2 rounded-xl border border-subtle bg-canvas/50 p-2.5">
        <div className="flex items-center gap-2">
          <Globe className="h-4 w-4 text-blue-500" />
          <span className="text-xs font-semibold text-[var(--text-primary)]">
            {isIOS ? "iOS WebKit 调试目标" : "Android CDP WebView 列表"}
          </span>
          <span className="rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--text-secondary)]">
            {targets.length}
          </span>
        </div>
        <button
          type="button"
          disabled={loadingTargets || disabled}
          onClick={() => void loadTargets()}
          className="inline-flex h-7 items-center gap-1 rounded-lg border border-subtle bg-surface px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
        >
          <RefreshCw
            className={`h-3 w-3 ${loadingTargets ? "animate-spin" : ""}`}
          />
          <span>扫描</span>
        </button>
      </div>

      {error && (
        <div
          role="alert"
          className="flex items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 text-[11px] text-rose-700 dark:text-rose-300"
        >
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          <span className="break-all">{error}</span>
        </div>
      )}

      {targets.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-subtle bg-canvas/35 px-4 py-8 text-center">
          <Globe className="h-6 w-6 text-[var(--text-muted)] opacity-60" />
          <div className="text-xs font-medium text-[var(--text-secondary)]">
            {loadingTargets
              ? "正在扫描可调试的 WebView / 浏览器页面..."
              : "当前未发现活跃的可调试 WebView"}
          </div>
          <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
            {isIOS
              ? "请在真机开启「设置 → Safari → 高级 → 网页检查器」，并在宿主运行 ios_webkit_debug_proxy 监听 9222 端口。"
              : "请打开 Chrome 页面或已启用 WebView.setWebContentsDebuggingEnabled(true) 的混合应用页面，零端口转发自动直连 @webview_devtools_remote。"}
          </p>
        </div>
      ) : (
        <>
          {/* Discovered Target List */}
          <div className="max-h-36 shrink-0 space-y-1.5 overflow-y-auto pr-0.5">
            {targets.map((t) => {
              const key = makeTargetKey(t);
              const selected = activeTarget && makeTargetKey(activeTarget) === key;
              return (
                <button
                  key={key}
                  type="button"
                  onClick={() => setSelectedKey(key)}
                  className={`flex w-full flex-col items-start gap-0.5 rounded-xl border p-2.5 text-left transition-colors ${
                    selected
                      ? "border-blue-500 bg-blue-500/10"
                      : "border-subtle bg-canvas/45 hover:border-blue-500/40"
                  }`}
                >
                  <div className="flex w-full items-center justify-between gap-2">
                    <span className="truncate text-xs font-semibold text-[var(--text-primary)]">
                      {t.title || "(无标题页面)"}
                    </span>
                    <span className="shrink-0 rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px] text-[var(--text-secondary)]">
                      {t.packageName || t.socketName}
                    </span>
                  </div>
                  <div className="w-full truncate font-mono text-[11px] text-blue-600 dark:text-blue-400">
                    {t.url || "about:blank"}
                  </div>
                  <div className="w-full truncate font-mono text-[10px] text-[var(--text-muted)]">
                    socket: {t.socketName} · id: {t.id}
                  </div>
                </button>
              );
            })}
          </div>

          {activeTarget && (
            <>
              {/* Quick URL Navigation / Reload + 1-Click Copy CDP WebSocket Endpoint */}
              <div className="shrink-0 space-y-2 rounded-xl border border-subtle bg-canvas/45 p-2.5">
                <form onSubmit={handleNavigate} className="flex items-center gap-1.5">
                  <input
                    type="text"
                    value={navUrl}
                    onChange={(e) => setNavUrl(e.target.value)}
                    placeholder="https://... 输入目标 URL 跳转"
                    aria-label="WebView 页面跳转 URL"
                    className="h-7 min-w-0 flex-1 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[11px] text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={navBusy || !navUrl.trim() || disabled}
                    title="跳转至该 URL"
                    className="inline-flex h-7 shrink-0 items-center gap-1 rounded-lg bg-blue-600 px-2.5 text-[11px] font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  >
                    <ArrowRight className="h-3 w-3" />
                    <span>跳转</span>
                  </button>
                  <button
                    type="button"
                    disabled={navBusy || disabled}
                    onClick={() => void handleReloadPage()}
                    title="刷新当前 WebView 页面"
                    className="inline-flex h-7 shrink-0 items-center justify-center rounded-lg border border-subtle bg-surface px-2 text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)] disabled:opacity-50"
                  >
                    <RotateCw
                      className={`h-3 w-3 ${navBusy ? "animate-spin" : ""}`}
                    />
                  </button>
                </form>

                <div className="flex items-center justify-between gap-2 rounded-lg border border-subtle bg-surface px-2 py-1">
                  <span
                    title={cdpWsUrl}
                    className="min-w-0 flex-1 truncate font-mono text-[10px] text-[var(--text-muted)]"
                  >
                    {cdpWsUrl || "CDP WebSocket 隧道就绪"}
                  </span>
                  <button
                    type="button"
                    onClick={() => void handleCopyCdpWs()}
                    data-testid="copy-cdp-ws-btn"
                    className="inline-flex shrink-0 items-center gap-1 rounded border border-subtle bg-canvas px-2 py-0.5 text-[10px] font-semibold text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
                  >
                    {copiedCdpUrl ? (
                      <>
                        <Check className="h-2.5 w-2.5 text-emerald-500" />
                        <span className="text-emerald-600 dark:text-emerald-400">
                          已复制 CDP WS
                        </span>
                      </>
                    ) : (
                      <>
                        <Copy className="h-2.5 w-2.5" />
                        <span>复制 CDP WS 地址</span>
                      </>
                    )}
                  </button>
                </div>
              </div>

              {/* Interactive JS Console */}
              <div className="flex min-h-0 flex-1 flex-col gap-2 rounded-xl border border-subtle bg-canvas/45 p-2.5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5">
                    <Code2 className="h-3.5 w-3.5 text-indigo-500" />
                    <span className="text-xs font-semibold text-[var(--text-primary)]">
                      JS 实时控制台 (Runtime.evaluate)
                    </span>
                  </div>
                  {consoleEntries.length > 0 && (
                    <button
                      type="button"
                      onClick={() => setConsoleEntries([])}
                      className="inline-flex items-center gap-1 text-[10px] text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                    >
                      <Trash2 className="h-3 w-3" />
                      <span>清空</span>
                    </button>
                  )}
                </div>

                {/* Quick Snippets */}
                <div className="flex flex-wrap gap-1">
                  {QUICK_SNIPPETS.map((sn) => (
                    <button
                      key={sn.expr}
                      type="button"
                      disabled={evaluating || disabled}
                      onClick={() => {
                        setExprInput(sn.expr);
                        void runExpression(sn.expr);
                      }}
                      className="rounded border border-subtle bg-surface px-2 py-0.5 font-mono text-[10px] text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-blue-600 dark:hover:text-blue-400"
                    >
                      {sn.label}
                    </button>
                  ))}
                </div>

                {/* Console Output History */}
                <div className="min-h-[110px] flex-1 space-y-1.5 overflow-y-auto rounded-lg border border-subtle bg-slate-950 p-2 font-mono text-[11px] text-slate-100">
                  {consoleEntries.length === 0 ? (
                    <div className="py-4 text-center text-[11px] text-slate-500">
                      输入任意 JS 表达式或 Promise (自动 await) 在真机 WebView 内执行
                    </div>
                  ) : (
                    consoleEntries.map((entry) => (
                      <div
                        key={entry.id}
                        className="space-y-0.5 border-b border-slate-800/80 pb-1.5 last:border-b-0"
                      >
                        <div className="text-cyan-300">&gt; {entry.expression}</div>
                        <pre
                          className={`whitespace-pre-wrap break-all ${
                            entry.isError ? "text-rose-400" : "text-emerald-300"
                          }`}
                        >
                          {entry.output || "(empty)"}
                        </pre>
                      </div>
                    ))
                  )}
                </div>

                {/* Expression Input */}
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    void runExpression(exprInput);
                  }}
                  className="flex items-center gap-1.5"
                >
                  <input
                    type="text"
                    value={exprInput}
                    onChange={(e) => setExprInput(e.target.value)}
                    placeholder="输入 JS 表达式，例如 document.querySelectorAll('a').length"
                    aria-label="JS 控制台表达式"
                    className="h-8 min-w-0 flex-1 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={evaluating || !exprInput.trim() || disabled}
                    className="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg bg-blue-600 px-3 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                  >
                    {evaluating ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Play className="h-3.5 w-3.5" />
                    )}
                    <span>执行</span>
                  </button>
                </form>
              </div>
            </>
          )}
        </>
      )}
    </div>
  );
};
