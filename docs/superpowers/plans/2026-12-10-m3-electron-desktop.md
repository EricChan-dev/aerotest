# AeroTest Phase 1 - M3（Electron 桌面客户端双角色托管与打包）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 合入 M2 后端三项安全与定位加固，并实现 `apps/desktop` Electron 桌面客户端：支持「个人本机一键合体自用（`local`）」、「本机局域网密码共享（`lan_share`）」与「接入公司集中 Server 贡献节点（`cluster_agent`）」三种运行角色无缝切换、系统托盘（Tray）、防孤儿进程 4s 强杀兜底（零 `adb kill-server`）、实时 Sidecar 运行日志抽屉及 macOS 本机应用构建打包验证。

**Architecture:** 将 Sidecar 进程管理、健康探活、配置持久化与环形日志缓冲解耦为纯 Node.js 模块 `SidecarProcessManager`（可通过 Vitest 对真实 `bin/aerotest-server` 做集成单测）。Electron 主进程通过 `contextBridge` 暴露安全类型化的 `window.aerotestDesktop` API，`apps/web` 检测到桌面宿主环境时自动在顶栏激活「桌面节点与日志控制台」弹窗。

---

### Task 1: 合入 M2 后端安全加固 + 实现 `apps/desktop` Electron 桌面壳、Web 桌面控制台联动与打包构建

**Files:**
- Modify: `packages/protocol/go/m2.go` & `m2_test.go`, `apps/agent/internal/adb/{apps.go,uidump.go,uidump_test.go}`, `apps/agent/pkg/agentcore/m2.go`, `apps/server/internal/relay/{raw_stream.go,relay.go}`, `apps/server/internal/httpapi/{m2_handlers.go,m2_test.go,server.go}`
- Modify: `pnpm-workspace.yaml`, `Makefile`, `.gitignore`
- Create: `apps/desktop/package.json`, `apps/desktop/tsconfig.json`, `apps/desktop/electron-builder.yml`
- Create: `apps/desktop/src/sidecar/processManager.ts` & `processManager.test.ts`
- Create: `apps/desktop/src/preload.ts`, `apps/desktop/src/main.ts`
- Create: `apps/desktop/scripts/stage-resources.mjs`
- Create: `apps/web/src/types/desktop.d.ts`, `apps/web/src/components/DesktopHostModal.tsx`
- Modify: `apps/web/src/components/HeaderBar.tsx`
