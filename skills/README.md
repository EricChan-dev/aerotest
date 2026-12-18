# AeroTest Dual-Habitat Skills (`SKILL.md` Catalog — 12 Official Skills)

AeroTest unifies external AI coding agents (**Claude Code, OpenAI Codex, Cursor, Trae, Google Antigravity**) and internal mobile QA engineering workflows (**AeroTest AI Workbench & Test Engineering Studio**) under a single lossless `SKILL.md` specification.

Every Dual-Habitat `SKILL.md` in this directory can be:
1. Installed directly into external coding agents via `aerotest skill install <slug>` (or copied into `~/.agents/skills/<slug>/SKILL.md`, `.claude/skills/`, `.cursor/skills/`, or `.trae/skills/`) and invoked with its slash command (`/<slug>`);
2. Executed, forked, customized, imported (`POST /api/v1/skills/import-md`), and exported (`GET /api/v1/skills/{id}/export-md`) inside AeroTest Studio with workspace isolation and automatic `secret: true` parameter redaction (`***REDACTED***`).

---

## 1. 外部 AI 编程助手总控技能（External Coding Agent Master Skill · 1 套）

| Slug / 斜杠命令 | 名称 | 模式 | 适用平台 | 文件路径 | 核心解决的兼容与业务场景 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `aerotest-cli-mcp`<br>`/aerotest-cli-mcp` | AeroTest 真机 CLI/MCP 总控指南 | `guide` | Android / iOS 15–26 / HarmonyOS NEXT | [`aerotest-cli-mcp/SKILL.md`](./aerotest-cli-mcp/SKILL.md) | 教导外部 AI 编程助手使用 `#E1/@e1` + `snapshotId` 防误触守卫、`--json` CLI 命令、MCP 工具分级与三态质量门禁 verdict 操控全平台物理真机。 |

---

## 2. 真机兼容性与系统适配专项技能（Real-Device Compatibility · 5 套）

| Slug / 斜杠命令 | 名称 | 模式 | 适用平台 | 文件路径 | 核心解决的兼容与业务场景 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `rom-install-permission-compat`<br>`/rom-install-permission-compat` | 国产 ROM 安装二次确认与多层权限弹窗兼容处理 | `steps_yaml` + `ai_goal` | Android（HyperOS / MIUI / EMUI / MagicOS / ColorOS / OriginOS） | [`rom-install-permission-compat/SKILL.md`](./rom-install-permission-compat/SKILL.md) | 自动处理国产定制 ROM 的 APK 安装二次确认、USB 安全拦截、纯净模式风险提示与多层运行时权限弹窗，遇厂商账号密码验证自动触发人工接管。 |
| `harmonyos-next-compat-audit`<br>`/harmonyos-next-compat-audit` | HarmonyOS NEXT 纯血鸿蒙应用迁移兼容全链路验收 | `ai_goal` | HarmonyOS NEXT | [`harmonyos-next-compat-audit/SKILL.md`](./harmonyos-next-compat-audit/SKILL.md) | 覆盖纯血鸿蒙冷启首屏、系统权限授权、侧滑返回手势、深色模式切换、大字号与折叠/分屏基础验收，并联动 `hilog` 排查 ArkTS 异常。 |
| `ios-17-26-compat-checklist`<br>`/ios-17-26-compat-checklist` | iOS 17–26 真机专项兼容走查清单 | `ai_goal` | iOS 17–26 | [`ios-17-26-compat-checklist/SKILL.md`](./ios-17-26-compat-checklist/SKILL.md) | 系统走查 iOS 系统权限与 ATT 追踪弹窗、顶部灵动岛/刘海安全区遮挡、底部 Home Indicator 避让、软键盘弹出遮挡输入框及前后台切换恢复。 |
| `foldable-and-font-scale-compat`<br>`/foldable-and-font-scale-compat` | 折叠屏展开/折叠态与大字号无障碍缩放兼容巡检 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`foldable-and-font-scale-compat/SKILL.md`](./foldable-and-font-scale-compat/SKILL.md) | 基于控件树 `bounds` 几何分析与截图复核，检测折叠屏展开/折叠双形态及 `1.3x/1.5x/2.0x` 大字号无障碍缩放下的文本截断、重叠与可点击性退化。 |
| `secure-screen-payment-fallback`<br>`/secure-screen-payment-fallback` | FLAG_SECURE 防截屏页面安全控件树验收方案 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`secure-screen-payment-fallback/SKILL.md`](./secure-screen-payment-fallback/SKILL.md) | 应对金融、密码登录与支付页 `FLAG_SECURE` 防截屏黑屏保护，纯依赖真实控件树 `#E*` 句柄与节点属性完成状态验收，遇真实资金/OTP/生物核验强制人工接管。 |

