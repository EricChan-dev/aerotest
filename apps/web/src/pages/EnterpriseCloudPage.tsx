import {
  AI_CLEAR_API_KEY_SENTINEL,
  type AuditLogEntry,
  type AuthUser,
  type DeviceApproval,
  type SSOProtocol,
  type WatermarkPolicy,
  type WorkspaceMember,
  type WorkspacePlan,
  type WorkspaceRole,
} from "@aerotest/protocol";
import {
  AlertCircle,
  Building2,
  Check,
  CheckCircle2,
  ClipboardCheck,
  CreditCard,
  Eye,
  FileSearch,
  KeyRound,
  Loader2,
  Plus,
  RefreshCw,
  Save,
  Search,
  Shield,
  ShieldCheck,
  Sparkles,
  Trash2,
  UserPlus,
  Users,
  X,
  XCircle,
} from "lucide-react";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { WatermarkOverlay } from "../components/WatermarkOverlay";
import {
  type BillingUsageResponse,
  createApproval,
  createWorkspace,
  getBillingUsage,
  getSSOConfig,
  getWatermarkPolicy,
  listApprovals,
  listAuditLogs,
  listWorkspaceMembers,
  listWorkspaces,
  removeWorkspaceMember,
  reviewApproval,
  type SSOConfigView,
  updateApprovalPolicy,
  updateBillingPlan,
  updateSSOConfig,
  updateWatermarkPolicy,
  upsertWorkspaceMember,
  type WorkspaceRecordView,
} from "../lib/api";
import { useDeviceStore } from "../stores/deviceStore";
import { useWorkspaceStore } from "../stores/workspaceStore";

export interface EnterpriseCloudPageProps {
  currentUser: AuthUser | null;
}

type EnterpriseTab =
  | "workspaces"
  | "approvals"
  | "security"
  | "audit"
  | "billing";

const ROLE_OPTIONS: Array<{ value: WorkspaceRole; label: string }> = [
  { value: "super_admin", label: "super_admin (超级管理员)" },
  { value: "workspace_admin", label: "workspace_admin (工作区管理员)" },
  { value: "qa_engineer", label: "qa_engineer (测试工程师)" },
  { value: "developer", label: "developer (研发工程师)" },
  { value: "viewer", label: "viewer (只读观察员)" },
];

const SSO_DEFAULT_ROLE_OPTIONS: Array<{ value: WorkspaceRole; label: string }> =
  ROLE_OPTIONS.filter((r) => r.value !== "super_admin");

const PLAN_TIERS: Array<{
  plan: WorkspacePlan;
  title: string;
  badge: string;
  concurrency: number;
  credits: number;
  desc: string;
}> = [
  {
    plan: "community",
    title: "Community 社区版",
    badge: "Open Core",
    concurrency: 2,
    credits: 100,
    desc: "适合个人与小微研发团队本地/局域网真机远控与基础自动化回放",
  },
  {
    plan: "cloud_pro",
    title: "Cloud Pro 专业云版",
    badge: "团队推荐",
    concurrency: 10,
    credits: 5000,
    desc: "10 路并发矩阵回放、月度 5,000 AI 自愈与生成额度、工作区细粒度 RBAC",
  },
  {
    plan: "enterprise",
    title: "Enterprise 旗舰企业版",
    badge: "金融级安全",
    concurrency: 50,
    credits: 50000,
    desc: "50 路大规模真机并发、50,000 AI 额度、OIDC/LDAP SSO、借用审批与动态防泄密水印",
  },
];

