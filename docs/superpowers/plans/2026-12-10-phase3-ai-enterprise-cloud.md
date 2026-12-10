# AeroTest Phase 3（AI 四大套件、Enterprise 企业私有化扩展与 Cloud WebRTC/计费）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 合入 Phase 2 审查安全修复，并完整交付 Phase 3 商业化与 AI 差异化核心：① AI 四大套件（BYOK 与企业内网 OpenAI 兼容大模型网关、结合实时真机控件树的 AI 用例生成、接入 `Runner.SetHealer` 的 AI 定位自愈、AI 测试报告根因分析、Web Logcat 与桌面端 AI 日志排障助手）；② `ee/enterprise` 企业版扩展（多工作区租户隔离、细粒度 RBAC、OIDC/LDAP SSO 配置流、设备借用审批流、安全审计日志与远控动态防泄密水印、集群与私有热更源策略）；③ `ee/cloud` 云服务扩展（纯 Go `pion/webrtc` H.264 直通轨道 + `RTCDataChannel` 触控与 TURN 配置、团队设备时长与 AI 额度计量计费）；④ React 19 前端全量集成与双真机终极验收。

---

### Task 1: 合入 Phase 2 四项安全加固 + 实现 `apps/server/internal/ai` 四大 AI 核心引擎与 API

**Files:**
- Modify: `apps/server/internal/httpapi/phase2_handlers.go`, `apps/server/internal/diag/bundle.go`, `apps/server/internal/automation/{runner.go,syncgroup.go}` (修复更新源信任边界、完整日志脱敏、租约 `ctx` 透传 `409` 与取消态 `FAILED`)
- Create: `packages/protocol/go/phase3.go` & `packages/protocol/ts/src/types.ts` (AI / Enterprise / Cloud / WebRTC 类型契约)
- Create: `apps/server/internal/ai/client.go`, `service.go` & `service_test.go` (OpenAI 兼容 HTTP 客户端带强制 `30s` 超时 + 离线智能语义回退引擎：用例生成、`LocatorHealer` 自愈、报告诊断、日志排障)
- Create: `apps/server/internal/httpapi/ai_handlers.go` & `ai_test.go`

### Task 2: 实现 Open Core `ee/` 扩展模块（多租户 RBAC、SSO、设备借用审批、审计水印、用量计费）与纯 Go `pion/webrtc` H.264/DataChannel 传输引擎

**Files:**
- Create: `apps/server/internal/store/enterprise.go` & `enterprise_test.go` (`workspaces`, `workspace_members`, `device_approvals`, `audit_logs`, `usage_meters` 持久化)
- Create: `apps/server/internal/ee/manager.go` & `manager_test.go` (RBAC 权限校验、SSO 配置与回调签发、借用审批流、审计记录、动态水印策略、Cloud 设备时长与 AI 额度计费)
- Create: `apps/server/internal/webrtcbridge/transport.go` & `transport_test.go` (`github.com/pion/webrtc/v4` 纯 Go H.264 Sample 轨道扇出 + `control` DataChannel 下行触控 + STUN/TURN ICE 配置)
- Create: `apps/server/internal/httpapi/ee_webrtc_handlers.go` & `ee_webrtc_test.go`

### Task 3: Phase 3 React 19 前端全套集成（AI 助手套件、WebRTC P2P/WS 双模远控切换、动态安全水印、企业与云管理中心）+ 全系统打包与双真机终极验收

**Files:**
- Modify: `apps/web/src/lib/api.ts`
- Modify: `apps/web/src/features/remote/sessionController.ts` (支持 `WebRTC P2P` 视频轨道 + DataChannel 触控与 `Binary WS` 无缝切换及自动回退)
- Create: `apps/web/src/components/AIConfigModal.tsx`, `AILogDiagnosisModal.tsx`, `WatermarkOverlay.tsx`
- Create: `apps/web/src/pages/EnterpriseCloudPage.tsx`
- Modify: `apps/web/src/pages/{AutomationPage.tsx,RemoteStudioPage.tsx}`, `apps/web/src/components/{HeaderBar.tsx,HudCapsule.tsx,BottomDebugDock.tsx,DesktopHostModal.tsx}`, `apps/web/src/App.tsx`
- Create: `apps/web/src/pages/Phase3.test.tsx`