---

## 3. 发版巡检、容错与通用流程技能（Release Patrol, Fault & Flow · 4 套）

| Slug / 斜杠命令 | 名称 | 模式 | 适用平台 | 文件路径 | 核心解决的兼容与业务场景 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `pre-release-multi-persona-patrol`<br>`/pre-release-multi-persona-patrol` | 发版前多真机多人设探索巡检 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`pre-release-multi-persona-patrol/SKILL.md`](./pre-release-multi-persona-patrol/SKILL.md) | 在 1..N 台真机上并发覆盖 `dark_mode`（漏白/对比度）、`large_font`（1.3x 截断）、`multi_lang_i18n`（裸 Key/溢出）与 `weak_net_jitter` 四大人设发版前巡检。 |
| `first-screen-popup-cleaner`<br>`/first-screen-popup-cleaner` | 首屏开屏广告与系统权限弹窗清理 | `steps_yaml` + `ai_goal` | Android / iOS / HarmonyOS NEXT | [`first-screen-popup-cleaner/SKILL.md`](./first-screen-popup-cleaner/SKILL.md) | 确定性 `ifExistsTap` 清理冷启动开屏倒计时广告、隐私协议同意框、新手引导与系统运行时权限弹窗。 |
| `weak-net-502-fault-walkthrough`<br>`/weak-net-502-fault-walkthrough` | 弱网与 502/超时容错体验走查 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`weak-net-502-fault-walkthrough/SKILL.md`](./weak-net-502-fault-walkthrough/SKILL.md) | 联动弱网节流与 HTTP `502/503/504` Mock 故障注入，验证加载反馈、零白屏闪退与原地重试恢复体验。 |
| `universal-login-env-switch`<br>`/universal-login-env-switch` | 通用测试环境切换与账号登录模板 | `steps_yaml` + `ai_goal` | Android / iOS / HarmonyOS NEXT | [`universal-login-env-switch/SKILL.md`](./universal-login-env-switch/SKILL.md) | 参数化测试环境切换（`dev`/`sit`/`staging`/`uat`）与账号登录模板，内置 `secret: true` 密码自动脱敏（`***REDACTED***`），支持团队一键 `fork` 定制。 |

---

## 4. 崩溃取证与 1 控 N 回归定界技能（Forensics & CI Triage · 2 套）

| Slug / 斜杠命令 | 名称 | 模式 | 适用平台 | 文件路径 | 核心解决的兼容与业务场景 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `ci-smoke-regression-triage`<br>`/ci-smoke-regression-triage` | 1 控 N 回归失败三合一自动定界 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`ci-smoke-regression-triage/SKILL.md`](./ci-smoke-regression-triage/SKILL.md) | CI 多真机回归失败后自动拉取失败步 UI 控件树、设备错误日志与网络抓包摘要，快速区分 App 代码缺陷、后端接口异常还是特定机型 ROM 兼容问题。 |
| `crash-network-root-cause-triage`<br>`/crash-network-root-cause-triage` | 崩溃堆栈与异常网络报文联合定责 | `ai_goal` | Android / iOS / HarmonyOS NEXT | [`crash-network-root-cause-triage/SKILL.md`](./crash-network-root-cause-triage/SKILL.md) | 毫秒级交叉对齐真机崩溃/ANR 日志（Logcat / iOS syslog / HarmonyOS hilog）与 HTTP 4xx/5xx 慢接口时间轴，输出前后端定责结论与工单修复建议。 |

---

## 5. Quick Installation & Team Customization

### Install into External Coding Agents

```bash
# Install master skill or any official Dual-Habitat skill via AeroTest CLI
aerotest skill install aerotest-cli-mcp
aerotest skill install rom-install-permission-compat
aerotest skill install ci-smoke-regression-triage

# Or copy manually into your coding agent's skill directory
mkdir -p ~/.agents/skills/rom-install-permission-compat
cp skills/rom-install-permission-compat/SKILL.md ~/.agents/skills/rom-install-permission-compat/SKILL.md
```

### Run or Fork in AeroTest CLI / MCP / REST

```bash
# List all built-in and workspace custom skills
aerotest skill list --json

# Fork universal-login-env-switch into a team-specific login skill via REST
curl -X POST http://127.0.0.1:8080/api/v1/skills/universal-login-env-switch/fork \
  -H "Content-Type: application/json" \
  -d '{"slug":"team-staging-login","name":"团队测试环境统一登录"}'
```
