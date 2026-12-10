import {
  AlertCircle,
  Building2,
  KeyRound,
  Lock,
  ShieldCheck,
  User,
} from "lucide-react";
import React, { useEffect, useState } from "react";
import { getSSOConfig, type SSOConfigView } from "../lib/api";
import { useAuthStore } from "../stores/authStore";

export const AuthPage: React.FC = () => {
  const {
    setupRequired,
    loading,
    error,
    setupAdmin,
    login,
    ssoLogin,
    clearError,
  } = useAuthStore();

  const [username, setUsername] = useState(setupRequired ? "admin" : "");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [localValidationErr, setLocalValidationErr] = useState<string | null>(
    null
  );

  // Enterprise SSO quick-login state
  const [ssoConfig, setSsoConfig] = useState<SSOConfigView | null>(null);
  const [ssoExpanded, setSsoExpanded] = useState(false);
  const [ssoWorkspaceId, setSsoWorkspaceId] = useState("default");
  const [ssoTokenOrEmail, setSsoTokenOrEmail] = useState("");
  const [ssoSecretOrCode, setSsoSecretOrCode] = useState("");

  useEffect(() => {
    if (setupRequired) {
      return;
    }
    let cancelled = false;
    void getSSOConfig()
      .then((cfg) => {
        if (!cancelled) {
          setSsoConfig(cfg);
          if (cfg.workspaceId) {
            setSsoWorkspaceId(cfg.workspaceId);
          }
        }
      })
      .catch(() => {
        // Unauthenticated server mode may protect /sso/config; manual SSO toggle remains available
      });
    return () => {
      cancelled = true;
    };
  }, [setupRequired]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLocalValidationErr(null);
    clearError();

    const trimmedUser = username.trim();
    if (!trimmedUser) {
      setLocalValidationErr("请输入用户名");
      return;
    }
    if (!password) {
      setLocalValidationErr("请输入登录密码");
      return;
    }

    if (setupRequired) {
      if (password.length < 6) {
        setLocalValidationErr("管理员密码长度至少为 6 位字符");
        return;
      }
      if (password !== confirmPassword) {
        setLocalValidationErr("两次输入的密码不一致，请重新确认");
        return;
      }
      await setupAdmin(trimmedUser, password);
    } else {
      await login(trimmedUser, password);
    }
  };

  const handleQuickSSOLogin = async () => {
    setLocalValidationErr(null);
    clearError();

    // Check URL callback code/id_token if present
    const urlParams =
      typeof window !== "undefined"
        ? new URLSearchParams(window.location.search)
        : null;
    const callbackCode = urlParams?.get("code")?.trim() || "";
    const callbackIdToken = urlParams?.get("id_token")?.trim() || "";

    if (callbackIdToken || callbackCode) {
      await ssoLogin({
        workspaceId: ssoWorkspaceId.trim() || "default",
        idToken: callbackIdToken || undefined,
        code: callbackCode || undefined,
      });
      return;
    }

    if (!ssoExpanded) {
      setSsoExpanded(true);
      return;
    }

    const primary = ssoTokenOrEmail.trim();
    const secondary = ssoSecretOrCode.trim();
    if (!primary && !secondary) {
      setLocalValidationErr(
        "请输入企业 OIDC ID Token / 授权码，或 LDAP 企业邮箱与凭证"
      );
      return;
    }

    const isJwtLike = primary.split(".").length === 3;
    const isEmailOrUser = !isJwtLike && primary.length > 0;
    await ssoLogin({
      workspaceId: ssoWorkspaceId.trim() || "default",
      idToken: isJwtLike ? primary : undefined,
      email: isEmailOrUser && primary.includes("@") ? primary : undefined,
      username: isEmailOrUser && !primary.includes("@") ? primary : undefined,
      password: isEmailOrUser && secondary ? secondary : undefined,
      code: !isJwtLike && !isEmailOrUser && secondary ? secondary : undefined,
    });
  };

  const displayError = localValidationErr || error;
  const ssoConfigured = Boolean(ssoConfig?.enabled);

  return (
    <main className="flex min-h-[calc(100vh-3.5rem)] items-center justify-center px-4 py-12">
      <div className="w-full max-w-md rounded-2xl border border-subtle bg-surface p-7 shadow-xl">
        <div className="flex items-center gap-3">
          <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-blue-600/10 text-blue-600 dark:bg-blue-500/15 dark:text-blue-400">
            {setupRequired ? (
              <ShieldCheck className="h-6 w-6" />
            ) : (
              <KeyRound className="h-6 w-6" />
            )}
          </div>
          <div>
            <h1 className="text-lg font-semibold tracking-tight text-[var(--text-primary)]">
              {setupRequired
                ? "初始化 AeroTest 管理员"
                : "登录 AeroTest 工作台"}
            </h1>
            <p className="text-xs text-[var(--text-muted)]">
              {setupRequired
                ? "首次在服务端模式启动，请设置管理员账号与密码"
                : "验证身份以访问团队 Android / iOS 云真机矩阵"}
            </p>
          </div>
        </div>

        {displayError && (
          <div
            role="alert"
            className="mt-4 flex items-start gap-2 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-700 dark:text-rose-300"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{displayError}</span>
          </div>
        )}

        <form onSubmit={(e) => void handleSubmit(e)} className="mt-5 space-y-4">
          <div>
            <label
              htmlFor="auth-username"
              className="block text-xs font-medium text-[var(--text-secondary)]"
            >
              {setupRequired ? "管理员用户名" : "用户名"}
            </label>
            <div className="relative mt-1.5">
              <User className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--text-muted)]" />
              <input
                id="auth-username"
                type="text"
                autoComplete="username"
                value={username}
                onChange={(e) => {
                  setUsername(e.target.value);
                  setLocalValidationErr(null);
                }}
                placeholder="例如 admin"
                className="h-10 w-full rounded-xl border border-subtle bg-canvas pl-9 pr-3 text-sm text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20"
              />
            </div>
          </div>

          <div>
            <label
              htmlFor="auth-password"
              className="block text-xs font-medium text-[var(--text-secondary)]"
            >
              {setupRequired ? "设置登录密码" : "登录密码"}
            </label>
            <div className="relative mt-1.5">
              <Lock className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--text-muted)]" />
              <input
                id="auth-password"
                type="password"
                autoComplete={
                  setupRequired ? "new-password" : "current-password"
                }
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  setLocalValidationErr(null);
                }}
                placeholder={setupRequired ? "至少 6 位字符" : "输入账号密码"}
                className="h-10 w-full rounded-xl border border-subtle bg-canvas pl-9 pr-3 text-sm text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20"
              />
            </div>
          </div>

          {setupRequired && (
            <div>
              <label
                htmlFor="auth-confirm-password"
                className="block text-xs font-medium text-[var(--text-secondary)]"
              >
                确认登录密码
              </label>
              <div className="relative mt-1.5">
                <Lock className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--text-muted)]" />
                <input
                  id="auth-confirm-password"
                  type="password"
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => {
                    setConfirmPassword(e.target.value);
                    setLocalValidationErr(null);
                  }}
                  placeholder="再次输入管理员密码"
                  className="h-10 w-full rounded-xl border border-subtle bg-canvas pl-9 pr-3 text-sm text-[var(--text-primary)] placeholder:text-[var(--text-muted)] focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20"
                />
              </div>
            </div>
          )}

          <button
            type="submit"
            disabled={loading}
            className="mt-2 flex h-10 w-full items-center justify-center rounded-xl bg-blue-600 px-4 text-sm font-semibold text-white shadow-sm shadow-blue-600/25 transition-all hover:bg-blue-500 disabled:cursor-wait disabled:opacity-65"
          >
            {loading
              ? "正在处理..."
              : setupRequired
                ? "完成初始化并进入工作台"
                : "进入工作台"}
          </button>
        </form>

        {/* Enterprise SSO Quick-Login Section */}
        {!setupRequired && (ssoConfigured || ssoExpanded) && (
          <div className="mt-5 space-y-3 border-t border-subtle pt-4">
            {ssoExpanded && (
              <div className="space-y-2.5 rounded-xl border border-subtle bg-canvas/55 p-3 text-xs">
                <div className="grid grid-cols-1 gap-2">
                  <input
                    type="text"
                    value={ssoWorkspaceId}
                    onChange={(e) => setSsoWorkspaceId(e.target.value)}
                    placeholder="目标工作区 ID (默认 default)"
                    aria-label="SSO 工作区 ID"
                    className="h-8 rounded-lg border border-subtle bg-surface px-2.5 font-mono text-[var(--text-primary)]"
                  />
                  <input
                    type="text"
                    value={ssoTokenOrEmail}
                    onChange={(e) => setSsoTokenOrEmail(e.target.value)}
                    placeholder="输入 OIDC ID Token，或 LDAP 企业邮箱/用户名"
                    aria-label="SSO 令牌或企业邮箱"
                    data-testid="sso-token-or-email-input"
                    className="h-8 rounded-lg border border-subtle bg-surface px-2.5 text-[var(--text-primary)]"
                  />
                  <input
                    type="password"
                    value={ssoSecretOrCode}
                    onChange={(e) => setSsoSecretOrCode(e.target.value)}
                    placeholder="LDAP 密码 / OIDC 授权码 (使用 ID Token 时可留空)"
                    aria-label="SSO 密码或授权码"
                    className="h-8 rounded-lg border border-subtle bg-surface px-2.5 text-[var(--text-primary)]"
                  />
                </div>
              </div>
            )}

            <button
              type="button"
              disabled={loading}
              onClick={() => void handleQuickSSOLogin()}
              data-testid="sso-quick-login-btn"
              className="flex h-10 w-full items-center justify-center gap-2 rounded-xl border border-indigo-500/40 bg-indigo-500/10 px-4 text-xs font-semibold text-indigo-700 transition-colors hover:bg-indigo-600 hover:text-white dark:text-indigo-300 dark:hover:bg-indigo-600 dark:hover:text-white disabled:opacity-60"
            >
              <Building2 className="h-4 w-4" />
              <span>
                {ssoConfigured
                  ? `使用企业 SSO 单点登录 (${(ssoConfig?.protocol || "oidc").toUpperCase()})`
                  : "提交企业 SSO 登录验证"}
              </span>
            </button>
          </div>
        )}

        {!setupRequired && !ssoConfigured && !ssoExpanded && (
          <div className="mt-4 border-t border-subtle pt-3 text-center">
            <button
              type="button"
              onClick={() => setSsoExpanded(true)}
              data-testid="toggle-sso-login-link"
              className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)] hover:text-indigo-600 dark:hover:text-indigo-400"
            >
              <Building2 className="h-3.5 w-3.5" />
              <span>使用企业 SSO (OIDC / LDAP) 单点登录</span>
            </button>
          </div>
        )}
      </div>
    </main>
  );
};
