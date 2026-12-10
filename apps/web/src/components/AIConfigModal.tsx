import {
  AI_CLEAR_API_KEY_SENTINEL,
  type AIConfig,
  type AIProviderType,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Bot,
  CheckCircle2,
  Eye,
  KeyRound,
  Loader2,
  Save,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import React, { useEffect, useState } from "react";
import { getAIConfig, updateAIConfig } from "../lib/api";

export interface AIConfigModalProps {
  open: boolean;
  onClose: () => void;
  onSaved?: (cfg: AIConfig) => void;
}

const PROVIDER_PRESETS: Array<{
  value: AIProviderType;
  label: string;
  defaultBaseUrl: string;
  defaultModel: string;
  defaultVisionModel: string;
}> = [
  {
    value: "openai",
    label: "OpenAI",
    defaultBaseUrl: "https://api.openai.com/v1",
    defaultModel: "gpt-4o-mini",
    defaultVisionModel: "gpt-4o",
  },
  {
    value: "deepseek",
    label: "DeepSeek",
    defaultBaseUrl: "https://api.deepseek.com/v1",
    defaultModel: "deepseek-chat",
    defaultVisionModel: "",
  },
  {
    value: "qwen",
    label: "通义千问 Qwen",
    defaultBaseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    defaultModel: "qwen-plus",
    defaultVisionModel: "qwen-vl-max",
  },
  {
    value: "gemini",
    label: "Google Gemini",
    defaultBaseUrl: "https://generativelanguage.googleapis.com/v1beta/openai",
    defaultModel: "gemini-2.5-flash",
    defaultVisionModel: "gemini-2.5-flash",
  },
  {
    value: "custom",
    label: "企业私有大模型网关 Custom",
    defaultBaseUrl: "http://127.0.0.1:11434/v1",
    defaultModel: "qwen2.5:14b",
    defaultVisionModel: "",
  },
];

export const AIConfigModal: React.FC<AIConfigModalProps> = ({
  open,
  onClose,
  onSaved,
}) => {
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [provider, setProvider] = useState<AIProviderType>("openai");
  const [baseUrl, setBaseUrl] = useState("https://api.openai.com/v1");
  const [model, setModel] = useState("gpt-4o-mini");
  const [visionModel, setVisionModel] = useState("");
  const [apiKeyInput, setApiKeyInput] = useState("");
  const [apiKeyMasked, setApiKeyMasked] = useState("");
  const [hasApiKey, setHasApiKey] = useState(false);
  const [clearStoredKey, setClearStoredKey] = useState(false);
  const [enableSelfHealing, setEnableSelfHealing] = useState(true);

  useEffect(() => {
    if (!open) {
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    setNotice(null);
    setApiKeyInput("");
    setClearStoredKey(false);

    void getAIConfig()
      .then((cfg) => {
        if (cancelled) {
          return;
        }
        setProvider(cfg.provider || "openai");
        setBaseUrl(cfg.baseUrl || "https://api.openai.com/v1");
        setModel(cfg.model || "gpt-4o-mini");
        setVisionModel(cfg.visionModel || "");
        setApiKeyMasked(cfg.apiKeyMasked || "");
        setHasApiKey(Boolean(cfg.hasApiKey));
        setEnableSelfHealing(Boolean(cfg.enableSelfHealing));
      })
      .catch((err) => {
        if (!cancelled) {
          setError(
            err instanceof Error ? err.message : "读取 AI 引擎配置失败"
          );
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [open]);

  if (!open) {
    return null;
  }

  const handleSelectProvider = (next: AIProviderType) => {
    setProvider(next);
    const preset = PROVIDER_PRESETS.find((p) => p.value === next);
    if (preset) {
      setBaseUrl(preset.defaultBaseUrl);
      setModel(preset.defaultModel);
      setVisionModel(preset.defaultVisionModel);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (saving) {
      return;
    }
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const apiKeyPayload = clearStoredKey
        ? AI_CLEAR_API_KEY_SENTINEL
        : apiKeyInput.trim() || undefined;
      const saved = await updateAIConfig({
        provider,
        baseUrl: baseUrl.trim(),
        model: model.trim(),
        visionModel: visionModel.trim() || undefined,
        apiKey: apiKeyPayload,
        enableSelfHealing,
      });
      setApiKeyMasked(saved.apiKeyMasked || "");
      setHasApiKey(Boolean(saved.hasApiKey));
      setApiKeyInput("");
      setClearStoredKey(false);
      setNotice("AI 网关与回放自愈配置已保存生效");
      onSaved?.(saved);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存 AI 配置失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="AI 大模型网关与自愈配置"
      data-testid="ai-config-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
    >
      <div className="w-full max-w-xl overflow-hidden rounded-2xl border border-subtle bg-surface shadow-2xl">
        <div className="flex items-center justify-between border-b border-subtle bg-canvas/70 px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600/15 text-indigo-600 dark:text-indigo-400">
              <Bot className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                AI 大模型网关与智能自愈配置
              </h2>
              <p className="text-[11px] text-[var(--text-muted)]">
                支持 BYOK 云端大模型或企业内网 Ollama / vLLM 私有网关，未配置密钥自动回退高智商离线启发式引擎
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭 AI 配置弹窗"
            className="rounded-lg p-1.5 text-[var(--text-muted)] hover:bg-slate-500/15 hover:text-[var(--text-primary)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4 p-5 text-xs">
          {error && (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3.5 py-2.5 text-rose-700 dark:text-rose-300"
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span className="break-all">{error}</span>
            </div>
          )}

          {notice && (
            <div className="flex items-center gap-2 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-3.5 py-2.5 font-medium text-emerald-700 dark:text-emerald-300">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              <span>{notice}</span>
            </div>
          )}

          {loading ? (
            <div className="flex items-center justify-center gap-2 py-10 text-[var(--text-muted)]">
              <Loader2 className="h-4 w-4 animate-spin text-indigo-500" />
              <span>正在加载工作区 AI 配置...</span>
            </div>
          ) : (
            <>
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    AI 服务提供商 (Provider)
                  </label>
                  <select
                    value={provider}
                    aria-label="AI 服务提供商"
                    data-testid="ai-provider-select"
                    onChange={(e) =>
                      handleSelectProvider(e.target.value as AIProviderType)
                    }
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  >
                    {PROVIDER_PRESETS.map((item) => (
                      <option key={item.value} value={item.value}>
                        {item.label}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    API Base URL (OpenAI 兼容网关)
                  </label>
                  <input
                    type="text"
                    value={baseUrl}
                    onChange={(e) => setBaseUrl(e.target.value)}
                    placeholder="https://api.openai.com/v1"
                    aria-label="AI Base URL"
                    data-testid="ai-base-url-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    文本推理模型 (Text Model)
                  </label>
                  <input
                    type="text"
                    value={model}
                    onChange={(e) => setModel(e.target.value)}
                    placeholder="gpt-4o-mini / deepseek-chat / qwen-plus"
                    aria-label="文本推理模型"
                    data-testid="ai-model-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  />
                </div>

                <div>
                  <label className="flex items-center gap-1 font-medium text-[var(--text-secondary)]">
                    <Eye className="h-3.5 w-3.5 text-indigo-500" />
                    <span>多模态视觉模型 (Vision Model · 可选)</span>
                  </label>
                  <input
                    type="text"
                    value={visionModel}
                    onChange={(e) => setVisionModel(e.target.value)}
                    placeholder="如 gpt-4o / qwen-vl-max (截图视觉自愈用)"
                    aria-label="多模态视觉模型"
                    data-testid="ai-vision-model-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none"
                  />
                </div>
              </div>

              <div>
                <div className="flex items-center justify-between">
                  <label className="flex items-center gap-1 font-medium text-[var(--text-secondary)]">
                    <KeyRound className="h-3.5 w-3.5 text-amber-500" />
                    <span>API Key 密钥</span>
                    {hasApiKey && !clearStoredKey && (
                      <span
                        data-testid="ai-key-masked-badge"
                        className="ml-1 rounded bg-emerald-500/15 px-1.5 py-0.5 font-mono text-[10px] text-emerald-700 dark:text-emerald-300"
                      >
                        已存: {apiKeyMasked || "********"}
                      </span>
                    )}
                    {clearStoredKey && (
                      <span className="ml-1 rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] text-rose-600 dark:text-rose-300">
                        保存后将清除已存密钥
                      </span>
                    )}
                  </label>

                  {hasApiKey && (
                    <button
                      type="button"
                      onClick={() => {
                        setClearStoredKey((v) => !v);
                        setApiKeyInput("");
                      }}
                      data-testid="ai-clear-key-btn"
                      className="inline-flex items-center gap-1 text-[11px] font-medium text-rose-600 hover:underline dark:text-rose-400"
                    >
                      <Trash2 className="h-3 w-3" />
                      <span>{clearStoredKey ? "取消清除" : "清除已存密钥"}</span>
                    </button>
                  )}
                </div>

                <input
                  type="password"
                  value={apiKeyInput}
                  disabled={clearStoredKey}
                  onChange={(e) => setApiKeyInput(e.target.value)}
                  placeholder={
                    hasApiKey
                      ? "留空则保留现有加密密钥；输入新值则覆盖..."
                      : provider === "custom"
                        ? "内网无鉴权网关可留空，或输入 Bearer Token..."
                        : "输入 sk-... (服务端脱敏存储，前端永不回显明文)"
                  }
                  aria-label="AI API Key"
                  data-testid="ai-api-key-input"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-xs text-[var(--text-primary)] focus:border-indigo-500 focus:outline-none disabled:opacity-50"
                />
              </div>

              {/* Enable Playback AI Self-Healing Toggle */}
              <label className="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-subtle bg-canvas/55 p-3">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-1.5 font-semibold text-[var(--text-primary)]">
                    <Sparkles className="h-3.5 w-3.5 text-amber-500" />
                    <span>启用回放 AI 视觉/语义自愈</span>
                  </div>
                  <p className="text-[11px] text-[var(--text-muted)]">
                    当 App 改版导致控件 ID / XPath 变动超时，自动结合屏幕截图与实时控件树语义定位等价控件并标记为 HEALED
                  </p>
                </div>
                <input
                  type="checkbox"
                  checked={enableSelfHealing}
                  onChange={(e) => setEnableSelfHealing(e.target.checked)}
                  aria-label="启用回放 AI 视觉/语义自愈"
                  data-testid="ai-self-healing-switch"
                  className="h-4 w-4 rounded text-indigo-600"
                />
              </label>

              <div className="flex items-center justify-end gap-2 border-t border-subtle pt-3">
                <button
                  type="button"
                  onClick={onClose}
                  className="h-8 rounded-lg border border-subtle bg-canvas px-3 text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                >
                  关闭
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  data-testid="save-ai-config-btn"
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 text-xs font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
                >
                  {saving ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Save className="h-3.5 w-3.5" />
                  )}
                  <span>保存 AI 配置</span>
                </button>
              </div>
            </>
          )}
        </form>
      </div>
    </div>
  );
};
