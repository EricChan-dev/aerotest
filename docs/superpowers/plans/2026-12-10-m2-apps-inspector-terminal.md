# AeroTest Phase 1 - M2（Android 应用管理、UI 控件树检视器与实时 Logcat / Shell 终端）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 M1 远控底座之上补齐完整移动研发测试效率工具链：Android APK 上传安装/卸载/启停管理、抗动态画面阻塞的双引擎 UI 控件树检视器（`uiautomator dump --compressed` + `dumpsys activity top` 自动回退、单引号安全 XPath 与语义指纹生成、屏幕联动高亮覆盖层），以及实时 Logcat 日志流与交互式 ADB Shell 终端，并在 `Qin 2 Pro` 真机上全量实测通过。

**Architecture:** 所有 M2 能力通过同构的 `ControlEnvelope` 与 `StreamPipe` 承载，天然同时兼容 **单二进制合体模式（`LocalMemoryBridge`）** 与 **分布式独立 Agent 模式（`WSAgentBridge`，APK 安装走临时流式 `/api/v1/agent/transfers/{id}` 拉取）**。设备锁权限严格遵循：设备 `IDLE` 时允许已认证用户调用，设备 `BUSY` 时仅允许当前租约持有者或管理员操作，防止他人后台强停/卸载正在远控测试的应用。

---

### Task 1: 协议扩展 + Go Agent & Server 后端实现（应用管理、双引擎 UI 控件树、实时 Logcat 与交互式 Shell）

**Files:**
- Create: `packages/protocol/go/m2.go` & `m2_test.go`
- Modify: `packages/protocol/ts/src/types.ts`
- Create: `apps/agent/internal/adb/apps.go` & `apps_test.go`
- Create: `apps/agent/internal/adb/uidump.go` & `uidump_test.go`
- Modify: `apps/agent/pkg/agentcore/runtime.go` & `runtime_test.go`
- Modify: `apps/agent/internal/wsbridge/bridge.go` (支持按 URL 从 Server 拉取 APK 临时传输流)
- Create: `apps/server/internal/httpapi/m2_handlers.go` & `m2_test.go`
- Modify: `apps/server/internal/httpapi/server.go`

### Task 2: React 19 远控工作台 M2 面板集成（应用管理、屏幕联动 UI 控件树检视器、底部 Logcat 与 Shell 终端抽屉）

**Files:**
- Modify: `apps/web/src/lib/api.ts`
- Create: `apps/web/src/components/AppsPanel.tsx`
- Create: `apps/web/src/components/UIInspectorPanel.tsx`
- Create: `apps/web/src/components/InspectorOverlay.tsx`
- Create: `apps/web/src/components/BottomDebugDock.tsx`
- Modify: `apps/web/src/pages/RemoteStudioPage.tsx` & `apps/web/src/features/workspace/studioTabs.ts`
- Create: `apps/web/src/components/M2Panels.test.tsx`
