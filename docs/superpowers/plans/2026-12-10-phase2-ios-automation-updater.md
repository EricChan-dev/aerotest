# AeroTest Phase 2（iOS 真机接入、WebView 调试、录制编排回放、语义级 1 控 N 同步与热更新诊断）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 Phase 1 基础上完整交付 Phase 2 五大核心生产力模块：① iOS 真机接入（纯 Go `usbmuxd` + macOS `xctrace/devicectl` 双栈发现、WDA 投屏触控与控件树、DDI 按需管理及前端 `createImageBitmap` 零泄漏 JPEG 渲染）；② Android CDP / iOS WebKit 统一 WebView 远程调试面板；③ 测试项目/元素库/用例步骤编排、非阻塞 12px 防抖操作录制、多策略回放引擎与测试报告；④ 基于控件元素语义一致性（而非死坐标比例）的「1 控 N 多真机同步手测」引擎；⑤ SHA-256 校验全链路热更新与一键导出脱敏诊断包（`.zip`）。

---

### Task 1: iOS 真机双栈发现与 WDA 远控桥 + Android/iOS WebView 远程调试后端 (`packages/protocol`, `apps/agent`, `apps/server`)

**Files:**
- Modify: `packages/protocol/go/{device.go,frame.go,m2.go}` & `packages/protocol/ts/src/{types.ts,frameCodec.ts}`
- Create: `apps/agent/internal/ios/usbmux.go` & `usbmux_test.go`
- Create: `apps/agent/internal/ios/discover_darwin.go`, `discover_other.go`, `models.go`
- Create: `apps/agent/internal/ios/wda.go`, `ddi.go` & `wda_test.go`
- Create: `apps/agent/internal/webview/android_cdp.go` & `android_cdp_test.go`
- Modify: `apps/agent/pkg/agentcore/runtime.go` & `m2.go`
- Create: `apps/server/internal/httpapi/webview_ios_handlers.go` & `webview_wda_test.go`

### Task 2: 自动化测试引擎（元素库、用例编排、回放报告）+ 语义级「1 控 N 多真机同步」+ 热更新与脱敏诊断包后端 (`apps/server`)

**Files:**
- Create: `apps/server/internal/store/automation.go` & `automation_test.go`
- Create: `apps/server/internal/automation/locator.go` & `locator_test.go` (多策略定位与跨 ROM 语义元素评分匹配器，预留 `Healer` 接口对接 Phase 3 AI 自愈)
- Create: `apps/server/internal/automation/runner.go` & `runner_test.go`
- Create: `apps/server/internal/automation/syncgroup.go` & `syncgroup_test.go`
- Create: `apps/server/internal/updater/updater.go` & `updater_test.go`
- Create: `apps/server/internal/diag/bundle.go` & `bundle_test.go`
- Create: `apps/server/internal/httpapi/phase2_handlers.go` & `phase2_test.go`

### Task 3: Phase 2 React 19 前端全量集成（iOS 零泄漏渲染、WebView 调试器、防抖录制器、1 控 N 语义同步台、自动化中心与热更诊断弹窗）

**Files:**
- Modify: `apps/web/src/features/remote/videoDecoder.ts` & `sessionController.ts`
- Modify: `apps/web/src/lib/api.ts`
- Create: `apps/web/src/components/WebViewPanel.tsx`
- Create: `apps/web/src/components/RecorderDrawer.tsx`
- Create: `apps/web/src/components/SyncGroupPanel.tsx`
- Create: `apps/web/src/components/UpdaterDiagModal.tsx`
- Create: `apps/web/src/pages/AutomationPage.tsx`
- Modify: `apps/web/src/components/{DeviceCard.tsx,HeaderBar.tsx}`, `apps/web/src/pages/{DeviceHubPage.tsx,RemoteStudioPage.tsx}`, `apps/web/src/App.tsx`
- Create: `apps/web/src/pages/Phase2.test.tsx`