function formatDateTime(ms?: number): string {
  if (!ms || ms <= 0) {
    return "--";
  }
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(
    d.getHours()
  )}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export const EnterpriseCloudPage: React.FC<EnterpriseCloudPageProps> = ({
  currentUser,
}) => {
  const {
    workspaceId: activeWorkspaceId,
    setWorkspaceId,
    loadWorkspaces: syncGlobalWorkspaces,
    upsertLocalWorkspace,
  } = useWorkspaceStore();
  const devicesMap = useDeviceStore((s) => s.devices);

  const [activeTab, setActiveTab] = useState<EnterpriseTab>("workspaces");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Tab 1: Workspaces & RBAC Members
  const [workspaces, setWorkspaces] = useState<WorkspaceRecordView[]>([]);
  const [members, setMembers] = useState<WorkspaceMember[]>([]);
  const [newWsId, setNewWsId] = useState("");
  const [newWsName, setNewWsName] = useState("");
  const [newWsPlan, setNewWsPlan] = useState<WorkspacePlan>("cloud_pro");
  const [creatingWs, setCreatingWs] = useState(false);

  const [memberUsername, setMemberUsername] = useState("");
  const [memberRole, setMemberRole] = useState<WorkspaceRole>("qa_engineer");
  const [savingMember, setSavingMember] = useState(false);

  // Tab 2: Device Borrowing Approvals
  const [approvals, setApprovals] = useState<DeviceApproval[]>([]);
  const [requireBorrowApproval, setRequireBorrowApproval] = useState(false);
  const [togglingPolicy, setTogglingPolicy] = useState(false);
  const [reqSerial, setReqSerial] = useState("");
  const [reqDuration, setReqDuration] = useState(60);
  const [reqReason, setReqReason] = useState("核心版本回归借用真机");
  const [submittingReq, setSubmittingReq] = useState(false);
  const [reviewingId, setReviewingId] = useState<string | null>(null);

  // Tab 3: SSO & Dynamic Watermark
  const [ssoConfig, setSsoConfig] = useState<SSOConfigView | null>(null);
  const [ssoEnabled, setSsoEnabled] = useState(false);
  const [ssoProtocol, setSsoProtocol] = useState<SSOProtocol>("oidc");
  const [ssoIssuerUrl, setSsoIssuerUrl] = useState("");
  const [ssoClientId, setSsoClientId] = useState("");
  const [ssoClientSecret, setSsoClientSecret] = useState("");
  const [ssoClearSecret, setSsoClearSecret] = useState(false);
  const [ssoDomainsText, setSsoDomainsText] = useState("");
  const [ssoDefaultRole, setSsoDefaultRole] =
    useState<WorkspaceRole>("developer");
  const [savingSso, setSavingSso] = useState(false);

  const [watermark, setWatermark] = useState<WatermarkPolicy>({
    workspaceId: activeWorkspaceId,
    enabled: false,
    showUsername: true,
    showIp: true,
    showTimestamp: true,
    customText: "AeroTest Confidential",
    opacity: 0.18,
  });
  const [savingWatermark, setSavingWatermark] = useState(false);

  // Tab 4: Security Audit Logs
  const [auditLogs, setAuditLogs] = useState<AuditLogEntry[]>([]);
  const [auditActionFilter, setAuditActionFilter] = useState("");
  const [auditSearchKeyword, setAuditSearchKeyword] = useState("");

  // Tab 5: Cloud Billing & AI Credits
  const [billing, setBilling] = useState<BillingUsageResponse | null>(null);
  const [updatingPlan, setUpdatingPlan] = useState<string | null>(null);

  const applySsoView = (cfg: SSOConfigView) => {
    setSsoConfig(cfg);
    setSsoEnabled(Boolean(cfg.enabled));
    setSsoProtocol((cfg.protocol as SSOProtocol) || "oidc");
    setSsoIssuerUrl(cfg.issuerUrl || "");
    setSsoClientId(cfg.clientId || "");
    setSsoClientSecret("");
    setSsoClearSecret(false);
    setSsoDomainsText((cfg.allowedDomains || []).join(", "));
    setSsoDefaultRole(cfg.defaultRole || "developer");
  };

  const loadAll = useCallback(
    async (wsId: string, isCancelled?: () => boolean) => {
      setLoading(true);
      setError(null);
      try {
        const [wsRes, memRes, aprRes, ssoRes, wmRes, billRes, audRes] =
          await Promise.all([
            listWorkspaces().catch(() => ({
              workspaces: [],
              activeWorkspaceId: wsId,
              role: "viewer",
            })),
            listWorkspaceMembers(wsId).catch(() => []),
            listApprovals().catch(() => ({
              approvals: [],
              requireBorrowApproval: false,
            })),
            getSSOConfig().catch(() => null),
            getWatermarkPolicy().catch(() => null),
            getBillingUsage().catch(() => null),
            listAuditLogs({ limit: 100 }).catch(() => []),
          ]);

        if (isCancelled?.()) {
          return;
        }

        setWorkspaces(wsRes.workspaces);
        setMembers(memRes);
        setApprovals(aprRes.approvals);
        setRequireBorrowApproval(aprRes.requireBorrowApproval);
        if (ssoRes) {
          applySsoView(ssoRes);
        } else {
          setSsoConfig(null);
          setSsoEnabled(false);
          setSsoProtocol("oidc");
          setSsoIssuerUrl("");
          setSsoClientId("");
          setSsoClientSecret("");
          setSsoClearSecret(false);
          setSsoDomainsText("");
          setSsoDefaultRole("developer");
        }
        if (wmRes) {
          setWatermark(wmRes);
        } else {
          setWatermark({
            workspaceId: wsId,
            enabled: false,
            showUsername: true,
            showIp: true,
            showTimestamp: true,
            customText: "AeroTest Confidential",
            opacity: 0.18,
          });
        }
        setBilling(billRes);
        setAuditLogs(audRes);
      } catch (err) {
        if (isCancelled?.()) {
          return;
        }
        setError(
          err instanceof Error ? err.message : "加载企业与云管理数据失败"
        );
      } finally {
        if (!isCancelled?.()) {
          setLoading(false);
        }
      }
    },
    []
  );

  useEffect(() => {
    let cancelled = false;
    void loadAll(activeWorkspaceId, () => cancelled);
    return () => {
      cancelled = true;
    };
  }, [activeWorkspaceId, loadAll]);

  const knownDevices = useMemo(() => Object.values(devicesMap), [devicesMap]);

  useEffect(() => {
    if (!reqSerial && knownDevices.length > 0) {
      setReqSerial(knownDevices[0]!.serial);
    }
  }, [knownDevices, reqSerial]);

  // --- Handlers: Workspaces & RBAC ---

  const handleCreateWorkspace = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedName = newWsName.trim();
    if (!trimmedName || creatingWs) {
      return;
    }
    setCreatingWs(true);
    setError(null);
    setNotice(null);
    try {
      const created = await createWorkspace({
        id: newWsId.trim() || undefined,
        name: trimmedName,
        plan: newWsPlan,
      });
      setWorkspaces((prev) => [...prev, created]);
      upsertLocalWorkspace(created);
      setNewWsId("");
      setNewWsName("");
      setNotice(`已创建多租户工作区「${created.name}」(${created.id})`);
      void syncGlobalWorkspaces();
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建工作区失败");
    } finally {
      setCreatingWs(false);
    }
  };

  const handleSwitchWorkspace = (targetWsId: string) => {
    setWorkspaceId(targetWsId);
    setNotice(`已切换至工作区 ${targetWsId}`);
  };

  const handleUpsertMember = async (e: React.FormEvent) => {
    e.preventDefault();
    const uname = memberUsername.trim();
    if (!uname || savingMember) {
      return;
    }
    setSavingMember(true);
    setError(null);
    setNotice(null);
    try {
      const saved = await upsertWorkspaceMember(activeWorkspaceId, {
        username: uname,
        role: memberRole,
      });
      setMembers((prev) => {
        const exists = prev.some((m) => m.userId === saved.userId);
        return exists
          ? prev.map((m) => (m.userId === saved.userId ? saved : m))
          : [...prev, saved];
      });
      setMemberUsername("");
      setNotice(`成员 ${saved.username} 角色已更新为 ${saved.role}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存工作区成员角色失败");
    } finally {
      setSavingMember(false);
    }
  };

  const handleQuickChangeRole = async (
    mem: WorkspaceMember,
    nextRole: WorkspaceRole
  ) => {
    setError(null);
    try {
      const saved = await upsertWorkspaceMember(activeWorkspaceId, {
        userId: mem.userId,
        username: mem.username,
        role: nextRole,
      });
      setMembers((prev) =>
        prev.map((m) => (m.userId === saved.userId ? saved : m))
      );
      setNotice(`成员 ${saved.username} 已调整为 ${saved.role}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "修改成员角色失败");
    }
  };

  const handleRemoveMember = async (mem: WorkspaceMember) => {
    setError(null);
    try {
      await removeWorkspaceMember(activeWorkspaceId, mem.userId);
      setMembers((prev) => prev.filter((m) => m.userId !== mem.userId));
      setNotice(`已移除成员 ${mem.username}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "移除成员失败");
    }
  };

  // --- Handlers: Device Borrowing Approvals ---

  const handleToggleApprovalPolicy = async (next: boolean) => {
    if (togglingPolicy) {
      return;
    }
    setTogglingPolicy(true);
    setError(null);
    try {
      const resp = await updateApprovalPolicy(next);
      setRequireBorrowApproval(resp.requireBorrowApproval);
      setNotice(
        resp.requireBorrowApproval
          ? "已开启工作区强制设备借用审批门禁"
          : "已关闭强制设备借用审批门禁"
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "更新借用审批策略失败");
    } finally {
      setTogglingPolicy(false);
    }
  };

  const handleCreateBorrowApproval = async (e: React.FormEvent) => {
    e.preventDefault();
    const ser = reqSerial.trim();
    if (!ser || submittingReq) {
      return;
    }
    setSubmittingReq(true);
    setError(null);
    try {
      const created = await createApproval({
        serial: ser,
        durationMinutes: Math.max(5, reqDuration || 60),
        reason: reqReason.trim() || "真机调试借用申请",
      });
      setApprovals((prev) => [created, ...prev]);
      setNotice(`已提交设备 ${created.serial} 借用审批单`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "提交借用申请失败");
    } finally {
      setSubmittingReq(false);
    }
  };

  const handleReviewApproval = async (id: string, approved: boolean) => {
    if (reviewingId) {
      return;
    }
    setReviewingId(id);
    setError(null);
    try {
      const updated = await reviewApproval(id, { approved });
      setApprovals((prev) =>
        prev.map((item) => (item.id === updated.id ? updated : item))
      );
      setNotice(
        `审批单 ${updated.id} 已${approved ? "批准放行" : "驳回"}`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "审批操作失败");
    } finally {
      setReviewingId(null);
    }
  };

  // --- Handlers: SSO & Watermark ---

  const handleSaveSSO = async (e: React.FormEvent) => {
    e.preventDefault();
    if (savingSso) {
      return;
    }
    setSavingSso(true);
    setError(null);
    try {
      const domains = ssoDomainsText
        .split(/[,;\s]+/)
        .map((d) => d.trim())
        .filter(Boolean);
      const secretPayload = ssoClearSecret
        ? AI_CLEAR_API_KEY_SENTINEL
        : ssoClientSecret.trim() || undefined;
      const saved = await updateSSOConfig({
        enabled: ssoEnabled,
        protocol: ssoProtocol,
        issuerUrl: ssoIssuerUrl.trim(),
        clientId: ssoClientId.trim(),
        clientSecret: secretPayload,
        allowedDomains: domains,
        defaultRole: ssoDefaultRole,
      });
      applySsoView(saved);
      setNotice("企业 SSO (OIDC / LDAP) 单点登录配置已保存");
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存 SSO 配置失败");
    } finally {
      setSavingSso(false);
    }
  };

  const handleSaveWatermark = async (e: React.FormEvent) => {
    e.preventDefault();
    if (savingWatermark) {
      return;
    }
    setSavingWatermark(true);
    setError(null);
    try {
      const saved = await updateWatermarkPolicy({
        ...watermark,
        workspaceId: activeWorkspaceId,
      });
      setWatermark(saved);
      setNotice("动态防泄密屏幕水印策略已保存");
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存水印策略失败");
    } finally {
      setSavingWatermark(false);
    }
  };

  // --- Handlers: Audit Logs & Billing ---

  const handleRefreshAuditLogs = async () => {
    setError(null);
    try {
      const list = await listAuditLogs({
        action: auditActionFilter.trim() || undefined,
        limit: 100,
      });
      setAuditLogs(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : "查询安全审计日志失败");
    }
  };

  const filteredAuditLogs = useMemo(() => {
    const q = auditSearchKeyword.trim().toLowerCase();
    if (!q) {
      return auditLogs;
    }
    return auditLogs.filter((entry) =>
      [
        entry.actorName,
        entry.actorRole,
        entry.action,
        entry.targetType,
        entry.targetId,
        entry.detail,
        entry.remoteIp,
      ]
        .join(" ")
        .toLowerCase()
        .includes(q)
    );
  }, [auditLogs, auditSearchKeyword]);

  const handleSelectPlanTier = async (
    plan: WorkspacePlan,
    resetUsedCredits = false
  ) => {
    if (updatingPlan) {
      return;
    }
    setUpdatingPlan(plan);
    setError(null);
    try {
      const updated = await updateBillingPlan({
        plan,
        resetUsedCredits,
      });
      setBilling(updated);
      upsertLocalWorkspace(updated);
      setWorkspaces((prev) =>
        prev.map((w) => (w.id === updated.id ? { ...w, ...updated } : w))
      );
      setNotice(`当前工作区套餐已切换至 ${plan.toUpperCase()}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "更新 Cloud 套餐失败");
    } finally {
      setUpdatingPlan(null);
    }
  };

  const totalAiCredits = billing?.monthlyAiCredits ?? 1000;
  const usedAiCredits = billing?.usedAiCredits ?? 0;
  const aiUsagePct =
    totalAiCredits > 0
      ? Math.min(100, Math.round((usedAiCredits / totalAiCredits) * 100))
      : 0;
  const deviceMinutes =
    billing?.usedDeviceMinutes && billing.usedDeviceMinutes > 0
      ? billing.usedDeviceMinutes
      : billing?.usedDeviceSeconds
        ? Math.round((billing.usedDeviceSeconds / 60) * 10) / 10
        : 0;

  return (
    <main
      data-testid="enterprise-cloud-page"
      className="mx-auto max-w-[1920px] space-y-4 px-5 py-5"
    >
      {/* Top Sub-Navigation Bar */}
      <section className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-subtle bg-surface px-4 py-3 shadow-sm">
        <div
          role="tablist"
          aria-label="企业与云管理模块"
          className="flex flex-wrap items-center gap-1 rounded-lg border border-subtle bg-canvas p-0.5"
        >
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "workspaces"}
            data-testid="ee-tab-workspaces"
            onClick={() => setActiveTab("workspaces")}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
              activeTab === "workspaces"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <Building2 className="h-3.5 w-3.5" />
            <span>多租户工作区与 RBAC 成员</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "approvals"}
            data-testid="ee-tab-approvals"
            onClick={() => setActiveTab("approvals")}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
              activeTab === "approvals"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <ClipboardCheck className="h-3.5 w-3.5" />
            <span>设备借用审批流</span>
            {approvals.filter((a) => a.status === "PENDING").length > 0 && (
              <span className="rounded-full bg-amber-500/20 px-1.5 py-0.2 font-mono text-[10px] font-bold text-amber-700 dark:text-amber-300">
                {approvals.filter((a) => a.status === "PENDING").length}
              </span>
            )}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "security"}
            data-testid="ee-tab-security"
            onClick={() => setActiveTab("security")}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
              activeTab === "security"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <Shield className="h-3.5 w-3.5" />
            <span>企业 SSO 与防泄密水印</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "audit"}
            data-testid="ee-tab-audit"
            onClick={() => setActiveTab("audit")}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
              activeTab === "audit"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <FileSearch className="h-3.5 w-3.5" />
            <span>安全审计日志</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "billing"}
            data-testid="ee-tab-billing"
            onClick={() => setActiveTab("billing")}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition-all ${
              activeTab === "billing"
                ? "bg-surface text-blue-600 shadow-sm dark:text-blue-400"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            <CreditCard className="h-3.5 w-3.5" />
            <span>Cloud 套餐与 AI 额度计费</span>
          </button>
        </div>

        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-lg border border-subtle bg-canvas px-2.5 py-1 font-mono text-[11px] text-[var(--text-secondary)]">
            当前工作区: <strong>{activeWorkspaceId}</strong>
          </span>
          <button
            type="button"
            disabled={loading}
            onClick={() => void loadAll(activeWorkspaceId)}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-subtle bg-canvas px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:border-blue-500/40 hover:text-[var(--text-primary)]"
          >
            <RefreshCw
              className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`}
            />
            <span>刷新</span>
          </button>
        </div>
      </section>

      {error && (
        <div
          role="alert"
          className="flex items-center justify-between gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-700 dark:text-rose-300"
        >
          <div className="flex items-center gap-2">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
          <button
            type="button"
            onClick={() => setError(null)}
            className="rounded p-1 hover:bg-rose-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {notice && (
        <div className="flex items-center justify-between gap-2 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-700 dark:text-emerald-300">
          <div className="flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            <span>{notice}</span>
          </div>
          <button
            type="button"
            onClick={() => setNotice(null)}
            className="rounded p-1 hover:bg-emerald-500/15"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* TAB 1: Multi-Tenant Workspaces & Fine-Grained RBAC Members */}
      {activeTab === "workspaces" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: Workspaces Inventory & Creation */}
          <section className="space-y-4 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Building2 className="h-4 w-4 text-blue-500" />
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  多租户工作区列表 ({workspaces.length})
                </h2>
              </div>
            </div>

            <div className="space-y-2">
              {workspaces.map((ws) => {
                const isCurrent = ws.id === activeWorkspaceId;
                return (
                  <div
                    key={ws.id}
                    data-testid={`workspace-card-${ws.id}`}
                    className={`flex items-center justify-between gap-3 rounded-xl border p-3 text-xs ${
                      isCurrent
                        ? "border-blue-500 bg-blue-500/10"
                        : "border-subtle bg-canvas/45"
                    }`}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate font-semibold text-[var(--text-primary)]">
                          {ws.name}
                        </span>
                        <span className="rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px]">
                          {ws.id}
                        </span>
                        <span className="rounded bg-indigo-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-indigo-700 dark:text-indigo-300">
                          {ws.plan}
                        </span>
                      </div>
                      <div className="mt-1 font-mono text-[11px] text-[var(--text-muted)]">
                        并发上限 {ws.maxConcurrentRuns} 路 · AI 额度{" "}
                        {ws.usedAiCredits}/{ws.monthlyAiCredits}
                      </div>
                    </div>

                    {isCurrent ? (
                      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-1 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                        <Check className="h-3 w-3" />
                        <span>当前激活</span>
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => handleSwitchWorkspace(ws.id)}
                        data-testid={`switch-ws-btn-${ws.id}`}
                        className="h-7 shrink-0 rounded-lg border border-subtle bg-surface px-2.5 text-[11px] font-semibold text-blue-600 hover:border-blue-500/40 dark:text-blue-400"
                      >
                        切换至此工作区
                      </button>
                    )}
                  </div>
                );
              })}
            </div>

            <form
              onSubmit={handleCreateWorkspace}
              className="space-y-3 border-t border-subtle pt-4 text-xs"
            >
              <div className="font-semibold text-[var(--text-primary)]">
                创建隔离租户工作区 (仅 super_admin)
              </div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <input
                  type="text"
                  value={newWsName}
                  onChange={(e) => setNewWsName(e.target.value)}
                  placeholder="工作区显示名称 (如：核心支付事业部)"
                  aria-label="新工作区名称"
                  data-testid="create-ws-name-input"
                  className="h-8 rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
                <input
                  type="text"
                  value={newWsId}
                  onChange={(e) => setNewWsId(e.target.value)}
                  placeholder="自定义标识 ID (可选，如 ws_pay)"
                  aria-label="新工作区 ID"
                  data-testid="create-ws-id-input"
                  className="h-8 rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)] focus:border-blue-500 focus:outline-none"
                />
              </div>
              <div className="flex items-center gap-2">
                <select
                  value={newWsPlan}
                  aria-label="新工作区套餐"
                  onChange={(e) =>
                    setNewWsPlan(e.target.value as WorkspacePlan)
                  }
                  className="h-8 flex-1 rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                >
                  <option value="community">Community 社区版</option>
                  <option value="cloud_pro">Cloud Pro 专业云版</option>
                  <option value="enterprise">Enterprise 企业旗舰版</option>
                </select>
                <button
                  type="submit"
                  disabled={!newWsName.trim() || creatingWs}
                  data-testid="create-ws-submit-btn"
                  className="inline-flex h-8 items-center gap-1 rounded-lg bg-blue-600 px-3 font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
                >
                  <Plus className="h-3.5 w-3.5" />
                  <span>新建工作区</span>
                </button>
              </div>
            </form>
          </section>

          {/* Right: RBAC Members of Active Workspace */}
          <section className="space-y-4 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-7">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Users className="h-4 w-4 text-indigo-500" />
                <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                  工作区「{activeWorkspaceId}」RBAC 成员与角色绑定 (
                  {members.length})
                </h2>
              </div>
            </div>

            <form
              onSubmit={handleUpsertMember}
              className="grid grid-cols-1 gap-2 rounded-xl border border-subtle bg-canvas/45 p-3 text-xs sm:grid-cols-12"
            >
              <input
                type="text"
                value={memberUsername}
                onChange={(e) => setMemberUsername(e.target.value)}
                placeholder="输入用户名或企业邮箱 (如 qa_alice)..."
                aria-label="成员用户名"
                data-testid="rbac-member-username-input"
                className="h-8 rounded-lg border border-subtle bg-surface px-2.5 text-[var(--text-primary)] sm:col-span-5"
              />
              <select
                value={memberRole}
                aria-label="分配 RBAC 角色"
                data-testid="rbac-member-role-select"
                onChange={(e) =>
                  setMemberRole(e.target.value as WorkspaceRole)
                }
                className="h-8 rounded-lg border border-subtle bg-surface px-2 text-[var(--text-primary)] sm:col-span-4"
              >
                {ROLE_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
              <button
                type="submit"
                disabled={!memberUsername.trim() || savingMember}
                data-testid="rbac-add-member-btn"
                className="inline-flex h-8 items-center justify-center gap-1 rounded-lg bg-indigo-600 px-3 font-semibold text-white hover:bg-indigo-500 disabled:opacity-50 sm:col-span-3"
              >
                <UserPlus className="h-3.5 w-3.5" />
                <span>添加 / 授权</span>
              </button>
            </form>

            {members.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/35 py-10 text-center text-xs text-[var(--text-muted)]">
                当前工作区暂无显式绑定的附加成员，可通过上方表单授予细粒度 RBAC 角色。
              </div>
            ) : (
              <div className="space-y-2">
                {members.map((mem) => (
                  <div
                    key={mem.userId}
                    data-testid={`rbac-member-row-${mem.username}`}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-subtle bg-canvas/45 px-3.5 py-2.5 text-xs"
                  >
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="font-semibold text-[var(--text-primary)]">
                          {mem.username}
                        </span>
                        <span className="font-mono text-[10px] text-[var(--text-muted)]">
                          ({mem.userId})
                        </span>
                      </div>
                      <div className="mt-0.5 text-[10px] text-[var(--text-muted)]">
                        授权时间: {formatDateTime(mem.addedAt)}
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <select
                        value={mem.role}
                        aria-label={`修改 ${mem.username} 角色`}
                        onChange={(e) =>
                          void handleQuickChangeRole(
                            mem,
                            e.target.value as WorkspaceRole
                          )
                        }
                        className="h-7 rounded-lg border border-subtle bg-surface px-2 font-mono text-[11px] text-[var(--text-primary)]"
                      >
                        {ROLE_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.value}
                          </option>
                        ))}
                      </select>

                      <button
                        type="button"
                        onClick={() => void handleRemoveMember(mem)}
                        aria-label={`移除成员 ${mem.username}`}
                        className="rounded-lg p-1.5 text-[var(--text-muted)] hover:bg-rose-500/15 hover:text-rose-500"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      )}

      {/* TAB 2: Device Borrowing Approval Workflow */}
      {activeTab === "approvals" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          <section className="space-y-4 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-4">
            <label className="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-subtle bg-canvas/55 p-3.5 text-xs">
              <div className="space-y-1">
                <div className="flex items-center gap-1.5 font-semibold text-[var(--text-primary)]">
                  <ShieldCheck className="h-4 w-4 text-blue-500" />
                  <span>强制设备借用审批</span>
                </div>
                <p className="text-[11px] leading-relaxed text-[var(--text-muted)]">
                  开启后，非管理员成员发起真机远控前必须持有未过期的 APPROVED 借用审批单
                </p>
              </div>
              <input
                type="checkbox"
                checked={requireBorrowApproval}
                disabled={togglingPolicy}
                aria-label="强制设备借用审批"
                data-testid="toggle-borrow-approval-policy"
                onChange={(e) =>
                  void handleToggleApprovalPolicy(e.target.checked)
                }
                className="h-4 w-4 rounded text-blue-600"
              />
            </label>

            <form
              onSubmit={handleCreateBorrowApproval}
              className="space-y-3 border-t border-subtle pt-4 text-xs"
            >
              <h3 className="font-semibold text-[var(--text-primary)]">
                发起设备借用申请
              </h3>
              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  设备序列号 (Serial)
                </label>
                <input
                  type="text"
                  value={reqSerial}
                  onChange={(e) => setReqSerial(e.target.value)}
                  placeholder="输入或选择真机序列号..."
                  aria-label="申请借用设备序列号"
                  data-testid="ee-approval-serial-input"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                />
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  借用时长 (分钟)
                </label>
                <input
                  type="number"
                  min={5}
                  max={10080}
                  value={reqDuration}
                  onChange={(e) =>
                    setReqDuration(
                      Number.parseInt(e.target.value || "60", 10) || 60
                    )
                  }
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                />
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  申请原因
                </label>
                <input
                  type="text"
                  value={reqReason}
                  onChange={(e) => setReqReason(e.target.value)}
                  placeholder="输入借用原因..."
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                />
              </div>

              <button
                type="submit"
                disabled={!reqSerial.trim() || submittingReq}
                data-testid="ee-submit-approval-btn"
                className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-3 font-semibold text-white hover:bg-blue-500 disabled:opacity-50"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>提交借用审批</span>
              </button>
            </form>
          </section>

          <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-8">
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              设备借用审批队列 ({approvals.length})
            </h2>

            {approvals.length === 0 ? (
              <div className="rounded-xl border border-dashed border-subtle bg-canvas/35 py-12 text-center text-xs text-[var(--text-muted)]">
                当前工作区暂无设备借用审批记录
              </div>
            ) : (
              <div className="space-y-2.5">
                {approvals.map((ap) => (
                  <div
                    key={ap.id}
                    data-testid={`approval-row-${ap.id}`}
                    className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-subtle bg-canvas/45 p-3.5 text-xs"
                  >
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono font-semibold text-[var(--text-primary)]">
                          {ap.serial}
                        </span>
                        <span className="rounded bg-slate-500/15 px-1.5 py-0.5 font-mono text-[10px]">
                          {ap.durationMinutes} 分钟
                        </span>
                        <span
                          data-testid={`approval-status-${ap.id}`}
                          className={`rounded-full px-2 py-0.5 font-mono text-[10px] font-bold ${
                            ap.status === "APPROVED"
                              ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                              : ap.status === "REJECTED"
                                ? "bg-rose-500/15 text-rose-700 dark:text-rose-300"
                                : "bg-amber-500/15 text-amber-700 dark:text-amber-300"
                          }`}
                        >
                          {ap.status}
                        </span>
                      </div>
                      <div className="text-[var(--text-secondary)]">
                        申请人: <strong>{ap.requesterName}</strong> · 事由:{" "}
                        {ap.reason}
                      </div>
                      <div className="font-mono text-[10px] text-[var(--text-muted)]">
                        申请时间: {formatDateTime(ap.createdAt)}
                        {ap.reviewerName
                          ? ` · 审批人: ${ap.reviewerName}`
                          : ""}
                        {ap.expiresAt
                          ? ` · 到期: ${formatDateTime(ap.expiresAt)}`
                          : ""}
                      </div>
                    </div>

                    {ap.status === "PENDING" && (
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          disabled={reviewingId === ap.id}
                          onClick={() => void handleReviewApproval(ap.id, true)}
                          data-testid={`approve-btn-${ap.id}`}
                          className="inline-flex h-7 items-center gap-1 rounded-lg bg-emerald-600 px-2.5 text-[11px] font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
                        >
                          <Check className="h-3 w-3" />
                          <span>批准</span>
                        </button>
                        <button
                          type="button"
                          disabled={reviewingId === ap.id}
                          onClick={() =>
                            void handleReviewApproval(ap.id, false)
                          }
                          data-testid={`reject-btn-${ap.id}`}
                          className="inline-flex h-7 items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 text-[11px] font-semibold text-rose-700 hover:bg-rose-600 hover:text-white dark:text-rose-300 disabled:opacity-50"
                        >
                          <XCircle className="h-3 w-3" />
                          <span>驳回</span>
                        </button>
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      )}

      {/* TAB 3: Enterprise SSO (OIDC / LDAP) & Dynamic Screen Watermark */}
      {activeTab === "security" && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
          {/* Left: Enterprise OIDC / LDAP SSO */}
          <section className="rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-6">
            <form onSubmit={handleSaveSSO} className="space-y-3.5 text-xs">
              <div className="flex items-center justify-between border-b border-subtle pb-3">
                <div className="flex items-center gap-2">
                  <KeyRound className="h-4 w-4 text-indigo-500" />
                  <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                    企业单点登录 SSO (OIDC / LDAP)
                  </h2>
                </div>
                <label className="inline-flex cursor-pointer items-center gap-2">
                  <span className="font-medium text-[var(--text-secondary)]">
                    启用 SSO
                  </span>
                  <input
                    type="checkbox"
                    checked={ssoEnabled}
                    onChange={(e) => setSsoEnabled(e.target.checked)}
                    data-testid="sso-enabled-switch"
                    className="h-4 w-4 rounded text-indigo-600"
                  />
                </label>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    认证协议 (Protocol)
                  </label>
                  <select
                    value={ssoProtocol}
                    onChange={(e) =>
                      setSsoProtocol(e.target.value as SSOProtocol)
                    }
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                  >
                    <option value="oidc">OpenID Connect (OIDC / OAuth2)</option>
                    <option value="ldap">Enterprise LDAP / AD 网关</option>
                  </select>
                </div>

                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    首次登录自动授权默认角色
                  </label>
                  <select
                    value={ssoDefaultRole}
                    onChange={(e) =>
                      setSsoDefaultRole(e.target.value as WorkspaceRole)
                    }
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                  >
                    {SSO_DEFAULT_ROLE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  Issuer URL / LDAP 认证网关地址
                </label>
                <input
                  type="text"
                  value={ssoIssuerUrl}
                  onChange={(e) => setSsoIssuerUrl(e.target.value)}
                  placeholder="https://sso.corp.example.com"
                  data-testid="sso-issuer-input"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                />
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    Client ID
                  </label>
                  <input
                    type="text"
                    value={ssoClientId}
                    onChange={(e) => setSsoClientId(e.target.value)}
                    placeholder="aerotest-enterprise-web"
                    data-testid="sso-client-id-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                  />
                </div>

                <div>
                  <div className="flex items-center justify-between gap-2">
                    <label className="inline-flex items-center gap-1.5 font-medium text-[var(--text-secondary)]">
                      <span>Client Secret</span>
                      {ssoConfig?.hasClientSecret && !ssoClearSecret && (
                        <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 font-mono text-[10px] text-emerald-700 dark:text-emerald-300">
                          已存: {ssoConfig.clientSecretMasked || "****"}
                        </span>
                      )}
                      {ssoClearSecret && (
                        <span className="rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] text-rose-600 dark:text-rose-300">
                          保存后将清除已存密钥
                        </span>
                      )}
                    </label>
                    {ssoConfig?.hasClientSecret && (
                      <button
                        type="button"
                        data-testid="sso-clear-secret-btn"
                        onClick={() => {
                          setSsoClearSecret((v) => !v);
                          setSsoClientSecret("");
                        }}
                        className="inline-flex items-center gap-1 text-[11px] font-medium text-rose-600 hover:underline dark:text-rose-400"
                      >
                        <Trash2 className="h-3 w-3" />
                        <span>{ssoClearSecret ? "取消清除" : "清除已存密钥"}</span>
                      </button>
                    )}
                  </div>
                  <input
                    type="password"
                    disabled={ssoClearSecret}
                    value={ssoClientSecret}
                    onChange={(e) => setSsoClientSecret(e.target.value)}
                    placeholder={
                      ssoConfig?.hasClientSecret
                        ? "留空保留现有密钥..."
                        : "输入 OIDC/LDAP 密钥..."
                    }
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                  />
                </div>
              </div>

              <div>
                <label className="block font-medium text-[var(--text-secondary)]">
                  允许登录的企业邮箱域名白名单 (逗号分隔，留空不限)
                </label>
                <input
                  type="text"
                  value={ssoDomainsText}
                  onChange={(e) => setSsoDomainsText(e.target.value)}
                  placeholder="corp.example.com, fintech.cn"
                  className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
                />
              </div>

              <button
                type="submit"
                disabled={savingSso}
                data-testid="save-sso-config-btn"
                className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 font-semibold text-white hover:bg-indigo-500 disabled:opacity-50"
              >
                {savingSso ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                <span>保存 SSO 配置</span>
              </button>
            </form>
          </section>

          {/* Right: Dynamic Screen Watermark & Live Preview */}
          <section className="rounded-xl border border-subtle bg-surface p-4 shadow-sm lg:col-span-6">
            <form
              onSubmit={handleSaveWatermark}
              className="space-y-3.5 text-xs"
            >
              <div className="flex items-center justify-between border-b border-subtle pb-3">
                <div className="flex items-center gap-2">
                  <Eye className="h-4 w-4 text-emerald-500" />
                  <h2 className="text-sm font-semibold text-[var(--text-primary)]">
                    动态防泄密屏幕盲水印策略
                  </h2>
                </div>
                <label className="inline-flex cursor-pointer items-center gap-2">
                  <span className="font-medium text-[var(--text-secondary)]">
                    启用远控水印
                  </span>
                  <input
                    type="checkbox"
                    checked={watermark.enabled}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        enabled: e.target.checked,
                      }))
                    }
                    data-testid="watermark-enabled-switch"
                    className="h-4 w-4 rounded text-emerald-600"
                  />
                </label>
              </div>

              <div className="grid grid-cols-3 gap-2">
                <label className="flex cursor-pointer items-center gap-2 rounded-lg border border-subtle bg-canvas/50 px-2.5 py-2">
                  <input
                    type="checkbox"
                    checked={watermark.showUsername}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        showUsername: e.target.checked,
                      }))
                    }
                  />
                  <span>显示账号名</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2 rounded-lg border border-subtle bg-canvas/50 px-2.5 py-2">
                  <input
                    type="checkbox"
                    checked={watermark.showIp}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        showIp: e.target.checked,
                      }))
                    }
                  />
                  <span>显示来源 IP</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2 rounded-lg border border-subtle bg-canvas/50 px-2.5 py-2">
                  <input
                    type="checkbox"
                    checked={watermark.showTimestamp}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        showTimestamp: e.target.checked,
                      }))
                    }
                  />
                  <span>显示时间戳</span>
                </label>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    自定义企业保密文案
                  </label>
                  <input
                    type="text"
                    value={watermark.customText}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        customText: e.target.value,
                      }))
                    }
                    placeholder="AeroTest Confidential"
                    data-testid="watermark-custom-text-input"
                    className="mt-1 h-8 w-full rounded-lg border border-subtle bg-canvas px-2.5 text-[var(--text-primary)]"
                  />
                </div>

                <div>
                  <label className="block font-medium text-[var(--text-secondary)]">
                    水印不透明度 ({Math.round((watermark.opacity || 0.18) * 100)}
                    %)
                  </label>
                  <input
                    type="range"
                    min={0.05}
                    max={0.65}
                    step={0.01}
                    value={watermark.opacity || 0.18}
                    onChange={(e) =>
                      setWatermark((prev) => ({
                        ...prev,
                        opacity: Number.parseFloat(e.target.value) || 0.18,
                      }))
                    }
                    className="mt-2.5 w-full"
                  />
                </div>
              </div>

              {/* Live Preview Box */}
              <div className="relative h-36 overflow-hidden rounded-xl border border-slate-800 bg-gradient-to-br from-slate-900 via-slate-950 to-indigo-950 p-3 text-slate-300">
                <div className="text-[11px] font-medium text-slate-400">
                  真机远控屏幕水印实时预览{" "}
                  {!watermark.enabled && "(当前未启用，开启开关后在远控台生效)"}
                </div>
                <WatermarkOverlay
                  policy={{ ...watermark, enabled: true }}
                  username={currentUser?.name || "qa_engineer"}
                  clientIp="10.24.16.88"
                />
              </div>

              <button
                type="submit"
                disabled={savingWatermark}
                data-testid="save-watermark-btn"
                className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-600 px-3.5 font-semibold text-white hover:bg-emerald-500 disabled:opacity-50"
              >
                {savingWatermark ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                <span>保存水印策略</span>
              </button>
            </form>
          </section>
        </div>
      )}

      {/* TAB 4: Security Audit Logs */}
      {activeTab === "audit" && (
        <section className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-[var(--text-primary)]">
              不可篡改安全审计日志 ({filteredAuditLogs.length})
            </h2>

            <div className="flex flex-wrap items-center gap-2 text-xs">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--text-muted)]" />
                <input
                  type="text"
                  value={auditSearchKeyword}
                  onChange={(e) => setAuditSearchKeyword(e.target.value)}
                  placeholder="搜索操作人、动作、目标、IP..."
                  aria-label="搜索审计日志"
                  data-testid="audit-search-input"
                  className="h-8 w-56 rounded-lg border border-subtle bg-canvas pl-8 pr-2.5 text-[var(--text-primary)]"
                />
              </div>

              <input
                type="text"
                value={auditActionFilter}
                onChange={(e) => setAuditActionFilter(e.target.value)}
                placeholder="按 action 精确过滤..."
                className="h-8 w-40 rounded-lg border border-subtle bg-canvas px-2.5 font-mono text-[var(--text-primary)]"
              />

              <button
                type="button"
                onClick={() => void handleRefreshAuditLogs()}
                data-testid="refresh-audit-logs-btn"
                className="inline-flex h-8 items-center gap-1 rounded-lg border border-subtle bg-canvas px-2.5 font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                <span>查询</span>
              </button>
            </div>
          </div>

          <div className="overflow-x-auto rounded-xl border border-subtle">
            <table
              data-testid="audit-logs-table"
              className="w-full border-collapse text-left text-xs"
            >
              <thead>
                <tr className="border-b border-subtle bg-canvas/70 text-[11px] font-semibold text-[var(--text-secondary)]">
                  <th className="px-3 py-2.5">时间</th>
                  <th className="px-3 py-2.5">操作人 (Actor)</th>
                  <th className="px-3 py-2.5">角色 (Role)</th>
                  <th className="px-3 py-2.5">动作 (Action)</th>
                  <th className="px-3 py-2.5">目标对象 (Target)</th>
                  <th className="px-3 py-2.5">变更详情</th>
                  <th className="px-3 py-2.5">来源 IP</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)]">
                {filteredAuditLogs.length === 0 ? (
                  <tr>
                    <td
                      colSpan={7}
                      className="px-4 py-10 text-center text-[var(--text-muted)]"
                    >
                      暂无匹配的安全审计记录
                    </td>
                  </tr>
                ) : (
                  filteredAuditLogs.map((log) => (
                    <tr
                      key={log.id}
                      className="hover:bg-canvas/45"
                    >
                      <td className="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-[var(--text-muted)]">
                        {formatDateTime(log.createdAt)}
                      </td>
                      <td className="px-3 py-2 font-semibold text-[var(--text-primary)]">
                        {log.actorName || log.actorUserId || "-"}
                      </td>
                      <td className="px-3 py-2 font-mono text-[11px] text-[var(--text-secondary)]">
                        {log.actorRole}
                      </td>
                      <td className="px-3 py-2">
                        <span className="rounded bg-blue-500/10 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-blue-600 dark:text-blue-400">
                          {log.action}
                        </span>
                      </td>
                      <td className="px-3 py-2 font-mono text-[11px] text-[var(--text-secondary)]">
                        {log.targetType}:{log.targetId}
                      </td>
                      <td className="max-w-xs truncate px-3 py-2 font-mono text-[11px] text-[var(--text-muted)]">
                        {log.detail || "-"}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-[var(--text-secondary)]">
                        {log.remoteIp || "-"}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {/* TAB 5: Cloud Subscription Plan & AI Credit Billing */}
      {activeTab === "billing" && (
        <div className="space-y-4">
          {/* Usage Meters */}
          <section className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div
              data-testid="billing-ai-credits-meter"
              className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm"
            >
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Sparkles className="h-4 w-4 text-indigo-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    已用 AI 额度 / 月度总额度
                  </span>
                </div>
                <span className="rounded-full bg-indigo-500/15 px-2.5 py-0.5 font-mono text-xs font-bold text-indigo-700 dark:text-indigo-300">
                  {usedAiCredits} / {totalAiCredits} Credits
                </span>
              </div>

              <div
                role="progressbar"
                aria-valuenow={aiUsagePct}
                aria-valuemin={0}
                aria-valuemax={100}
                className="h-2.5 w-full overflow-hidden rounded-full bg-slate-500/15"
              >
                <div
                  style={{ width: `${aiUsagePct}%` }}
                  className={`h-full rounded-full transition-all ${
                    aiUsagePct >= 90
                      ? "bg-rose-500"
                      : aiUsagePct >= 75
                        ? "bg-amber-500"
                        : "bg-indigo-600"
                  }`}
                />
              </div>

              <div className="flex items-center justify-between text-[11px] text-[var(--text-muted)]">
                <span>
                  剩余可用额度:{" "}
                  <strong className="font-mono text-[var(--text-primary)]">
                    {billing?.remainingAiCredits ??
                      Math.max(0, totalAiCredits - usedAiCredits)}
                  </strong>
                </span>
                <span>用例生成 / 定位自愈 / 报告诊断 / 日志排障按次计量</span>
              </div>
            </div>

            <div
              data-testid="billing-device-minutes-meter"
              className="space-y-3 rounded-xl border border-subtle bg-surface p-4 shadow-sm"
            >
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <CreditCard className="h-4 w-4 text-emerald-500" />
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    累计真机远控时长 (分钟)
                  </span>
                </div>
                <span className="rounded-full bg-emerald-500/15 px-2.5 py-0.5 font-mono text-xs font-bold text-emerald-700 dark:text-emerald-300">
                  {deviceMinutes} 分钟
                </span>
              </div>

              <div className="h-2.5 w-full overflow-hidden rounded-full bg-slate-500/15">
                <div
                  style={{
                    width: `${Math.min(100, Math.max(6, Math.round(deviceMinutes)))}%`,
                  }}
                  className="h-full rounded-full bg-emerald-500 transition-all"
                />
              </div>

              <div className="flex items-center justify-between text-[11px] text-[var(--text-muted)]">
                <span>
                  精确累计秒数:{" "}
                  <strong className="font-mono text-[var(--text-primary)]">
                    {billing?.usedDeviceSeconds ?? 0}s
                  </strong>
                </span>
                <span>
                  并发自动化矩阵上限:{" "}
                  <strong className="font-mono text-[var(--text-primary)]">
                    {billing?.maxConcurrentRuns ?? 2} 路
                  </strong>
                </span>
              </div>
            </div>
          </section>

          {/* Plan Tier Switcher */}
          <section className="grid grid-cols-1 gap-4 md:grid-cols-3">
            {PLAN_TIERS.map((tier) => {
              const currentPlan = (billing?.plan || "community").toLowerCase();
              const isCurrent = currentPlan === tier.plan;
              return (
                <div
                  key={tier.plan}
                  data-testid={`plan-card-${tier.plan}`}
                  className={`flex flex-col justify-between rounded-2xl border p-5 shadow-sm transition-all ${
                    isCurrent
                      ? "border-blue-500 bg-blue-500/5 ring-1 ring-blue-500/25"
                      : "border-subtle bg-surface"
                  }`}
                >
                  <div className="space-y-2.5">
                    <div className="flex items-center justify-between">
                      <h3 className="text-sm font-semibold text-[var(--text-primary)]">
                        {tier.title}
                      </h3>
                      <span className="rounded-full bg-blue-500/10 px-2 py-0.5 text-[10px] font-semibold text-blue-600 dark:text-blue-400">
                        {tier.badge}
                      </span>
                    </div>
                    <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
                      {tier.desc}
                    </p>
                    <div className="space-y-1 border-t border-subtle pt-2.5 font-mono text-xs text-[var(--text-primary)]">
                      <div>· 月度 AI 额度: {tier.credits.toLocaleString()} 次</div>
                      <div>· 自动化并发矩阵: {tier.concurrency} 台真机</div>
                    </div>
                  </div>

                  <button
                    type="button"
                    disabled={isCurrent || Boolean(updatingPlan)}
                    onClick={() => void handleSelectPlanTier(tier.plan)}
                    data-testid={`switch-plan-btn-${tier.plan}`}
                    className={`mt-4 flex h-9 w-full items-center justify-center gap-1.5 rounded-xl px-3 text-xs font-semibold transition-colors ${
                      isCurrent
                        ? "border border-emerald-500/40 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                        : "bg-blue-600 text-white hover:bg-blue-500 disabled:opacity-50"
                    }`}
                  >
                    {updatingPlan === tier.plan ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : isCurrent ? (
                      <>
                        <Check className="h-3.5 w-3.5" />
                        <span>当前生效套餐</span>
                      </>
                    ) : (
                      <span>切换至 {tier.title}</span>
                    )}
                  </button>
                </div>
              );
            })}
          </section>
        </div>
      )}
    </main>
  );
};
