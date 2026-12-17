# 更新日志（Changelog）

本页记录 AeroTest 正式版本的架构演进、核心功能交付与稳定性加固。你随时可以通过 `aerotest upgrade` 一键原地升级至最新正式版，或前往 [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases) 下载对应平台离线包与 `SHA256SUMS.txt`。

---

## v1.1.0（当前最新正式版）

**核心主题：全平台桌面客户端正式发布、`npx` 免安装直启、英文优先国际化与远控体验升级**

### 新特性与分发升级
- **全平台原生桌面客户端正式发布**：提供 macOS Apple Silicon（`AeroTest-Desktop-1.1.0-mac-arm64.dmg` / `.zip`）、macOS Intel（`AeroTest-Desktop-1.1.0-mac-x64.dmg` / `.zip`）、Windows x64（`AeroTest-Desktop-1.1.0-win-x64.exe` / `.zip`）与 Linux（`AeroTest-Desktop-1.1.0-linux-x86_64.AppImage` / `AeroTest-Desktop-1.1.0-linux-amd64.deb`）完整安装包，双击即用。
- **6 平台单文件二进制与 `npx aerotest up` 正式上线**：统一版本号命名规范（`aerotest-v1.1.0-{darwin,linux,windows}-{arm64,amd64}`）并附带 `SHA256SUMS.txt`；正式发布 npm 包 `aerotest@1.1.0`，支持 `npx aerotest up` 及国内镜像 `npx --registry=https://registry.npmmirror.com aerotest up` 免安装直启。
- **默认英文界面 + 右上角一键切换中文**：首次启动默认采用英文界面，满足国际化团队协作需求，同时在页面右上角提供一键切换简体中文入口。
- **画布内远控异常引导**：当出现 USB 未授权、ADB/WDA/HDC 通道断开、视频流卡顿或受保护黑屏时，远控画布内置智能引导卡片，直接给出可执行的分步修复建议。
- **多机实时墙 2 / 3 / 4 列自由切换**：在任意多机自适应实时墙顶部新增 2 列、3 列、4 列密度一键切换，兼顾笔记本单屏与超宽屏下的多机同屏观察体验。

### 修复与安装脚本优化
- **全平台安装脚本对齐**：同步升级 `scripts/install.sh` 与 `scripts/install.ps1`，自动解析最新 GitHub Release `tag_name`、严格基于官方 `SHA256SUMS.txt` 校验并统一提供 `aerotest` 命令入口。

---

## v1.0.1

**核心主题：实战稳定性加固、开箱即用 AI 体验与企业级细节打磨**

### 新特性与体验升级
- **渐进式 `1 → 2 → 3` 三联屏工作台**：默认极简居中对话态起步，按需平滑展开 60fps 真机画面与第 3 栏控件/插件槽；新增居中抓手无级拖拽、双击均分复位、侧栏贴边最小化、副屏独立窗口飞出以及「AI 工作台 / 常规经典模式」一键无感切换。
- **开箱免费模型兜底与首次引导**：执行 `aerotest up` 后无需先填 API Key 即可体验自然语言控机与一键诊断，同时保留 BYOK 与内网 `Ollama / vLLM` 随时切换。
- **全站三层报错卡片与一键 AI 自动诊断**：统一「人话原因与指引 → 折叠脱敏堆栈一键复制 → 一键 AI 自动诊断」三层报错体验，显著缩短排障路径。
- **一键运行体检与原地热更新**：新增 `aerotest doctor`（支持 `--json`）全链路体检命令与 `aerotest upgrade`（带 SHA-256 校验与镜像加速）原地原子自更新。
- **14 天 Team 免费试用**：界面内一键开启 14 天团队版免费试用，零门槛体验局域网多人共享与完整测试工程中心。
- **极简按钮编号控机与防弹窗误触**：自动为实时控件树生成 `#E1`、`#E2` 极简编号，并在每次点击前校验 `snapshotId` 画面一致性，中途突发广告或权限框立即拦截防误点。
- **任意多机自适应网格实时墙与 1 控 N 同步协同**：解除固定 2×2 数量限制，支持任意多台真机自适应网格监控与语义同步操作，从机崩溃或接口 `5xx` 自动红框脉冲预警。

### 稳定性与专项加固
- **密码黑屏页 1:1 模拟交互盖板**：自动嗅探 Android `FLAG_SECURE` 受保护黑屏页面并生成透明可点击 1:1 模拟控件盖板，支持设置开关。
- **断连防抖、单机假在线自愈与前端黑屏看门狗**：静默吸收瞬态 USB 抖动，单设备底层服务假死时仅针对该设备恢复不波及同主机其他真机；浏览器端黑屏看门狗自动唤醒播放并重建解码器请求关键帧。
- **局域网明文 HTTP 兼容流自动回退**：在局域网非 HTTPS 环境下自动回退兼容解码流，兼顾开箱可用与 HTTPS 下的完整 WebCodecs 60fps 硬件加速。
- **HarmonyOS NEXT 能力完善**：增强 `hdc` 设备识别、ArkWeb WebView CDP 检视、透明远程 HDC 隧道与帧队列保低延迟策略。
- **三态门禁防假绿灯加固**：严格区分 `通过 / 失败 / 未测`，自动检测零流量与全跳过场景，防止 CI 门禁误放行。

---

## v1.0.0（首个统一正式版）

**核心主题：单文件多端内核、AI 原生工作台与开放生态首发**

### 核心能力交付
- **统一单文件二进制交付**：原生支持 macOS、Linux 与 Windows（`arm64` / `amd64`），零外部运行时依赖，内置嵌入式存储并支持企业版平滑切换至 PostgreSQL + Redis 高可用集群。
- **Android / iOS / HarmonyOS NEXT 统一真机覆盖**：亚 40ms 60fps 实时远控、批量装包（`.apk` / `.ipa` / `.hap`）、透明远程真机隧道（`aerotest connect`）与 macOS 一键托管启动 iOS WDA。
- **4 态控机互斥锁与人工接管**：完整实现 `IDLE` / `AI_DRIVING` / `WAITING_HUMAN` / `HUMAN_MANUAL` 四态流转，验证码与生物识别场景无缝人工接管后断点续跑。
- **四阶测试工程中心与 CI 门禁**：可视化与声明式 YAML 双轨编辑、手动与 AI 双轨断言、单步禁用与「从此步开跑」、纯 Go 视觉回归（`assertVisual`）、定时 Cron 巡检、多通道 ChatOps 告警（飞书/钉钉/企业微信/Slack/Webhook）与 JUnit XML 报告输出。
- **深度诊断实验室**：实时性能曲线（CPU / 内存 / FPS / 电池温度）、无代理配置抓包与自然语言 Mock、弱网模拟及一键脱敏故障取证包导出。
- **开放插件与双栖 Skill 生态（MIT）**：发布 TypeScript 沙箱插件 SDK（`aerotest-plugin-v1`）、Streamable HTTP & stdio MCP Server（12/32/34 工具三档权限）、双栖 `SKILL.md` 一键安装（支持 Cursor / Claude Code / Codex / Trae / Antigravity）以及整站/单页无框系统嵌入能力。
- **版本体系与企业级安全**：落地 `Personal` / `Team` / `Enterprise` 单二进制原地解锁架构、Ed25519 离线 `AERO1` 许可证、5 级 RBAC、纯 Go `/wd/hub` W3C WebDriver 兼容网关与 `≥ 42°C` 电池超温护机。
