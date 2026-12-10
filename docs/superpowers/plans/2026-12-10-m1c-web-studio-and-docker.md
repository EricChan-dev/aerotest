# AeroTest M1-C（React 19 远控工作台、单二进制内嵌与 Docker 一键部署）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 完成 Server 审查加固项，构建 100% 离线零外部 CDN 的 React 19 PC 大屏远控工作台（`apps/web`：双模登录/初始化、设备实时大厅、`WebCodecs` 硬解 + `JMuxer` 兜底远控台、精准 `Pointer Events` 触控、双向剪贴板与无损截图），实现 `aerotest-server` 单二进制前端静态资源内嵌（`go:embed`）及 `Dockerfile` / `docker-compose.yml` 一键部署配置，并在本机 `Qin 2 Pro` 真机与真实浏览器中完成 M1 全栈验收。

**Architecture:** `apps/web` 直接复用 `@aerotest/protocol` 的类型定义与 12-Byte 二进制帧编解码器，将解码器（`WebCodecsDecoder` / `JMuxerDecoder`）、触控坐标映射（`TouchMapper`）与会话连接生命周期收敛到无框架耦合的 `RemoteSessionController` 类以便单测与彻底 `dispose()`。构建产物拷贝/内嵌至 `apps/server` 静态资源层，达成单一二进制包含 Web + Server + Agent 的极简分发体验。

**Tech Stack:** React 19, Vite 6, TypeScript 5.7, Tailwind CSS 3.4, Zustand 5, Lucide React, JMuxer, Vitest, Go `embed`, Multi-stage Docker.

---

### Task 1: Server 审查加固 + 初始化 `apps/web` 与核心远控引擎 (`spsParser` / `touchMapper` / `videoDecoder` / `sessionController`)

**Files:**
- Modify: `apps/server/internal/relay/relay.go` & `relay_test.go`
- Modify: `apps/server/internal/hub/hub.go` & `hub_test.go`
- Modify: `apps/server/internal/auth/provider.go` & `provider_test.go`
- Create: `apps/web/package.json`, `tsconfig.json`, `vite.config.ts`, `tailwind.config.js`, `postcss.config.js`, `index.html`
- Create: `apps/web/src/index.css` (明暗双主题 CSS 变量：`#F3F6FB` 浅色画布 / `#0B1120` 深色画布)
- Create: `apps/web/src/lib/api.ts` (REST API 客户端与 `ws-ticket` WebSocket URL 构建器)
- Create: `apps/web/src/features/remote/spsParser.ts` & `spsParser.test.ts` (Annex-B SPS 提取 `avc1.PPCCLL`)
- Create: `apps/web/src/features/remote/touchMapper.ts` & `touchMapper.test.ts` (等比内接矩形 Letterbox 坐标换算、`Pointer Events` + `setPointerCapture` + `rAF` 合帧)
- Create: `apps/web/src/features/remote/videoDecoder.ts` (`WebCodecsDecoder` `finally { frame.close() }` 零显存泄漏 + 非安全上下文 `JMuxerDecoder` 兜底与切后台追帧)
- Create: `apps/web/src/features/remote/sessionController.ts` & `sessionController.test.ts` (统一管理租约、Binary WS、RTT/FPS/码率统计、无损截图与 `dispose()` 单点释放)

### Task 2: 实现 React 19 大屏工作台页面、Server 单二进制 `go:embed` 集成、`Dockerfile`/`docker-compose.yml` 与真机浏览器端到端验收

**Files:**
- Create: `apps/web/src/stores/themeStore.ts`, `authStore.ts`, `deviceStore.ts`
- Create: `apps/web/src/components/HeaderBar.tsx`, `DeviceCard.tsx`, `HudCapsule.tsx`, `DeviceDock.tsx`, `ControlPanel.tsx`
- Create: `apps/web/src/pages/AuthPage.tsx`, `DeviceHubPage.tsx`, `RemoteStudioPage.tsx`
- Create: `apps/web/src/App.tsx`, `main.tsx`
- Create: `apps/server/internal/webdist/embed.go` (嵌入式前端产物托管与开发态占位回退)
- Modify: `apps/server/cmd/server/main.go` & `Makefile` (`make build` 先构建 `apps/web` 同步至 `webdist` 再编译单二进制 `bin/aerotest-server` 与 `bin/aerotest-agent`)
- Create: `Dockerfile` & `docker-compose.yml`
